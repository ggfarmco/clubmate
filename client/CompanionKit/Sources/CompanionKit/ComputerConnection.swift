import Foundation
import Observation

import ClubmateShared

public enum ConnectionSignal: Sendable, Equatable {
    case online
    case event(BusEvent)
}

public protocol CommandRunner: AnyObject {
    @MainActor func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue
    @MainActor func command(_ id: String, workspace: String?, args: JSONValue?, requestId: String?) async throws -> JSONValue
    @MainActor func command<T: Decodable & Sendable>(_ id: String, workspace: String?, args: JSONValue?, as type: T.Type) async throws -> T
    @MainActor var dedupes: Bool { get }
    /// The pairing behind it was forgotten: nothing is asked of it or kept for it.
    @MainActor var isForgotten: Bool { get }
    @MainActor var reports: Bool { get }
    @MainActor var macName: String { get }
    @MainActor func report(text: String, mac: Bool, files: [(name: String, data: Data)], requestId: String) async throws -> String
    @MainActor func supports(_ command: String) -> Bool
    @MainActor func holds(session: String, workspace: String) -> Bool
    @MainActor func answered(session: String, request: String?, workspace: String)
}

extension CommandRunner {
    @MainActor public func supports(_ command: String) -> Bool { true }

    @MainActor public func holds(session: String, workspace: String) -> Bool { false }

    @MainActor public func answered(session: String, request: String?, workspace: String) {}

    @MainActor public func command(_ id: String, workspace: String?, args: JSONValue?, requestId: String?) async throws -> JSONValue {
        try await command(id, workspace: workspace, args: args)
    }

    @MainActor public var dedupes: Bool { false }

    @MainActor public var isForgotten: Bool { false }

    @MainActor public var reports: Bool { false }

    @MainActor public var macName: String { "the Mac" }

    @MainActor public func report(text: String, mac: Bool, files: [(name: String, data: Data)], requestId: String) async throws -> String {
        throw RemoteError.badResponse
    }

    @MainActor public func command<T: Decodable & Sendable>(_ id: String, workspace: String?, args: JSONValue?, as type: T.Type) async throws -> T {
        let value = try await command(id, workspace: workspace, args: args)
        return try await OffMain.commands.run((workspace ?? "") + "/" + id) { try value.decode(type) }
    }
}

@MainActor
@Observable
public final class ComputerConnection: CommandRunner {
    public enum State: Equatable, Sendable {
        case offline(String?)
        case connecting
        case online
        case unauthorized

        public var label: String {
            switch self {
            case .offline: "Offline"
            case .connecting: "Connecting"
            case .online: "Online"
            case .unauthorized: "Pair again"
            }
        }
    }

    public static let identityTopic = "remote.identity"
    public static let voiceSettings = "voice.settings"
    public static let voiceSettingsTopic = "voice.settings-changed"
    public static let voiceModeCommand = "voice.conversation-set"
    public static let voiceQuietCommand = "voice.conversation-quiet"
    public static let awakeState = "awake.state"
    public static let awakeSet = "awake.set"
    public static let awakeTopic = "awake.changed"
    public static let usageCommand = "agents.usage"
    public static let usageTopic = "agents.usage"
    static let refreshUsageCommand = "agents.quotas-refresh"
    public static let backoff: [Duration] = [1, 2, 5, 10, 30].map { .seconds($0) }
    public static let pingInterval: Duration = .seconds(15)
    private static let reportTimeout: Duration = .seconds(180)
    /// The app tries by itself for this long before a screen says that the computer does not answer: 5 tries, about 7.5 s of pauses and the time of each try.
    public static let bannerGrace: Duration = .seconds(15)
    public nonisolated static let workspaceRefreshEvery: Duration = .milliseconds(2500)

    public private(set) var computer: Computer
    public private(set) var state: State = .offline(nil)
    @ObservationIgnored public var boardCount: ((String) -> Int?)?
    @ObservationIgnored public var sample = false
    public private(set) var hello: Hello?
    private(set) var sections: [SectionInfo]?
    public private(set) var workspaces: [Workspace] = []
    public private(set) var lastEventID: Int?
    public private(set) var lastSeen: Date?
    public private(set) var voiceEnabled: Bool?
    private var dictationOnly = false
    public private(set) var awake: AwakeState?
    public private(set) var usage: UsageReport?
    public private(set) var answers = WaitingAnswers()
    /// How many times each key was answered here. A new list drops `answers`, never this.
    public private(set) var answerCounts: [String: Int] = [:]
    public private(set) var listedAt: ContinuousClock.Instant?
    public private(set) var listedDate: Date?
    var onTunnel: (@MainActor (RelayRoute) -> Void)?
    var onIdentity: (@MainActor () -> Void)?
    var onList: (@MainActor () -> Void)?
    public private(set) var log = ConnectionLog()
    public private(set) var events = EventLog()
    /// Who refused this device. Nil while `state` is `unauthorized`: nobody did, the access key is not on this device.
    public private(set) var revokedBy: RemoteError?
    public private(set) var showsBanner = false
    @ObservationIgnored public internal(set) var background = false

    @ObservationIgnored let sleep: @Sendable (Duration) async throws -> Void
    @ObservationIgnored let now: @Sendable () -> ContinuousClock.Instant
    @ObservationIgnored private var heardAt: ContinuousClock.Instant?
    @ObservationIgnored private var bannerTask: Task<Void, Never>?
    @ObservationIgnored private let bannerGrace: Duration
    @ObservationIgnored private var refreshTask: Task<Void, Never>?
    @ObservationIgnored private var refreshQueued = false
    @ObservationIgnored private var refreshRun = 0
    @ObservationIgnored private var listeners: [UUID: @MainActor (ConnectionSignal) -> Void] = [:]
    @ObservationIgnored private var interfaces: [String: WeakInterface] = [:]
    @ObservationIgnored private(set) var cache: ListCache
    @ObservationIgnored private let keys: (@MainActor () -> PairingKeys)?
    @ObservationIgnored private let eventSaves = SaveThrottle()
    @ObservationIgnored public let device: DeviceIdentity?
    @ObservationIgnored public let appVersion: String
    @ObservationIgnored public let instance = UUID()
    @ObservationIgnored public var hold: AnswerHold?
    /// The work of a forgotten computer may still be here, so nothing is asked of it yet.
    @ObservationIgnored var isHeld: (@MainActor () -> Bool)?
    @ObservationIgnored var line: (@MainActor () -> (any CoreChannel)?)?
    /// The channel of the screens, except during the reconnect grace period.
    @ObservationIgnored var lineStatus: (@MainActor () -> LinkStatus?)?
    @ObservationIgnored var isReplacing: (@MainActor () -> Bool)?
    /// A start that waits for the hold to end, and if it was one in the background.
    @ObservationIgnored private var waiting: Bool?
    @ObservationIgnored public private(set) var isForgotten = false
    @ObservationIgnored private var isEnded = false
    @ObservationIgnored private var isRecalled = false
    @ObservationIgnored private var isKeyless = false
    @ObservationIgnored private var isUnreadable = false
    private var accepted: [String: Set<String>] = [:]
    @ObservationIgnored private var loggedState: String?
    @ObservationIgnored private var awakeSeq = 0
    @ObservationIgnored private var voiceSeq = 0
    @ObservationIgnored private var usageSeq = 0
    @ObservationIgnored private var usageReset: Task<Void, Never>?
    @ObservationIgnored private var settingsTask: Task<Void, Never>?

    public init(computer: Computer, lastEventID: Int? = nil, cache: ListCache = ListCache(dir: nil), device: DeviceIdentity? = nil, appVersion: String = ProblemReport.appVersion, sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }, now: @escaping @Sendable () -> ContinuousClock.Instant = { .now }, bannerGrace: Duration = ComputerConnection.bannerGrace, recalls: Bool = true, keys: (@MainActor () -> PairingKeys)? = nil) {
        self.computer = computer
        self.bannerGrace = bannerGrace
        self.lastEventID = lastEventID
        lastSeen = computer.lastSeen
        self.cache = cache
        self.sleep = sleep
        self.now = now
        self.keys = keys
        self.device = device
        self.appVersion = appVersion
        readKeys()
        if recalls { recall() }
    }

    /// Without a token the Mac is not asked, so nothing is known about the access. A key that cannot be read now is read again at each try.
    private func readKeys() {
        guard let keys, !isEnded, revokedBy == nil, isHeld?() != true else { return }
        switch keys() {
        case .ready:
            isKeyless = false
            if state == .unauthorized || isUnreadable { move(to: .offline(nil)) }
            isUnreadable = false
        case .missing:
            isKeyless = true
            if state != .unauthorized { move(to: .unauthorized) }
        case .unreadable:
            (isKeyless, isUnreadable) = (true, true)
            let reason = LinkFailure.keyUnreadable.words(computer: computer.name, device: device?.link ?? .phone).reason
            if state != .offline(reason) { move(to: .offline(reason)) }
        }
    }

    /// Takes what the last run kept, one time. While the pairing is held that can be from the forgotten one.
    func recall() {
        guard !isRecalled, !isEnded, isHeld?() != true else { return }
        isRecalled = true
        log = cache.load(logKey, as: ConnectionLog.self) ?? ConnectionLog()
        events = cache.load(eventsKey, as: EventLog.self) ?? EventLog()
        loggedState = events.lines.last { $0.kind == .state }?.text
        guard state != .unauthorized, let saved = cache.load(savedKey, as: Saved.self) else { return }
        hello = saved.hello
        workspaces = saved.workspaces
        awake = saved.awake
        usage = saved.usage
    }

    private struct Saved: Codable, Sendable {
        let hello: Hello
        let workspaces: [Workspace]
        var awake: AwakeState?
        var usage: UsageReport?
    }

    private var savedKey: ListCache.Key {
        ListCache.Key(computer: computer.id, workspace: "", collection: "connection")
    }

    private var logKey: ListCache.Key {
        ListCache.Key(computer: computer.id, workspace: "", collection: "attempts")
    }

    private var eventsKey: ListCache.Key {
        ListCache.Key(computer: computer.id, workspace: "", collection: "events")
    }

    public func note(_ kind: EventKind, _ text: String) {
        events.add(kind, text)
        eventSaves.request { [weak self] in self?.saveEvents() }
    }

    private func saveEvents() {
        guard isRecalled else { return }
        cache.save(events, eventsKey)
    }

    private func move(to new: State, error: (any Error)? = nil) {
        state = new
        holdBanner()
        let line: String? = switch new {
        case .online: "online"
        case .unauthorized: "unauthorized"
        case .offline: error.map { "offline err=" + EventLog.code($0) } ?? "offline stopped"
        case .connecting: nil
        }
        guard let line, line != loggedState else { return }
        loggedState = line
        note(.state, line)
    }

    /// The answer to a new pairing did not arrive: only one more pairing can tell what the Mac holds.
    func pairingUnfinished() {
        if state != .unauthorized { move(to: .unauthorized) }
    }

    func setRelay(_ relay: RelayRoute) { computer.relay = relay }

    public func setPath(_ choice: PathChoice) {
        guard choice != computer.path else { return }
        computer.path = choice
        note(.state, "path choice=" + choice.rawValue)
    }

    private func save() {
        guard let hello else { return }
        cache.save(Saved(hello: hello, workspaces: workspaces, awake: awake, usage: usage), savedKey)
    }

    public func start(background: Bool = false) {
        guard !sample else { return }
        readKeys()
        guard state != .unauthorized, !isEnded else { return }
        guard isHeld?() != true else { return waiting = background }
        recall()
        self.background = background
        // A computer that never answers since the launch changes no state.
        holdBanner()
    }

    /// The hold ended: a start that came meanwhile goes on.
    func release() {
        recall()
        guard let waiting else { return }
        self.waiting = nil
        start(background: waiting)
    }

    /// The pairing is over. What it still hears or writes reaches nothing of the next one.
    func end(forgotten: Bool) {
        stop()
        (isEnded, isForgotten) = (true, forgotten)
        cache = ListCache(dir: nil)
    }

    public func stop() {
        waiting = nil
        endRun()
        refreshTask?.cancel()
        refreshTask = nil
        refreshQueued = false
        refreshRun &+= 1
        if state != .unauthorized {
            move(to: .offline(nil))
            bannerTask?.cancel()
            bannerTask = nil
            showsBanner = false
        }
        saveEvents()
    }

    private func holdBanner() {
        switch state {
        case .online:
            bannerTask?.cancel()
            bannerTask = nil
            showsBanner = false
        case .unauthorized:
            bannerTask?.cancel()
            bannerTask = nil
            showsBanner = true
        case .offline, .connecting:
            guard !showsBanner, bannerTask == nil else { return }
            bannerTask = Task { [weak self, bannerGrace] in
                try? await Task.sleep(for: bannerGrace)
                guard let self, !Task.isCancelled else { return }
                bannerTask = nil
                showsBanner = state != .online
            }
        }
    }

    public func restartBannerGrace() {
        guard state != .online, state != .unauthorized else { return }
        bannerTask?.cancel()
        bannerTask = nil
        showsBanner = false
        holdBanner()
    }

    public func reconnectNow() { readKeys() }
    public func networkReturned() { readKeys() }

    public func disconnected(revoked: Bool) {
        guard !isEnded, state != .unauthorized else { return }
        if revoked { revoke() } else { endRun(); move(to: .offline(nil)) }
    }

    private func endRun() {
        settingsTask?.cancel()
        settingsTask = nil
        listedAt = nil
    }

    @discardableResult
    public func observe(_ handler: @escaping @MainActor (ConnectionSignal) -> Void) -> UUID {
        let id = UUID()
        listeners[id] = handler
        return id
    }

    public func removeObserver(_ id: UUID) {
        listeners[id] = nil
    }

    /// The shell can start before any native page has opened a stream.
    /// What one workspace offers. A guest has other rights in each.
    public struct Catalog: Sendable {
        public let commands: [String]
        public let sections: [SectionInfo]

        public init(commands: [String], sections: [SectionInfo]) { (self.commands, self.sections) = (commands, sections) }
    }

    private var catalogs: [String: Catalog] = [:]

    func sections(in workspace: String) -> [SectionInfo]? { catalogs[workspace]?.sections ?? sections }

    public func supports(_ command: String, in workspace: String) -> Bool {
        catalogs[workspace].map { $0.commands.contains(command) } ?? supports(command)
    }

    /// `commands` and `sections` are for each workspace that `catalogs` does not name.
    public func received(_ signedIn: ClientSignedIn, commands: [String], sections: [SectionInfo], workspaces list: [Workspace], catalogs: [String: Catalog] = [:]) {
        guard asks, computer.id == signedIn.computer.id, state != .unauthorized else { return }
        self.catalogs = catalogs
        self.sections = sections
        for ui in interfaces.values.compactMap(\.value) { ui.received(self.sections(in: ui.workspace) ?? sections) }
        let commands = Array(Set(commands).union(catalogs.values.flatMap(\.commands)))
        let joined = state != .online
        do {
            computer.name = signedIn.computer.name
            hello = Hello(computer: info, version: signedIn.core.version, commands: commands, topics: [], ui: true, requests: true,
                          reports: commands.contains("remote.device-report"), rename: commands.contains("remote.device-name"))
            lastSeen = .now
            move(to: .online)
        }
        // The catalog and the Inbox page can arrive in either order.
        let prior = Dictionary(workspaces.map { ($0.id, $0) }, uniquingKeysWith: { _, last in last })
        let rows = list.map { row in
            Workspace(id: row.id, name: row.name, folders: row.folders, home: row.home,
                      activity: row.activity ?? prior[row.id]?.activity, factory: row.factory ?? prior[row.id]?.factory)
        }
        // workspace.list carries no waiting rows. It cannot confirm an answer.
        let current = listedAt == nil && activity.isEmpty ? rows : withActivity(rows)
        if current != workspaces {
            workspaces = current
            onList?()
        }
        save()
        if joined { emit(.online); loadSettings() }
    }

    public func refreshWorkspaces() async {
        guard asks, let line = line?(), let list = try? await line.call("workspace.list", .object([:])).decode([Workspace].self), !Task.isCancelled, !isEnded else { return }
        let rows = withActivity(list)
        if rows != workspaces {
            workspaces = rows
            save()
            onList?()
        }
    }

    private var activity: [String: Workspace.Activity] = [:]

    public func inboxActivity(_ value: JSONValue, live: Bool) {
        guard !isEnded, state != .unauthorized,
              let next = try? value.decode([String: Workspace.Activity].self) else { return }
        activity = next
        if live {
            let at = now()
            listedAt = at
            listedDate = Date()
            answers.listed(from: at)
        }
        let current = withActivity(workspaces)
        if current != workspaces {
            workspaces = current
            save()
        }
        onList?()
    }

    private func withActivity(_ list: [Workspace]) -> [Workspace] {
        list.map { row in
            Workspace(id: row.id, name: row.name, folders: row.folders, home: row.home,
                      activity: activity[row.id], factory: row.factory)
        }
    }

    public func waiting(_ workspace: Workspace) -> [WaitingRow] {
        (workspace.activity?.waiting ?? []).filter { answers[$0.key] == nil }
    }

    public func answered(_ key: String, word: String = WaitingAnswer.here) {
        answers.add(key, word: word, at: now())
        answerCounts[key, default: 0] += 1
        refreshWorkspacesSoon()
    }

    public func holds(session: String, workspace: String) -> Bool {
        hold?.holds(session: session, in: WorkspaceKey(computer: computer.id, workspace: workspace)) ?? false
    }

    /// The chat node includes the kind. Inbox keys are session/request. `done`: nothing of it waits for the person now.
    public func acceptedAnswer(_ target: String, workspace: String, done: Bool = true) {
        let parts = target.split(separator: "/", maxSplits: 2)
        guard parts.count == 3, parts[1] == "elicitation" || parts[1] == "permission" else { return }
        let key = String(parts[0]) + "/" + parts[2]
        accepted[workspace, default: []].insert(key)
        if done { answered(key, in: workspace) }
    }

    /// The reply of the press names what it answered.
    public func acceptedAnswer(key: String, workspace: String) {
        accepted[workspace, default: []].insert(key)
        answered(key, in: workspace)
    }

    /// The list can come before this reply and have no such row any more: the page waits for the count to move on.
    private func answered(_ key: String, in workspace: String) {
        if workspaces.first(where: { $0.id == workspace })?.activity?.waiting?.contains(where: { $0.key == key }) == true { return answered(key) }
        answerCounts[key, default: 0] += 1
        refreshWorkspacesSoon()
    }

    public func word(for row: WaitingRow, workspace: String) -> String {
        if let answer = answers[row.key] { return answer.word }
        return accepted[workspace]?.contains(row.key) == true ? WaitingAnswer.here : WaitingAnswer.elsewhere
    }

    public func refreshWorkspacesSoon() {
        guard refreshTask == nil else {
            refreshQueued = true
            return
        }
        refreshRun &+= 1
        let run = refreshRun
        refreshTask = Task { [weak self] in
            while let self, !Task.isCancelled {
                await self.refreshWorkspaces()
                try? await self.sleep(Self.workspaceRefreshEvery)
                guard self.refreshQueued, !Task.isCancelled else { break }
                self.refreshQueued = false
            }
            guard let self, self.refreshRun == run else { return }
            self.refreshQueued = false
            self.refreshTask = nil
        }
    }

    public func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        try await command(id, workspace: workspace, args: args, requestId: nil)
    }

    public func command(_ id: String, workspace: String?, args: JSONValue?, requestId: String?) async throws -> JSONValue {
        try await authorized("id=" + id) {
            guard let line = line?() else { throw RemoteError.notSent(link.offlineSince(id)) }
            return try await Self.overLine { try await line.command(id, workspace: workspace, args: args, requestId: requestId) }
        }
    }

    private static func overLine<T>(_ call: () async throws -> T) async throws -> T {
        do { return try await call() } catch let error as ChannelError { throw RemoteError(error) }
    }

    /// Device commands share the channel of the screens.
    private func tell<T: Sendable>(_ id: String, _ args: JSONValue, timeout: Duration? = nil, read: (JSONValue) throws -> T) async throws -> T {
        guard let line = line?() else { throw RemoteError.notSent(link.offlineSince(id)) }
        return try await read(Self.overLine {
            guard let timeout, let core = line as? CoreLine else { return try await line.command(id, workspace: nil, args: args) }
            return try await core.call("command.run", .object(["id": .string(id), "args": args]), timeout: timeout)
        })
    }

    public var dedupes: Bool {
        hello?.requests ?? false
    }

    public var reports: Bool {
        hello?.reports ?? false
    }

    public var macName: String {
        computer.name
    }

    public func report(text: String, mac: Bool, files: [(name: String, data: Data)], requestId: String) async throws -> String {
        let device = device
        let appVersion = appVersion
        let args = Self.reportParams(text: text, mac: mac, files: files, requestId: requestId, device: device, appVersion: appVersion)
        return try await authorized("method=report") {
            try await tell("remote.device-report", args, timeout: Self.reportTimeout) { answer in
                if let refused = answer["refused"]?.stringValue, !refused.isEmpty { throw RemoteError.server(code: "refused", message: refused) }
                guard let id = answer["id"]?.stringValue else { throw RemoteError.badResponse }
                return id
            }
        }
    }

    private static func reportParams(text: String, mac: Bool, files: [(name: String, data: Data)], requestId: String, device: DeviceIdentity?, appVersion: String) -> JSONValue {
        var params: [String: JSONValue] = [
            "requestId": .string(requestId),
            "text": .string(text),
            "appVersion": .string(appVersion),
            "mac": .bool(mac),
            "files": .array(files.map { .object(["name": .string($0.name), "data": .string($0.data.base64EncodedString())]) }),
        ]
        if let device {
            params["device"] = .string(device.name)
            params["model"] = .string(device.model)
        }
        return .object(params)
    }

    public func command<T: Decodable & Sendable>(_ id: String, workspace: String?, args: JSONValue?, as type: T.Type) async throws -> T {
        try await command(id, workspace: workspace, args: args).decode(type)
    }

    public var supportsUI: Bool {
        hello?.ui ?? false
    }

    public func workspaceUI(_ workspace: String) -> WorkspaceUI {
        if let live = interfaces[workspace]?.value { return live }
        interfaces = interfaces.filter { $0.value.value != nil }
        let ui = WorkspaceUI(connection: self, workspace: workspace)
        interfaces[workspace] = WeakInterface(value: ui)
        return ui
    }

    func uiSections() async throws -> [SectionInfo] {
        try await authorized("method=uiSections") {
            guard let line = line?() else { throw RemoteError.notSent(link.offlineSince("ui.sections")) }
            return try await Self.overLine { try await line.call("ui.sections", .object([:])).decode([SectionInfo].self) }
        }
    }

    private func authorized<T: Sendable>(_ what: String, _ call: () async throws -> T) async throws -> T {
        guard !isEnded else { throw RemoteError.unauthorized }
        guard isHeld?() != true else { throw RemoteError.notSent(isReplacing?() == true ? "\(computer.name) is being paired again" : "This device still removes the old work of \(computer.name)") }
        do {
            let answer = try await call()
            if isEnded { throw RemoteError.unreachable("the pairing ended") }
            return answer
        } catch let error as RemoteError where !isEnded && (error == .unauthorized || error == .relayRevoked) {
            note(.command, "failed \(what) err=" + EventLog.code(error))
            revoke(error)
            // Refused because of our own new pairing: it did not run, and it waits for the end of that.
            if error == .unauthorized, revokedBy == nil { throw RemoteError.notSent("\(computer.name) is being paired again") }
            throw error
        } catch RemoteError.unauthorized {
            throw RemoteError.notSent("\(computer.name) was paired again")
        } catch is CancellationError {
            throw CancellationError()
        } catch {
            note(.command, "failed \(what) err=" + EventLog.code(error))
            throw error
        }
    }

    public func sendMacs(_ macs: [MacTag]) async {
        guard asks, let list = try? JSONValue.encoding(macs) else { return }
        guard let result = try? await tell("remote.macs", .object(["macs": list]), read: { $0 }), asks else { return }
        if let info = try? result["computer"]?.decode(ComputerInfo.self), info != self.info {
            identify(info)
            onIdentity?()
        }
        if let route = try? result["tunnel"]?.decode(RelayRoute.self) { onTunnel?(route) }
    }

    private var asks: Bool { !isEnded && isHeld?() != true }

    /// If the Mac still takes the token of this pairing.
    enum Access: Sendable {
        case valid, revoked, unknown
    }

    /// Asked at the addresses that this pairing knows, never at those of a new pairing link: a false link must not get the token.
    func access() async -> Access {
        if revokedBy == .unauthorized { return .revoked }
        readKeys()
        guard !isKeyless, asks, line?() != nil else { return .unknown }
        do {
            _ = try await uiSections()
            return asks ? .valid : .unknown
        } catch { return revokedBy == .unauthorized ? .revoked : .unknown }
    }

    @ObservationIgnored private var leaving = false
    @ObservationIgnored private var registration: Task<Void, Never>?

    func leave() async {
        leaving = true
        guard let channel = line?() else { return }
        await registration?.value
        try? await Self.push(PushToken(token: "", environment: ""), on: channel)
    }

    private static func push(_ token: PushToken, on channel: any CoreChannel) async throws {
        let args = JSONValue.object(["token": .string(token.token), "environment": .string(token.environment)])
        _ = try await channel.command("remote.device-push-token", workspace: nil, args: args)
    }

    public func sendPushToken(_ token: PushToken) async {
        guard asks, !leaving, let channel = line?() else { return }
        let task = Task { [registration] in
            await registration?.value
            do { try await Self.push(token, on: channel) } catch {}
        }
        registration = task
        await task.value
    }

    public func setColour(_ colour: MacColour) async throws -> Computer {
        try await setIdentity("remote.device-colour", ["colour": .string(colour.rawValue)])
    }

    public func setName(_ name: String) async throws -> Computer {
        try await setIdentity("remote.device-name", ["name": .string(name)])
    }

    public var renames: Bool {
        hello?.rename ?? false
    }

    private func setIdentity(_ id: String, _ args: [String: JSONValue]) async throws -> Computer {
        do {
            identify(try await tell(id, .object(args)) { try ($0["computer"] ?? $0).decode(ComputerInfo.self) })
            return computer
        } catch let error as RemoteError where error == .unauthorized || error == .relayRevoked {
            revoke(error)
            throw error
        }
    }

    /// The workspace dot, the offline row and More all use this status.
    public var link: LinkStatus {
        guard state != .unauthorized, let line = lineStatus?() else {
            var own = feed
            if !showsBanner, own.state == .offline(nil) { own.state = .connecting }
            return own
        }
        return line
    }

    /// The old stream alone: the pages that it feeds act by it.
    private var feed: LinkStatus {
        let state: LinkStatus.State = switch state {
        case .online: .online
        case .connecting: .connecting
        case .unauthorized: revokedBy == nil ? .unpaired : .revoked(relay: revokedBy == .relayRevoked)
        case .offline(let reason): .offline(reason)
        }
        return LinkStatus(computer: computer.name, state: state, lastSeen: lastSeen)
    }

    public var presence: String {
        link.presence
    }

    /// A try to connect is still offline: an open menu that changes with each try goes back to its top.
    public var isOffline: Bool {
        switch link.state {
        case .offline, .connecting: true
        case .online, .revoked, .unpaired: false
        }
    }

    public var shortPresence: String {
        link.shortPresence
    }

    public var offlineDetail: String? {
        link.offlineDetail
    }

    public var blocked: String? {
        blocked("answer")
    }

    public func blocked(_ action: String) -> String? {
        feed.blockedSince(action)
    }

    public func failure(_ error: any Error, action: String) -> String {
        switch error as? RemoteError {
        case .notSent?: feed.offlineSince(action)
        case .unreachable?: "\(computer.name) stopped answering — it may have gone through, check before trying again"
        case let remote?: remote.message
        case nil: error.localizedDescription
        }
    }

    public var canWrite: Bool {
        state != .unauthorized
    }

    public func supports(_ command: String) -> Bool {
        hello?.commands.contains(command) ?? false
    }

    public var voiceAvailable: Bool {
        guard hello != nil else { return true }
        return supports("voice.start") && (!supports(Self.voiceSettings) || voiceEnabled == true)
    }

    /// Every mic outside a text field, and voice mode.
    public var assistantAvailable: Bool {
        voiceAvailable && !dictationOnly
    }

    public var voiceModeAvailable: Bool {
        guard hello != nil else { return false }
        return supports(Self.voiceModeCommand) && assistantAvailable
    }

    func heard(_ event: BusEvent) {
        guard !isEnded, state != .unauthorized else { return }
        lastSeen = .now
        lastEventID = event.seq
        take(event)
    }

    private func take(_ event: BusEvent) {
        switch event.topic {
        case Self.voiceSettingsTopic:
            voiceSeq += 1
            show(voice: event.payload)
        case Self.awakeTopic:
            if supports(Self.awakeState), let state = try? event.payload.decode(AwakeState.self) { show(awake: state) }
        case Self.usageTopic:
            guard supports(Self.usageCommand), let state = try? event.payload.decode(UsageReport.self) else { break }
            show(usage: state)
        case Self.identityTopic:
            if let info = try? event.payload["computer"]?.decode(ComputerInfo.self) { identify(info) }
        default: break
        }
        emit(.event(event))
    }

    private var info: ComputerInfo { ComputerInfo(id: computer.id, name: computer.name, colour: computer.colour, model: computer.model) }

    private func identify(_ info: ComputerInfo) {
        guard info.id == computer.id else { return }
        computer.name = info.name
        if let colour = info.colour { computer.colour = colour }
        if let model = info.model { computer.model = model }
    }

    private func loadSettings() {
        settingsTask?.cancel()
        settingsTask = Task { [weak self] in
            await self?.loadVoiceSettings()
            await self?.loadUsage()
            await self?.loadAwake()
        }
    }

    private func loadVoiceSettings() async {
        guard supports(Self.voiceSettings) else {
            show(voice: nil)
            return
        }
        let seq = voiceSeq
        guard let settings = try? await command(Self.voiceSettings, workspace: nil, args: nil), !Task.isCancelled, seq == voiceSeq else { return }
        show(voice: settings)
    }

    private func show(voice settings: JSONValue?) {
        voiceEnabled = settings?["enabled"]?.boolValue
        dictationOnly = settings?["dictationOnly"]?.boolValue ?? false
    }

    private func loadAwake() async {
        guard supports(Self.awakeState) else {
            if awake != nil { show(awake: nil) }
            return
        }
        let seq = awakeSeq
        do {
            let state = try await command(Self.awakeState, workspace: nil, args: nil, as: AwakeState.self)
            guard !Task.isCancelled, seq == awakeSeq else { return }
            show(awake: state)
        } catch RemoteError.server {
            guard !Task.isCancelled, seq == awakeSeq else { return }
            show(awake: nil)
        } catch {
        }
    }

    private func loadUsage() async {
        guard supports(Self.usageCommand) else {
            if usage != nil { show(usage: nil) }
            return
        }
        await askUsage(Self.usageCommand)
    }

    /// Asks each provider that can tell. It runs no turn. A Mac from before this command has only what its turns told.
    public func refreshUsage() async -> Bool {
        if supports(Self.refreshUsageCommand) { return await askUsage(Self.refreshUsageCommand) }
        return await askUsage(Self.usageCommand)
    }

    @discardableResult
    private func askUsage(_ id: String) async -> Bool {
        let seq = usageSeq
        guard let state = try? await command(id, workspace: nil, args: nil, as: UsageReport.self) else { return false }
        if !Task.isCancelled, seq == usageSeq { show(usage: state) }
        return true
    }

    private func show(usage state: UsageReport?) {
        usageSeq += 1
        usageReset?.cancel()
        if let next = state?.nextReset(after: .now) {
            // The Mac tells which window counts after the reset. It publishes nothing by itself then.
            usageReset = Task { [weak self] in
                try? await Task.sleep(for: .seconds(next.timeIntervalSinceNow + 1), clock: .continuous)
                if !Task.isCancelled, self?.state == .online { await self?.loadUsage() }
            }
        }
        guard state != usage else { return }
        usage = state
        save()
    }

    public func setAwake(mode: String, hours: Int? = nil) async throws {
        var args: [String: JSONValue] = ["mode": .string(mode)]
        if let hours { args["hours"] = .number(Double(hours)) }
        let seq = awakeSeq
        let state = try await command(Self.awakeSet, workspace: nil, args: .object(args), as: AwakeState.self)
        guard seq == awakeSeq else { return }
        show(awake: state)
    }

    private func show(awake state: AwakeState?) {
        awakeSeq += 1
        guard state != awake else { return }
        awake = state
        save()
    }

    private func revoke(_ reason: RemoteError = .unauthorized) {
        // The line is closed until the new pairing is over; this is its doing.
        if reason == .unauthorized, isReplacing?() == true { return }
        revokedBy = reason
        move(to: .unauthorized)
        saveEvents()
        // The accounts of the Mac leave this device with the access.
        if usage != nil { show(usage: nil) }
        hello = nil
        show(voice: nil)
        awake = nil
        workspaces = []
        answers.clear()
        answerCounts.removeAll()
        accepted.removeAll()
        endRun()
        refreshTask?.cancel()
        refreshTask = nil
        refreshQueued = false
        refreshRun &+= 1
    }

    private func emit(_ signal: ConnectionSignal) {
        for listener in listeners.values {
            listener(signal)
        }
    }
}


extension DeviceIdentity {
    var link: LinkDevice { model.hasPrefix("iPad") ? .pad : .phone }
}

private struct WeakInterface {
    weak var value: WorkspaceUI?
}
