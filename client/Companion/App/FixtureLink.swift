import Foundation
import Observation

import ClubmateClient
import CompanionKit

struct FixtureMac: Sendable {
    static let relayHost = "relay.clubmate.test"
    static let relayKey = "B6N8vBQgk8i3VdwbEOhstCY3StFqqFPtC9_AsrhtHHw"
    static let relayKid = "aaa8fff703b50b22"
    static let homeWorkspace = "prj_00000000000000f0"

    static let studio = FixtureMac(id: "mac-mock", name: "Mac Studio", colour: "blue", model: "desktop", host: "100.101.1.2", workspaces: [("prj_00000000000000f1", "shop"), ("prj_00000000000000f2", "clubmate")])
    /// With `-sameWorkspace` two computers use one workspace id, as copies of one folder do.
    static let pro = FixtureMac(id: "mac-pro", name: "MacBook Pro", colour: "magenta", model: "laptop", host: "100.101.1.3", workspaces: [(FixtureFlags.bool(forKey: "sameWorkspace") ? studio.workspaces[0].id : "prj_00000000000000f3", "infra")])
    static let air = FixtureMac(id: "mac-air", name: "MacBook Air", colour: "graphite", model: "laptop", host: "100.101.1.4", workspaces: [("prj_00000000000000f4", "shop-api")])

    let id: String
    let name: String
    let colour: String
    let model: String
    let host: String
    let workspaces: [(id: String, name: String)]

    /// The id of a sample Mac stands for a fresh invitation: a real one is good for 5 minutes only.
    static func invitation(_ text: String) -> String {
        [studio, pro, air].first { $0.id == text }?.link ?? text
    }

    var link: String {
        "clubmate://pair?v=3&c=ABCDEF&h=\(host)&p=47622&id=\(id)&n=\(name.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? name)&k=\(Self.relayKey)&e=\(Int(Date.now.timeIntervalSince1970) + 240)"
    }
}

@MainActor
@Observable
final class FixtureLink: PhoneLink {
    private(set) var status: LinkStatus
    private(set) var path: NetworkPath?
    private(set) var log = ConnectionLog()
    @ObservationIgnored private let computer: Computer
    @ObservationIgnored private let book: FixtureBook
    @ObservationIgnored private let server: (any FixtureCommands)?
    @ObservationIgnored private let offlineAfter: Duration?
    @ObservationIgnored private var handlers: [UUID: @MainActor (Connection.Change) -> Void] = [:]
    @ObservationIgnored private var joined: (channel: FixtureChannel, signedIn: ClientSignedIn)?
    @ObservationIgnored private var cut: Task<Void, Never>?
    @ObservationIgnored private var isOut = false
    @ObservationIgnored private var confirmation: Task<Void, Never>?

    init(_ computer: Computer, docs directory: URL, server: (any FixtureCommands)? = nil, offlineAfter: Duration? = nil) {
        self.server = server
        self.computer = computer
        self.offlineAfter = offlineAfter
        book = FixtureBook(docs: directory, demo: server == nil)
        status = LinkStatus(computer: computer.name, lastSeen: .now)
    }

    @discardableResult
    func observe(_ handler: @escaping @MainActor (Connection.Change) -> Void) -> UUID {
        let id = UUID()
        handlers[id] = handler
        if let joined { handler(.joined(joined.channel, joined.signedIn)) }
        return id
    }

    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        guard let joined else { throw ChannelError.notSent }
        return try await joined.channel.call(method, params)
    }

    func start(background: Bool) {
        guard joined == nil, !isOut, offlineAfter != .zero else { return }
        let plugins = ["agents", "factory", "backlog", "wiki", "cron", "triggers", "processes", "docs"].map { JSONValue.object(["id": .string($0), "name": .string($0.capitalized), "version": .string("1"), "state": .string("running"), "lastError": .string("")]) }
        let hello = JSONValue.object([
            "computer": .object(["id": .string(computer.id), "name": .string(computer.name)]),
            "core": .object(["version": .string("1"), "protocol": .number(1), "minProtocol": .number(1)]),
            "subject": .object(["person": .string("owner"), "device": .string(computer.id), "local": .bool(true), "kind": .string("app"), "rights": .array(["owner", "work.see", "board.watch", "board.act", "board.build", "agent.prompt", "admin", "land"].map(JSONValue.string))]),
            "plugins": .array(plugins), "caps": .array([]),
        ])
        guard let signedIn = try? hello.decode(ClientSignedIn.self) else { return }
        let channel = FixtureChannel(book, server: server)
        joined = (channel, signedIn)
        status.state = .online
        path = .tailnet
        log.record(ConnectionAttempt(at: .now, step: .hello, ok: true, milliseconds: 120, path: path))
        tell(.joined(channel, signedIn))
        guard let offlineAfter else { return }
        cut = Task { [weak self] in
            try? await Task.sleep(for: offlineAfter)
            guard !Task.isCancelled, let self else { return }
            isOut = true
            stop()
        }
    }

    func stop() {
        cut?.cancel()
        guard joined != nil else { return }
        joined = nil
        path = nil
        status.state = .offline(nil)
        status.lastSeen = .now
        tell(.left)
    }

    func setFront(_ front: Bool) -> Task<Void, Never> { Task {} }

    func settle() async {}

    func retry() { start(background: false) }

    func setPath(_ choice: PathChoice) throws {}

    let words: LinkFailure.Words? = nil

    var pathChoices: [PathChoice] { computer.relay == nil ? [] : [.auto, .tailnet, .relay] }

    /// Sample data has no transport that could prove a computer: it stands for one on this device.
    func trust(_ computer: String, device: DeviceIdentity, in store: ComputerStore) -> QueueTrust? { .local }

    func setConfirmationHandler(_ handler: CoreLine.ConfirmationHandler?) {
        confirmation?.cancel()
        confirmation = nil
        #if DEBUG
        guard let handler, let flag = CommandLine.arguments.firstIndex(of: "-confirm"), let text = CommandLine.arguments.dropFirst(flag + 1).first,
              let params = try? JSONDecoder().decode(JSONValue.self, from: Data(text.utf8)) else { return }
        confirmation = Task {
            try? await Task.sleep(for: .seconds(2))
            guard !Task.isCancelled else { return }
            let answer = try? await handler(params)
            FixtureLog.add("confirm " + (answer.map { $0 ? "allowed" : "denied" } ?? "no answer"))
        }
        #endif
    }

    func makeCheck(probe: (any NetworkProbe)?) -> ConnectionCheck {
        ConnectionCheck(hosts: computer.hosts, port: computer.port, transport: URLSessionTransport(), policy: .tailnet, probe: probe ?? FixtureProbe(failing: false), talker: FixtureTalker(), computer: computer.name, device: ClientHost.device)
    }

    private func tell(_ change: Connection.Change) {
        for handler in handlers.values { handler(change) }
    }
}

private struct FixtureTalker: CheckTalker {
    private struct Talk: CheckTalk {
        func live() async throws -> [ClientPlugin] { [] }
        func close() async {}
    }

    func open(_ route: CheckRoute) async throws -> any CheckTalk { Talk() }
}

struct FixtureBook: Sendable {
    static let screens = load(Bundle.main.url(forResource: "screens", withExtension: "json"))
    private static let pages: [String: JSONValue] = Dictionary(((screens["screens"]?.arrayValue ?? []) + BacklogFixture.screens).map { (key($0["route"]?.stringValue, $0["params"]), $0["body"] ?? .null) }) { $1 }
    let sections: [JSONValue]
    private let transcript: JSONValue
    private let board: JSONValue?
    private let docs: [String: JSONValue]
    /// The recorded page. The sample of the store shows a shorter one.
    private let agents: JSONValue

    private let demo: Bool

    init(docs directory: URL, demo: Bool) {
        self.demo = demo
        sections = (Self.load(directory.appending(path: "sdui.json"))["sections"]?.arrayValue ?? []) + [FactoryFixture.section, WikiFixture.section]
        transcript = Self.load(directory.appending(path: "agents-transcript.json"))
        agents = demo ? .null : Self.load(directory.appending(path: "agents.list.json"))
        // The recording wraps the board in native slot controls without screen node IDs.
        let recording = Self.load(directory.appending(path: "factory-simple.json"))[FactoryFixture.board]
        board = recording?["children"]?.arrayValue?.first?["children"]?.arrayValue?.first { $0["type"]?.stringValue == "board" }
        let listed = Self.load(directory.appending(path: "docs-list.json"))["docs"]?.arrayValue ?? []
        let read = Self.load(directory.appending(path: "docs-read.json"))["docs"]?.arrayValue ?? []
        docs = Dictionary((listed + read).compactMap { doc in doc["path"]?.stringValue.map { ($0, doc) } }) { $1 }
    }

    static func load(_ file: URL?) -> JSONValue {
        guard let file, let data = try? Data(contentsOf: file) else { return .null }
        return (try? JSONDecoder().decode(JSONValue.self, from: data)) ?? .null
    }

    private static func key(_ route: String?, _ params: JSONValue?) -> String {
        (route ?? "") + (params?.objectValue ?? [:]).filter { $0.value.stringValue?.isEmpty == false }.sorted { $0.key < $1.key }.map { "&\($0.key)=\($0.value.stringValue ?? "")" }.joined()
    }

    static func wikiPage(at path: String) -> (id: String, title: String)? {
        (screens["screens"]?.arrayValue ?? []).lazy.compactMap { screen in
            guard screen["route"]?.stringValue == "wiki.page", let id = screen["params"]?["page"]?.stringValue, path.hasSuffix("/wiki/" + id) else { return nil }
            return (id, screen["body"]?["meta"]?["title"]?.stringValue ?? id)
        }.first
    }

    func body(_ route: String, _ params: JSONValue?, in workspace: String? = nil) -> JSONValue? {
        #if DEBUG
        if let page = FactoryChangesFixture.body(route, params) { return page }
        #endif
        if let page = FactoryFixture.question(route, params) { return page }
        if route == "factory.home", !demo, FixtureFlags.bool(forKey: "noBoards") || workspace != FixtureMac.studio.workspaces[0].id {
            return .object(["tree": .object(["type": .string("list"), "id": .string("boards/touch"), "props": .object(["items": .array([])])])])
        }
        if route == "factory.home" || route == "factory.board" || (demo && (route == "agents.list" || route == "agents.session")) {
            return sample(route, params)
        }
        if route == ScreenRoute.agentsList, agents != .null { return .object(["tree": agents, "meta": .object(["title": .string("Agents")])]) }
        if workspace == FixtureMac.homeWorkspace, route == ScreenRoute.backlogList { return BacklogFixture.home }
        if WikiFixture.gone(params?["page"]?.stringValue) { return nil }
        if route == "docs.doc", let path = params?["path"]?.stringValue, let doc = docs[path] { return Self.document(path, doc) }
        if let body = Self.pages[Self.key(route, params)] { return body }
        guard case .object(var plain)? = params, let words = (plain.removeValue(forKey: "search") ?? plain.removeValue(forKey: "filter"))?.stringValue?.lowercased() else { return nil }
        return Self.pages[Self.key(route, .object(plain))].map { Self.found(words, in: $0) }
    }

    // Adapt the bundled recording to the screen channel. The row carries its own local destination.
    private func sample(_ route: String, _ params: JSONValue?) -> JSONValue? {
        func page(_ title: String, _ tree: JSONValue) -> JSONValue {
            .object(["tree": tree, "meta": .object(["title": .string(title)])])
        }
        func list(_ title: String, _ id: String, _ label: String, _ target: String, _ key: String, _ item: String) -> JSONValue {
            let row = JSONValue.object(["id": .string(item), "label": .string(label)])
            let select = JSONValue.object(["do": .string("push"), "route": .string(target), "params": .object([key: .string(item)])])
            return page(title, .object(["type": .string("list"), "id": .string(id), "props": .object(["items": .array([row])]), "on": .object(["select": select])]))
        }
        if route == "factory.home" { return list("Factory", "boards/touch", "Product board", "factory.board", "board", "fb_1") }
        if route == "factory.board" {
            guard params?["board"]?.stringValue == "fb_1", let board else { return nil }
            return page("Product board", board)
        }
        guard let session = transcript["session"], let id = session["id"]?.stringValue, let title = session["title"]?.stringValue else { return nil }
        if route == "agents.list" { return list("Agents", "sessions", title, "agents.session", "session", id) }
        guard params?["session"]?.stringValue == id else { return nil }
        let lines = (transcript["entries"]?.arrayValue ?? []).compactMap { $0["text"]?.stringValue }
        let content = JSONValue.object(["type": .string("markdown"), "id": .string("conversation"), "props": .object(["text": .string(lines.joined(separator: "\n\n"))])])
        return page(title, .object(["type": .string("scroll"), "id": .string("$"), "children": .array([content])]))
    }

    func has(_ path: String) -> Bool { docs[path] != nil }

    private static func document(_ path: String, _ doc: JSONValue) -> JSONValue {
        let name = URL(filePath: path).lastPathComponent
        let props: [String: JSONValue] = ["html": doc["html"] ?? .string("<h1>\(name)</h1><p>A doc from the workspace.</p>"), "kind": doc["kind"] ?? .string("markdown"), "path": .string(path), "rev": .number(1), "size": .string("fill")]
        func node(_ type: String, _ id: String, _ props: [String: JSONValue], _ extra: [String: JSONValue] = [:]) -> JSONValue {
            .object(["type": .string(type), "id": .string(id), "props": .object(props)].merging(extra) { $1 })
        }
        let header = node("header", "header", ["title": .string(name)])
        let open = JSONValue.object(["select": .object(["do": .string("event"), "action": .string("openDoc")])])
        let tree = node("stack", "$", ["direction": .string("vertical")], ["children": .array([header, node("document", "doc", props, ["on": open])])])
        return .object(["tree": tree, "meta": .object(["title": doc["title"] ?? .string(name)])])
    }

    private static func found(_ words: String, in body: JSONValue) -> JSONValue {
        func holds(_ item: JSONValue) -> Bool {
            let cells = item["cells"]?.arrayValue?.compactMap { $0["text"]?.stringValue } ?? []
            return ([item["label"]?.stringValue ?? ""] + cells).contains { $0.lowercased().contains(words) }
        }
        func flat(_ items: [JSONValue]) -> [JSONValue] {
            items.flatMap { $0["children"]?.arrayValue.map(flat) ?? [$0] }
        }
        func cut(_ value: JSONValue) -> JSONValue {
            switch value {
            case .array(let items): return .array(items.map(cut))
            case .object(var fields):
                for (key, field) in fields {
                    guard key == "items" || key == "rows", let rows = field.arrayValue else {
                        fields[key] = cut(field)
                        continue
                    }
                    fields[key] = .array(flat(rows).filter(holds))
                }
                return .object(fields)
            default: return value
            }
        }
        return cut(body)
    }
}

protocol FixtureCommands: Sendable {
    func listen(_ feed: AsyncStream<ChannelNotification>.Continuation) async
    func run(_ call: JSONValue, method requested: String?) async throws -> JSONValue
}

final class FixtureChannel: CoreChannel {
    let notifications: AsyncStream<ChannelNotification>
    private let feed: AsyncStream<ChannelNotification>.Continuation
    private let book: FixtureBook
    private let server: (any FixtureCommands)?
    private let answers = FactoryAnswers()

    init(_ book: FixtureBook, server: (any FixtureCommands)? = nil) {
        self.book = book
        self.server = server
        (notifications, feed) = AsyncStream.makeStream()
        if let server { Task { [feed] in await server.listen(feed) } }
    }

    func close() async { feed.finish() }

    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        let wait = FixtureFlags.double(forKey: "latency")
        if wait > 0 { try await Task.sleep(for: .milliseconds(wait)) }
        if params["ifTag"] != nil {
            let items = try await call(method, .object([:]))
            return .object(["tag": .string(UUID().uuidString), "items": items])
        }
        switch method {
        case "workspace.list", "ui.sections":
            if let server { return try await server.run(.null, method: method == "workspace.list" ? "workspaces" : "uiSections") }
            if method == "ui.sections" { return .array(book.sections) }
            return .array(FixtureMac.studio.workspaces.prefix(1).map { .object(["id": .string($0.id), "name": .string($0.name)]) })
        case "command.list":
            if server == nil {
                let commands = AgentsPluginInfo.requiredCommands + BacklogPluginInfo.requiredCommands
                return .array(commands.map { .object(["id": .string($0)]) })
            }
            let hello = try await server?.run(.null, method: "hello")
            return .array(hello?["commands"]?.arrayValue?.map { .object(["id": $0]) } ?? [])
        case "ui.screens":
            let routes = ["agents.list", "agents.session", "factory.home", "factory.board", "factory.card", "factory.gate", "factory.changes"].map { JSONValue.object(["id": .string($0)]) }
            return .array((FixtureBook.screens["routes"]?.arrayValue ?? []) + BacklogFixture.routes + routes)
        case "ui.open":
            guard let body = book.body(params["route"]?.stringValue ?? "", params["params"], in: params["workspace"]?.stringValue) else { throw ChannelError.refused(code: 0, reason: "gone", message: "not found") }
            let sub = UUID().uuidString
            if params["route"]?.stringValue == "factory.card" { await answers.opened(sub) }
            #if DEBUG
            if params["route"]?.stringValue == "factory.home", FixtureFlags.bool(forKey: "cycleBoards"), let rows = body["tree"]?["props"]?["items"] {
                Task { [feed] in
                    for (offset, items) in [JSONValue.array([]), rows].enumerated() {
                        try await Task.sleep(for: .seconds(4))
                        let op = JSONValue.object(["op": .string("set"), "id": .string("boards/touch"), "props": .object(["items": items])])
                        let frame = JSONValue.object(["sub": .string(sub), "epoch": .string("fixture"), "base": .number(Double(offset + 1)), "rev": .number(Double(offset + 2)), "ops": .array([op])])
                        feed.yield(ChannelNotification(method: "ui.frame", params: frame))
                    }
                }
            }
            #endif
            return .object(["sub": .string(sub), "epoch": .string("fixture"), "rev": .number(1), "reset": body])
        case "ui.read":
            return .object(["screens": .array((params["screens"]?.arrayValue ?? []).map { screen in
                book.body(screen["route"]?.stringValue ?? "", screen["params"], in: params["workspace"]?.stringValue).map { .object(["rev": .number(1), "reset": $0]) } ?? .object(["rev": .number(0), "gone": .bool(true)])
            })])
        case "ui.act":
            if params["node"]?.stringValue == FactoryFixture.answer {
                // A slow computer: the second tap comes before the reply.
                try await Task.sleep(for: .seconds(1))
                feed.yield(await answers.next())
            }
            return acted(params)
        case "command.run":
            #if DEBUG
            FixtureLog.add("run " + (params["id"]?.stringValue ?? ""))
            #endif
            return try await server?.run(params, method: nil) ?? .object([:])
        default:
            return .object([:])
        }
    }

    private func acted(_ press: JSONValue) -> JSONValue {
        #if DEBUG
        if let answer = FactoryChangesFixture.acted(press) { return answer }
        #endif
        func push(_ route: String, _ params: [String: String]) -> JSONValue {
            .object(["ok": .bool(true), "nav": .object(["push": .object(["route": .string(route), "params": .object(params.mapValues(JSONValue.string))])])])
        }
        let value = press["value"]?.stringValue ?? press["item"]?.stringValue ?? ""
        switch press["action"]?.stringValue {
        case "openDoc":
            let (path, anchor) = DocLink.split(value)
            if let page = FixtureBook.wikiPage(at: path) { return push("wiki.page", ["page": page.id]) }
            guard book.has(path) || book.body("docs.doc", .object(["path": .string(path)])) != nil else { return .object(["ok": .bool(false), "code": .string("gone"), "message": .string("The file is not there any more")]) }
            return push("docs.doc", ["path": path].merging(anchor.map { ["anchor": $0] } ?? [:]) { $1 })
        case "select" where press["route"]?.stringValue == "processes.list":
            let parts = value.split(separator: "-").map(String.init)
            guard parts.count == 2 else { break }
            return push("processes.process", ["pid": parts[0], "start": parts[1]])
        default: break
        }
        return .object(["ok": .bool(true)])
    }
}
