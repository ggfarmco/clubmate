import Foundation
import Observation

import ClubmateClient
import CompanionKit

@MainActor
@Observable
final class FixtureLink: PhoneLink {
    private(set) var status: LinkStatus
    private(set) var path: NetworkPath?
    private(set) var log = ConnectionLog()
    @ObservationIgnored private let computer: Computer
    @ObservationIgnored private let book: FixtureBook
    @ObservationIgnored private let offlineAfter: Duration?
    @ObservationIgnored private var handlers: [UUID: @MainActor (Connection.Change) -> Void] = [:]
    @ObservationIgnored private var joined: (channel: FixtureChannel, signedIn: ClientSignedIn)?
    @ObservationIgnored private var cut: Task<Void, Never>?
    @ObservationIgnored private var isOut = false

    init(_ computer: Computer, docs directory: URL, offlineAfter: Duration? = nil) {
        self.computer = computer
        self.offlineAfter = offlineAfter
        book = FixtureBook(docs: directory)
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
        let plugins = ["backlog", "wiki", "cron", "triggers", "processes", "docs"].map { JSONValue.object(["id": .string($0), "name": .string($0.capitalized), "version": .string("1"), "state": .string("running"), "lastError": .string("")]) }
        let hello = JSONValue.object([
            "computer": .object(["id": .string(computer.id), "name": .string(computer.name)]),
            "core": .object(["version": .string("1"), "protocol": .number(1), "minProtocol": .number(1)]),
            "subject": .object(["person": .string("owner"), "device": .string("fixture"), "local": .bool(false), "kind": .string("client"), "rights": .array(["admin", "work.see"].map(JSONValue.string))]),
            "plugins": .array(plugins), "caps": .array([]),
        ])
        guard let signedIn = try? hello.decode(ClientSignedIn.self) else { return }
        let channel = FixtureChannel(book)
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

    func retry() { start(background: false) }

    func setPath(_ choice: PathChoice) throws {}

    func makeCheck(probe: (any NetworkProbe)?) -> ConnectionCheck {
        ConnectionCheck(hosts: computer.hosts, port: computer.port, transport: URLSessionTransport(), policy: .tailnet, probe: probe ?? FixtureProbe(failing: false), talker: FixtureTalker(), computer: computer.name, device: ClientHost.device) { [weak self] in self?.retry() }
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
    private let docs: [String: JSONValue]

    init(docs directory: URL) {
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
        if workspace == FixtureMac.homeWorkspace, route == ScreenRoute.backlogList { return BacklogFixture.home }
        if WikiFixture.gone(params?["page"]?.stringValue) { return nil }
        if route == "docs.doc", let path = params?["path"]?.stringValue, let doc = docs[path] { return Self.document(path, doc) }
        if let body = Self.pages[Self.key(route, params)] { return body }
        guard case .object(var plain)? = params, let words = (plain.removeValue(forKey: "search") ?? plain.removeValue(forKey: "filter"))?.stringValue?.lowercased() else { return nil }
        return Self.pages[Self.key(route, .object(plain))].map { Self.found(words, in: $0) }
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

final class FixtureChannel: CoreChannel {
    let notifications: AsyncStream<ChannelNotification>
    private let feed: AsyncStream<ChannelNotification>.Continuation
    private let book: FixtureBook

    init(_ book: FixtureBook) {
        self.book = book
        (notifications, feed) = AsyncStream.makeStream()
    }

    func close() async { feed.finish() }

    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        let wait = FixtureFlags.double(forKey: "latency")
        if wait > 0 { try await Task.sleep(for: .milliseconds(wait)) }
        switch method {
        case "ui.screens":
            return .array((FixtureBook.screens["routes"]?.arrayValue ?? []) + BacklogFixture.routes)
        case "ui.open":
            guard let body = book.body(params["route"]?.stringValue ?? "", params["params"], in: params["workspace"]?.stringValue) else { throw ChannelError.refused(code: 0, reason: "gone", message: "not found") }
            return .object(["sub": .string(UUID().uuidString), "epoch": .string("fixture"), "rev": .number(1), "reset": body])
        case "ui.read":
            return .object(["screens": .array((params["screens"]?.arrayValue ?? []).map { screen in
                book.body(screen["route"]?.stringValue ?? "", screen["params"], in: params["workspace"]?.stringValue).map { .object(["rev": .number(1), "reset": $0]) } ?? .object(["rev": .number(0), "gone": .bool(true)])
            })])
        case "ui.act":
            return acted(params)
        default:
            return .object([:])
        }
    }

    private func acted(_ press: JSONValue) -> JSONValue {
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
