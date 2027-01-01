import Foundation

import ClubmateProtocol

@MainActor
public final class ClientLine {
    private static let onlyNew = 9_007_199_254_740_991.0

    public let signedIn: ClientSignedIn

    var build: String { signedIn.core.version }

    var access: Admission?
    private static let workspaceTopics = ["workspace.created", "workspace.updated", "workspace.deleted"]
    private var subscribed: Set<String> = []
    // The local-only Mac host constructs the line and calls the old
    // synchronous connect in one MainActor turn. Remove with that adapter.
    static weak var joiningLocal: ClientLine?

    public private(set) var isUp = true
    public private(set) var plugins: [String: ClientPlugin]
    public var onPluginChange: (() -> Void)?
    public var onNav: ((ScreenRef, String?) -> Void)?
    /// The events of the topics that `listen` asked for.
    public var onEvent: ((BusEvent) -> Void)?

    let channel: any CoreChannel
    private var screens: [String: (ScreenFrame) -> Void] = [:]
    private var early: [ScreenFrame] = []
    private var opening = 0
    private var unclaimed: Set<String> = []
    private var watchers: [ObjectIdentifier: Watcher] = [:]
    private var reading: Task<Void, Never>?

    private struct Watcher {
        weak var workspace: ClientWorkspace?
    }

    private enum News: Sendable {
        case frame(ScreenFrame)
        case plugin(ClientPlugin)
        case nav(ClientPlace)
        case event(BusEvent)
    }

    private struct BusNews: Decodable {
        struct Event: Decodable {
            var topic: String
            var payload: Plugin
        }

        struct Plugin: Decodable {
            var id: String
            var state: String
            var lastError: String?
        }

        var event: Event
    }

    public init(channel: any CoreChannel, signedIn: ClientSignedIn) {
        self.channel = channel
        self.signedIn = signedIn
        plugins = Dictionary(signedIn.plugins.map { ($0.id, $0) }) { $1 }
        if signedIn.subject.local { Self.joiningLocal = self }
        let news = channel.notifications
        reading = Task.detached { [weak self] in
            for await note in news {
                guard let read = Self.read(note) else { continue }
                await self?.take(read)
            }
            await self?.end()
        }
        Task { [weak self] in await self?.watchPlugins() }
    }

    deinit {
        reading?.cancel()
    }

    private nonisolated static func read(_ note: ChannelNotification) -> News? {
        switch note.method {
        case "ui.frame": return (try? note.params.decode(ScreenFrame.self)).map(News.frame)
        case ClientProtocol.nav: return (try? note.params.decode(ClientPlace.self)).map(News.nav)
        case "bus.event":
            guard note.params["event"]?["topic"]?.stringValue == "plugin.changed" else { return (try? note.params["event"]?.decode(BusEvent.self)).map(News.event) }
            guard let plugin = try? note.params.decode(BusNews.self).event.payload else { return nil }
            return .plugin(ClientPlugin(id: plugin.id, state: plugin.state, lastError: plugin.lastError ?? ""))
        default: return nil
        }
    }

    private func take(_ news: News) {
        switch news {
        case .frame(let frame):
            if let screen = screens[frame.sub] {
                screen(frame)
            } else if opening > 0 || unclaimed.contains(frame.sub) {
                early.append(frame)
            }
        case .plugin(let changed):
            var plugin = plugins[changed.id] ?? changed
            (plugin.state, plugin.lastError) = (changed.state, changed.lastError)
            plugins[plugin.id] = plugin
            onPluginChange?()
            for watcher in watchers.values { watcher.workspace?.pluginChanged(plugin) }
        case .nav(let place):
            onNav?(ScreenRef(place, on: signedIn.computer.id), place.node)
        case .event(let event):
            if Self.workspaceTopics.contains(event.topic) {
                let refresh = access?.refresh
                invalidateAdmission()
                refresh?()
            }
            onEvent?(event)
        }
    }

    private func watchPlugins() async {
        _ = try? await channel.call("bus.subscribe", .object(["pattern": .string("plugin.changed"), "after": .number(Self.onlyNew)]))
    }

    /// Without `after` only what comes from now on.
    public func listen(to topic: String, after: Int? = nil) async {
        try? await subscribe(topic, after: after)
    }

    func watchWorkspaces() async throws {
        for topic in Self.workspaceTopics { try await subscribe(topic, after: nil) }
    }

    private func subscribe(_ topic: String, after: Int?) async throws {
        let workspace = after == nil && Self.workspaceTopics.contains(topic)
        if workspace && subscribed.contains(topic) { return }
        _ = try await channel.call("bus.subscribe", .object(["pattern": .string(topic), "after": .number(after.map(Double.init) ?? Self.onlyNew)]))
        if workspace { subscribed.insert(topic) }
    }

    public func end() {
        guard isUp else { return }
        invalidateAdmission()
        isUp = false
        screens = [:]
        early = []
        reading?.cancel()
        for watcher in watchers.values { watcher.workspace?.lineEnded(self) }
        watchers = [:]
    }

    func admitted() {
        for watcher in watchers.values { watcher.workspace?.admitted() }
    }

    func watch(_ workspace: ClientWorkspace) {
        watchers[ObjectIdentifier(workspace)] = Watcher(workspace: workspace)
    }

    func unwatch(_ workspace: ClientWorkspace) {
        watchers[ObjectIdentifier(workspace)] = nil
    }

    func open(_ ask: ScreenOpen) async throws -> ScreenOpened {
        opening += 1
        do {
            let answer = try await channel.call(CoreLine.openMethod, .encoding(ask))
            guard let opened = try? answer.decode(ScreenOpened.self) else {
                answer["sub"]?.stringValue.map(leave)
                throw ChannelError.lost
            }
            opening -= 1
            unclaimed.insert(opened.sub)
            return opened
        } catch {
            opening -= 1
            claim(nil)
            throw error
        }
    }

    private func claim(_ sub: String?) {
        if let sub { unclaimed.remove(sub) }
        early.removeAll { opening == 0 ? !unclaimed.contains($0.sub) : $0.sub == sub }
    }

    func follow(_ sub: String, _ take: @escaping (ScreenFrame) -> Void) {
        screens[sub] = take
        let waiting = early.filter { $0.sub == sub }
        claim(sub)
        waiting.forEach(take)
    }

    func leave(_ sub: String) {
        screens[sub] = nil
        claim(sub)
        let channel = channel
        Task { _ = try? await channel.call(CoreLine.closeMethod, .object(["subscription": .string(sub)])) }
    }

    func plugin(of route: String) -> ClientPlugin? {
        plugins.values.filter { route.hasPrefix($0.id + ".") }.max { $0.id.count < $1.id.count }
    }

    nonisolated func call<Request: Encodable & Sendable, Reply: Decodable & Sendable>(_ method: String, _ request: Request, as: Reply.Type = Reply.self) async throws -> Reply {
        try await channel.call(method, JSONValue.encoding(request)).decode(Reply.self)
    }
}
