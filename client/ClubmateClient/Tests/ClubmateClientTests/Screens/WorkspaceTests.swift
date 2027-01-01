import CryptoKit
import Foundation
import XCTest

import ClubmateProtocol
@testable import ClubmateClient

private actor PageChannel: QueueChannel {
    nonisolated let hostKey: Data? = Data([1])
    nonisolated let (notifications, feed) = AsyncStream<ChannelNotification>.makeStream()
    private var tree: JSONValue
    private var revision = 1

    func replaceTree(_ json: String) throws {
        tree = try JSONDecoder().decode(JSONValue.self, from: Data(json.utf8))
        revision += 1
    }
    private(set) var acts: [ScreenAct] = []
    private var isGone = false

    func set(gone: Bool) { isGone = gone }

    init(_ tree: String) throws { self.tree = try JSONDecoder().decode(JSONValue.self, from: Data(tree.utf8)) }

    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        if method == "ui.open", isGone { throw ChannelError.refused(code: 0, reason: "gone", message: "unknown session") }
        switch method {
        case "workspace.list": return .array([.object(["id": .string("ws_1")])])
        case "ui.screens":
            if params["ifTag"] == tree["tag"] { return .object(["tag": tree["tag"] ?? .null]) }
            return tree
        case "ui.read":
            return .object(["screens": .array([.object(["rev": .number(Double(revision)), "reset": .object(["tree": tree])])])])
        case "ui.open": return .object(["sub": .string("s1"), "epoch": .string("e"), "rev": .number(Double(revision)), "reset": .object(["tree": tree])])
        case "ui.act":
            let act = try params.decode(ScreenAct.self)
            acts.append(act)
            if act.action == "add" {
                return .object(["ok": .bool(true), "nav": .object(["replace": .object(["route": .string("backlog.task"), "params": .object(["id": .string("155")])])])])
            }
            if act.action == "continue" {
                return .object(["ok": .bool(true), "current": .object(["existing": .bool(true), "session": .string("agt_other")]),
                    "nav": .object(["replace": .object(["route": .string("agents.session"), "params": .object(["session": .string("agt_other")])])])])
            }
            if act.action == "ask" {
                let refused = act.value?.stringValue?.contains("refused") == true
                return .object(["ok": .bool(!refused), "message": .string(refused ? "Edit refused" : "")])
            }
            if act.action == "connectAnswer" {
                try feed.yield(ChannelNotification(method: "bus.event", params: .object(["event": .encoding(BusEvent(seq: 1, topic: "workspace.updated"))])))
                try await Task.sleep(for: .milliseconds(100))
                return .object(["ok": .bool(true)])
            }
            guard ["took", "opened", "comment", "note", "flowAnswer"].contains(act.action) else { throw ChannelError.lost }
            return .object(["ok": .bool(true)])
        default: return .object([:])
        }
    }

    func close() async {}
}

@MainActor
final class WorkspaceTests: XCTestCase {
    func testSavedDocumentFollowsRequestedAnchor() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        let queue = try await Outbox.open(storage)
        let client = ClientWorkspace(ref: ref.workspace, env: ScreenEnv(idiom: "phone", width: "compact", input: "touch"), caps: nil, storage: storage, queue: queue) { _, _ in }
        for file in ["Date", "Fig"] {
            var saved = ScreenRef(workspace: ref.workspace, route: "docs.doc", params: ["path": "/repo/" + file + ".md", "grant": "board"])
            if file == "Fig" { saved.params["anchor"] = "result" }
            var props: [String: JSONValue] = ["html": .string(file)]
            props["anchor"] = saved.params["anchor"].map(JSONValue.string)
            let copy = try ScreenCopy(reset: .object(["tree": .object(["id": .string("doc"), "type": .string("document"), "props": .object(props)])]), marks: nil)
            try await storage.keep(StoredScreen(body: copy.body, epoch: "source", rev: 42, at: Date()), for: saved)
            for anchor in ["more", "", "result"] {
                var target = saved
                target.params["anchor"] = anchor.isEmpty ? nil : anchor
                let model = client.open(target)
                try await until("loaded") { model.status != .loading }
                XCTAssertEqual(model.tree?.string("html"), file)
                XCTAssertEqual(model.tree?.string("anchor"), target.params["anchor"])
                client.close(target)
                if target != saved {
                    let invented = await client.stored(target)
                    XCTAssertNil(invented)
                }
            }
            for field in ["path", "grant", "extra"] {
                var mismatch = saved
                mismatch.params["anchor"] = "elsewhere"
                mismatch.params[field] = "different"
                let crossed = try await storage.documentCopy(mismatch)
                XCTAssertNil(crossed)
            }
            var other = saved
            other.params["grant"] = "other"
            let denied = client.open(other)
            try await until("unrelated") { denied.status != .loading }
            XCTAssertNil(denied.tree)
            client.close(other)
            for space in [WorkspaceRef(computer: "elsewhere", workspace: saved.workspace.workspace),
                          WorkspaceRef(computer: saved.workspace.computer, workspace: "elsewhere")] {
                other = saved
                other.workspace = space
                let crossed = try await storage.documentCopy(other)
                XCTAssertNil(crossed)
            }
            var removed = saved
            removed.params["anchor"] = "removed"
            try await storage.keep(StoredScreen(body: ScreenCopy.gone, epoch: "next", rev: 1, at: Date().addingTimeInterval(1)), for: removed)
            let latest = try await storage.documentCopy(saved)
            XCTAssertEqual(latest?.screen.body, ScreenCopy.gone)
        }
    }

    func testCatalogKeepsItemsOnlyForMatchingTags() async throws {
        let channel = try PageChannel(#"{"tag":"a","items":["agents.list"]}"#)
        let first = try await ClientCatalog<String>("ui.screens").refreshed(over: channel)
        let same = try await first.refreshed(over: channel)
        XCTAssertEqual(same.items, ["agents.list"])
        try await channel.replaceTree(#"{"tag":"b"}"#)
        do {
            _ = try await same.refreshed(over: channel)
            XCTFail("A different tag needs items")
        } catch ChannelError.lost {}
        try await channel.replaceTree(#"{"tag":"b","items":[]}"#)
        let removed = try await same.refreshed(over: channel)
        XCTAssertTrue(removed.items.isEmpty)
    }

    func testBoardIncludesItsStructuralChildren() {
        XCTAssertEqual(ClientWorkspace.caps(nodes: ["board": 1]).nodes?["boardColumn"], 1)
        XCTAssertNil(ClientWorkspace.caps(nodes: ["text": 1]).nodes?["boardColumn"])
    }

    private let ref = ScreenRef(workspace: WorkspaceRef(computer: "mac", workspace: "ws_1"), route: "demo.list")

    func testInlineRefusalReportsCompletionAndAllowsCorrection() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let tree = #"{"id":"question","type":"form","on":{"submit":{"do":"event","action":"ask"}},"children":[{"id":"workers","type":"textField"}]}"#
        var results: [String] = []
        let (client, page, _) = try await open(tree, in: folder) { _, effect in
            switch effect {
            case .inlineRefused(let press): results.append("inline " + press.node)
            case .refused: XCTFail("An inline error must not also open an alert")
            case .acted(let press, _): results.append("accepted " + press.node)
            default: break
            }
        }
        page.set("workers", .string("abc"))
        page.enter(node: "question", action: "submit", value: .string("refused"))
        try await until("inline error") { page.tree?.node("form.problem/text")?.string("text") == "Edit refused" }
        XCTAssertEqual(results, ["inline question"])
        XCTAssertNil(page.acting)
        XCTAssertEqual(page.tree?.node("workers")?.string("value"), "abc")
        page.set("workers", .string("6"))
        page.enter(node: "question", action: "submit", value: .string("6"))
        try await until("correction accepted") { results.last == "accepted question" }
        XCTAssertNil(page.tree?.node("form.problem"))
        client.close(ref)
    }

    func testOpenQueueButtonSendsOnlyCurrentSessionChoices() throws {
        let page = ScreenRef(workspace: ref.workspace, route: "agents.open")
        var presses: [ScreenPress] = []
        let model = ScreenModel(ref: page, behaves: ClientRoutes().behaviour(of: page.route), onSet: { _, _ in XCTFail("Changed draft") }, onSend: { presses.append($0) })
        let first = SDUINode(type: "choice", id: "a/open/oi-1", props: ["value": .string("Yes")])
        let second = SDUINode(type: "choice", id: "b/open/oi-1", props: ["other": .object(["value": .string("Tomorrow")])])
        let empty = SDUINode(type: "choice", id: "c/open/oi-1")
        model.tree = SDUINode(type: "keys", children: [second, first, empty])
        model.enter(node: "openQueue/send", action: "openSendAll", value: nil)
        let sent = try XCTUnwrap(presses.first?.value?["sessions"]?.arrayValue)
        XCTAssertEqual(sent.compactMap { $0["session"]?.stringValue }, ["a", "b"])
        XCTAssertEqual(sent.first?["answers"]?.arrayValue?.first?["option"], .string("Yes"))
        XCTAssertEqual(sent.last?["answers"]?.arrayValue?.first?["other"], .string("Tomorrow"))
        model.tree = SDUINode(type: "keys", children: [second, empty])
        model.enter(node: "openQueue/send", action: "openSendAll", value: nil)
        XCTAssertEqual(presses.count, 2)
        XCTAssertEqual(presses.last?.value?["sessions"], .array(Array(sent.dropFirst())))
    }

    private func until(_ what: String, _ met: @escaping @MainActor () -> Bool) async throws {
        for _ in 0..<800 where !met() { try await Task.sleep(for: .milliseconds(5)) }
        guard met() else { XCTFail("not in time: \(what)"); throw CancellationError() }
    }

    private func stored(_ title: String, seen: String, rev: Int64) throws -> StoredScreen {
        let screen = #"""
        {"state":{"open":{"type":"bool","default":false},"tab":{"type":"string","default":"all","scope":"kept"}},
        "tree":{"id":"ask","type":"form","children":[{"id":"title","type":"textField","props":{"value":"\#(title)","label":"Title"}}],
          "on":{"submit":{"do":"event","action":"save","offline":"queue","title":"Save the task","value":{"seen":"\#(seen)"}}}}}
        """#
        let copy = try ScreenCopy(reset: JSONDecoder().decode(JSONValue.self, from: Data(screen.utf8)), marks: nil)
        return StoredScreen(body: copy.body, epoch: "e", rev: rev, at: Date())
    }

    func testTypedTextSurvivesAndNeverHidesANewerChange() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        let queue = try await Outbox.open(storage)
        func client() -> ClientWorkspace {
            ClientWorkspace(ref: ref.workspace, env: ScreenEnv(idiom: "phone", width: "compact", input: "touch"), caps: nil, storage: storage, queue: queue) { _, _ in }
        }
        try await storage.keep(try stored("Bread", seen: "s1", rev: 1), for: ref)
        let first = client()
        var model = first.open(ref)
        try await until("copy") { model.tree != nil }
        model.set("title", .string("Milk"))
        model.set("tab", .string("mine"))
        model.set("open", .bool(true))
        first.close(ref)
        try await first.flush()

        try await storage.keep(try stored("Butter", seen: "s2", rev: 2), for: ref)
        let second = client()
        model = second.open(ref)
        try await until("again") { model.tree != nil }
        XCTAssertEqual(model.tree?.children.first?.props["value"], .string("Milk"))
        model.send(node: "ask", action: "save", value: .object(["title": .string("Milk")]))
        try await until("sent") { queue.actions.count == 1 && model.tree?.children.first?.props["value"] == .string("Butter") }
        let sent = try XCTUnwrap(queue.actions.first)
        XCTAssertEqual(sent.act.state, .object(["open": .bool(false), "tab": .string("mine")]))
        XCTAssertEqual(sent.act.seen, "s1", "the text was typed over Bread, not over Butter")
        XCTAssertEqual(sent.text, "Milk")

        try await queue.cancel(sent.id)
        try await until("undone") { model.tree?.children.first?.props["value"] == .string("Milk") }
    }

    private func open(_ tree: String, now: @escaping () -> Date = { Date() }, in folder: URL, at address: ScreenRef? = nil, effect: @escaping (ScreenModel, ScreenEffect) -> Void = { _, _ in }) async throws -> (ClientWorkspace, ScreenModel, PageChannel) {
        let ref = address ?? self.ref
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        let client = ClientWorkspace(ref: ref.workspace, env: ScreenEnv(idiom: "phone", width: "compact", input: "touch"), caps: nil, storage: storage, queue: try await Outbox.open(storage), now: now, onEffect: effect)
        let channel = try PageChannel(tree)
        let line = try queueClient("mac", channel)
        // The screen can act online while its offline queue is held for these tests.
        let delivery = try await Outbox.open(storage)
        try await delivery.connect("mac", client: line) { queueTrust() }
        client.connect(line)
        let model = client.open(ref)
        try await until("live") { model.status == .live && model.tree != nil }
        return (client, model, channel)
    }

    /// Connect on the card adds a folder: the workspaces change before the answer comes.
    func testAnswerThatChangesTheWorkspaceIsNotLost() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        var ended: [String] = []
        let (client, page, _) = try await open(#"{"id":"card","type":"button","props":{"label":"Connect"},"on":{"tap":{"do":"event","action":"connectAnswer"}}}"#, in: folder) { _, effect in
            switch effect {
            case .acted: ended.append("acted")
            case .refused(_, let refusal): ended.append("\(refusal)")
            default: break
            }
        }
        page.send(node: "card", action: "tap", value: .null)
        try await until("answered") { !ended.isEmpty }
        XCTAssertEqual(ended, ["acted"])
        XCTAssertThrowsError(try client.line?.admission(for: ref.workspace), "the workspaces are not read again yet")
        client.close(ref)
    }

    /// The page of a new session opens before the core has the session. A stored "gone" must not close it later.
    func testPageThatWasGoneOpensAgain() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let (client, _, channel) = try await open(#"{"id":"chat","type":"text"}"#, in: folder)
        let session = ScreenRef(workspace: ref.workspace, route: "agents.session", params: ["session": "agt_1"])
        await channel.set(gone: true)
        let early = client.open(session)
        try await until("gone") { early.status == .gone }
        await channel.set(gone: false)
        client.retry(session)
        XCTAssertEqual(early.status, .loading)
        try await until("made") { early.status == .live }
        client.close(session)

        try await client.flush()
        client.keep(ScreenCopy.gone, at: Date(), for: session)
        let later = client.open(session)
        var seen: Set<String> = []
        try await until("opened") {
            seen.insert("\(later.status)")
            return later.status == .live
        }
        XCTAssertFalse(seen.contains("gone"))
        XCTAssertNotNil(later.tree)
    }

    func testSlowAddFollowsOnlyTheWaitingForm() async throws {
        let url = try XCTUnwrap(Bundle.module.url(forResource: "backlog.new", withExtension: "json", subdirectory: "Fixtures"))
        let tree = try String(contentsOf: url, encoding: .utf8)
        let task = ScreenRef(workspace: ref.workspace, route: "backlog.new")
        for scenario in ["waiting", "edited", "retyped", "reopened", "left", "replay", "fastReplay"] {
            let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
            defer { try? FileManager.default.removeItem(at: folder) }
            var date = Date()
            var moves: [String] = []
            let (client, model, channel) = try await open(tree, now: { date }, in: folder, at: task) { _, effect in
                switch effect {
                case .replace(let target, _): moves.append(target.params["id"] ?? "?")
                case .push, .pop: moves.append("unexpected")
                default: break
                }
            }
            let queue = try XCTUnwrap(client.queue as? Outbox)
            let line = try XCTUnwrap(client.line)
            model.set("title", .string("First"))
            model.send(node: "new", action: "submit", value: .object(["title": .string("First")]))
            try await until("stored") { client.entries.count == 1 }
            switch scenario {
            case "edited": model.set("title", .string("Second"))
            case "retyped":
                model.set("title", .string("Other"))
                model.set("title", .string("First"))
            case "left": client.close(task)
            case "reopened":
                client.close(task)
                _ = client.open(task)
            case "replay", "fastReplay":
                client.disconnect()
                client.connect(line)
            default: break
            }
            if scenario != "fastReplay" { date.addTimeInterval(4) }
            try await queue.connectAdmitted("mac", .init(channel: channel, local: false))
            try await until("delivered") { client.entries.isEmpty }
            XCTAssertEqual(moves, scenario == "waiting" ? ["155"] : [], scenario)
            if scenario == "retyped" { try await Task.sleep(for: .milliseconds(2100)) }
            if scenario == "retyped" { XCTAssertEqual(model.tree?.node("title")?.string("value"), "First") }
            if scenario == "edited" { XCTAssertEqual(model.tree?.node("title")?.string("value"), "Second") }
            client.close(task)
        }
    }

    func testRepositoryKeysStayOnThisClient() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let url = try XCTUnwrap(Bundle.module.url(forResource: "repos", withExtension: "json", subdirectory: "Fixtures"))
        let page = try String(contentsOf: url, encoding: .utf8)
        let (client, model, channel) = try await open(page, in: folder)
        let card = "agt_example/repos"
        client.disconnect()
        model.send(node: card + "/keys", action: "reposKey", value: .string("down"))
        model.send(node: card + "/keys", action: "reposKey", value: .string("return"))
        XCTAssertEqual(model.tree?.node(card)?.reposRows().last?.open, true)
        model.send(node: card, action: "reposToggle")
        XCTAssertEqual(model.tree?.node(card)?.bool("collapsed"), true)
        try await client.flush()
        let sent = await channel.acts
        XCTAssertTrue(sent.isEmpty)
        let (next, restored, _) = try await open(page, in: folder)
        XCTAssertEqual(restored.tree?.node(card)?.bool("collapsed"), true)
        XCTAssertEqual(restored.tree?.node(card)?.reposRows().last?.cursor, true)
        XCTAssertEqual(restored.tree?.node(card)?.reposRows().last?.open, true)
        next.close(ref)
    }

    func testOfflineChoicesKeepDraftsEditable() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let tree = #"""
        {"id":"ask","type":"form","props":{"action":"elicitation"},"children":[
          {"id":"instant","type":"choice","props":{"action":"elicitationPick"}},
          {"id":"draft","type":"choice"}]}
        """#
        let (client, model, _) = try await open(tree, in: folder)
        let offline = LinkStatus(computer: "Mac")
        let page = ClientRoutes().marked(try XCTUnwrap(model.tree), on: offline).tree
        XCTAssertEqual(page.node("instant")?.bool("disabled"), true)
        XCTAssertNotEqual(page.node("draft")?.bool("disabled"), true)
        XCTAssertTrue(ScreenRefusal.offline(action: "elicitationPick").text(nil, on: offline).contains("send answers"))
        client.close(ref)
    }

    func testInterruptedAnswerBelongsOnlyToItsCancelledRequest() async throws {
        for answer in ["10", "11", "12"] {
            let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
            defer { try? FileManager.default.removeItem(at: folder) }
            let old = "elm/elicitation/elicitation-7"
            let tree = #"{"id":"\#(old)","type":"form","children":[{"id":"\#(old)/f/0","type":"textField"}]}"#
            let (client, page, _) = try await open(tree, in: folder)
            page.set(old + "/f/0", .string(answer))
            client.close(ref)
            try await client.flush()

            let repeated = #"""
            {"id":"chat","type":"stack","children":[
              {"id":"\#(old)/cancelled","type":"text","props":{"text":"Cancelled"}},
              {"id":"fir/elicitation/elicitation-7/cancelled","type":"text","props":{"text":"Cancelled"}},
              {"id":"elm/elicitation/elicitation-8/f/0","type":"textField"}]}
            """#
            let (again, reopened, channel) = try await open(repeated, in: folder)
            XCTAssertEqual(reopened.tree?.children.first?.string("text"), "Cancelled\nDraft on this device\n" + answer)
            XCTAssertEqual(reopened.tree?.children[1].string("text"), "Cancelled")
            XCTAssertNil(reopened.tree?.children.last?.string("value"))
            let actions = await channel.acts
            XCTAssertTrue(actions.isEmpty)
            again.close(ref)
        }
    }

    func testRefusedPickRestoresTheSwitchAndKeepsText() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let page = #"""
        {"id":"settings","type":"stack","children":[{"id":"note","type":"textField","props":{}},
          {"id":"push","type":"toggle","props":{"value":true},"on":{"change":{"do":"event","action":"changePush"}}}]}
        """#
        let (client, model, channel) = try await open(page, in: folder)
        model.set("note", .string("adwx"))
        model.enter(node: "push", action: "change", value: .bool(false))
        try await until("refusal rolls back the pick") { model.tree?.node("push")?.bool("value") == true }
        let actions = await channel.acts
        XCTAssertEqual(actions.map(\.action), ["changePush"])
        XCTAssertEqual(model.tree?.node("note")?.string("value"), "adwx")
        client.close(ref)
    }

    func testOpenFormLosesOnlySecretWhenCoreDisconnects() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let page = #"""
        {"id":"form","type":"form","children":[{"id":"name","type":"textField","props":{}},{"id":"key","type":"textField","props":{"secure":true}}],
          "on":{"submit":{"do":"event","action":"save","secret":true}}}
        """#
        let (client, model, _) = try await open(page, in: folder)
        model.set("name", .string("deploy"))
        model.set("key", .string("temporary"))
        XCTAssertEqual(model.tree?.children.last?.string("value"), "temporary")
        client.disconnect()
        XCTAssertEqual(model.tree?.children.first?.string("value"), "deploy")
        XCTAssertTrue((model.tree?.children.last?.string("value") ?? "").isEmpty)
        try await client.flush()
        let (next, restored, _) = try await open(page, in: folder)
        XCTAssertEqual(restored.tree?.children.first?.string("value"), "deploy")
        XCTAssertTrue((restored.tree?.children.last?.string("value") ?? "").isEmpty)
        next.close(ref)
    }

    func testATypedSecretIsNeverWrittenDown() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let (client, model, channel) = try await open(#"""
        {"id":"form","type":"form","children":[{"id":"name","type":"textField","props":{}},{"id":"key","type":"textField","props":{"secure":true}}],
          "on":{"submit":{"do":"event","action":"save","secret":true}}}
        """#, in: folder)
        let secret = "correct-horse-7319"
        model.set("name", .string("deploy-name"))
        model.set("key", .string(secret))
        try await client.flush()
        model.send(node: "form", action: "save", value: .object(["name": .string("deploy-name"), "key": .string(secret)]))
        for _ in 0..<200 where await channel.acts.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        let sent = await channel.acts.first
        XCTAssertEqual(sent?.value?["key"], .string(secret), "the action itself carries it")
        client.close(ref)
        try await client.flush()

        var stored = Data()
        for file in FileManager.default.enumerator(at: folder, includingPropertiesForKeys: nil)?.allObjects as? [URL] ?? [] { stored.append((try? Data(contentsOf: file)) ?? Data()) }
        let hash = SHA256.hash(data: Data(secret.utf8))
        XCTAssertNotNil(stored.range(of: Data("deploy-name".utf8)), "the other fields stay")
        for trace in [Data(secret.utf8), Data(hash), Data(hash.map { String(format: "%02x", $0) }.joined().utf8)] { XCTAssertNil(stored.range(of: trace)) }
    }

    func testQueuedComposerRestartsAndCancelRestoresText() async throws {
        try await checkComposerAttachment(.object(["ref": .string("blob1"), "id": .string("file1")]))
        try await checkComposerAttachment(.object(["kind": .string("selection"), "path": .string("main.go"),
                                                   "text": .string("work()"), "id": .string("selection1")]))
    }

    private func checkComposerAttachment(_ attachment: JSONValue) async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let root = (0..<6).reduce(URL(fileURLWithPath: #filePath)) { url, _ in url.deletingLastPathComponent() }
        let submit = try String(contentsOf: root.appending(path: "plugins/agents/testdata/chat-submit.json"), encoding: .utf8)
        let page = #"{"tree":{"id":"chat","type":"composer","on":{"submit":\#(submit),"tap":{"do":"event","action":"stop"}}}}"#
        let files = JSONValue.array([attachment])
        let copy = try ScreenCopy(reset: JSONDecoder().decode(JSONValue.self, from: Data(page.utf8)), marks: nil)
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        try await storage.keep(StoredScreen(body: copy.body, epoch: "e", rev: 1, at: Date()), for: ref)
        let queue = try await Outbox.open(storage)
        let client = ClientWorkspace(ref: ref.workspace, env: ScreenEnv(idiom: "desktop", width: "regular", input: "pointer"), caps: nil, storage: storage, queue: queue) { _, _ in }
        let first = client.open(ref)
        try await until("copy") { first.tree != nil }
        first.set("chat", .string("Unsent"))
        first.set(ScreenModel.composerFiles("chat"), files)
        client.close(ref)
        try await client.flush()
        let model = client.open(ref)
        try await until("draft") { model.tree?.string("text") == "Unsent" }
        XCTAssertEqual(model.tree?.props["draftFiles"], files)
        model.send(node: "chat", action: "tap")
        XCTAssertTrue(queue.actions.isEmpty)
        XCTAssertEqual(model.tree?.props["draftFiles"], files)
        model.send(node: "chat", action: "submit", value: .object(["text": .string("Unsent"), "attachments": files]))
        try await until("queued") { queue.actions.count == 1 && model.tree?.string("text") == nil }
        let action = try XCTUnwrap(queue.actions.first)
        XCTAssertEqual(action.text, "Unsent")
        XCTAssertEqual(action.act.action, "send")
        XCTAssertEqual(action.act.value?["attachments"], files)
        XCTAssertNil(model.tree?.props["draftFiles"])
        try await queue.cancel(action.id)
        try await until("cancelled") { model.tree?.string("text") == "Unsent" }
        XCTAssertEqual(model.tree?.props["draftFiles"], files)

        for (index, text) in ["First", "Second"].enumerated() {
            model.set("chat", .string(text))
            var value: [String: JSONValue] = ["text": .string(text)]
            value["attachments"] = model.tree?.props["draftFiles"]
            model.send(node: "chat", action: "submit", value: .object(value))
            try await until("queued message") { queue.actions.count == index + 1 && model.tree?.string("text") == nil }
        }
        let counts = ["First", "Second"].map { text in
            queue.actions.first { $0.text == text }?.act.value?["attachments"]?.arrayValue?.count ?? 0
        }
        XCTAssertEqual(counts, [1, 0])
    }

    func testStopUsesComposerAndKeepsDraft() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let page = #"{"id":"sid/composer","type":"composer","on":{"tap":{"do":"event","action":"stop"}}}"#
        let (client, model, line) = try await open(page, in: folder)
        model.set("sid/composer", .string("next"))
        model.send(node: "sid/composer", action: "tap")
        for _ in 0..<100 {
            if await !line.acts.isEmpty { break }
            try await Task.sleep(for: .milliseconds(10))
        }
        let acts = await line.acts
        XCTAssertEqual(acts.first?.node, "sid/composer")
        XCTAssertEqual(acts.first?.action, "stop")
        XCTAssertEqual(model.tree?.string("text"), "next")
        client.close(ref)
    }

    func testDeepTranscriptRestartsAroundReadingRow() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let rows = (1...740).map { #"{"id":"r\#($0)","type":"message"}"# }.joined(separator: ",")
        let page = #"{"tree":{"type":"transcript","id":"log","children":[\#(rows)]}}"#
        let copy = try ScreenCopy(reset: JSONDecoder().decode(JSONValue.self, from: Data(page.utf8)), marks: nil)
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        try await storage.keep(StoredScreen(body: copy.body, epoch: "e", rev: 1, at: Date()), for: ref)
        for pass in 0...2 {
            let disk = try Storage(folder: folder, fold: ScreenFold.fold)
            let client = ClientWorkspace(ref: ref.workspace, env: ScreenEnv(idiom: "desktop", width: "regular", input: "pointer"), caps: nil, storage: disk, queue: try await Outbox.open(disk)) { _, _ in }
            let model = client.open(ref)
            try await until("rows") { model.tree != nil }
            XCTAssertEqual(model.tree?.children.count, pass == 0 ? 740 : 600)
            XCTAssertTrue(model.tree?.children.contains { $0.id == "r30" } == true)
            if pass > 0 { XCTAssertEqual(model.tree?.bool("hasAfter"), true) }
            model.readingRows["log"] = "r30"
            client.close(ref)
            try await client.flush()
        }
    }

    func testReturnedFileNameRemainsTextOffline() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        let file = folder.appending(path: "local.png")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        try Data([1]).write(to: file)
        let page = #"{"id":"chat","type":"composer","props":{"returned":[{"id":"r","text":"\#(file.path)"}]}}"#
        let (client, model, _) = try await open(page, in: folder)
        try await until("returned") { model.tree?.string("text") == file.path }
        client.disconnect()
        XCTAssertEqual(model.tree?.string("text"), file.path)
        XCTAssertNil(model.tree?.props["draftFiles"])
        client.close(ref)
        try await client.flush()
    }

    func testAReturnedTextGoesUnderTheDraftOnce() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let page = #"""
        {"id":"chat","type":"composer","on":{"took":{"do":"event","action":"took"}},"props":{"returned":[
          {"id":"r1","device":"phone","text":"Rewound","at":"2026-12-26T10:00:00Z"},{"id":"r2","device":"other","text":"Not mine","at":"2026-12-26T10:00:00Z"}]}}
        """#
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        storage.type(ref, .object(["fields": .object(["chat": .string("Typed")])]))
        try await storage.flush()
        for _ in 0..<2 {
            let (client, model, channel) = try await open(page, in: folder)
            try await until("taken") { model.tree?.props["text"] == .string("Typed\nRewound") }
            for _ in 0..<200 where await channel.acts.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
            let acts = await channel.acts
            XCTAssertEqual(acts.map(\.value), [.object(["id": .string("r1")])], "the client says again that it has the text until the server forgets it")
            client.close(ref)
            try await client.flush()
        }
    }
}

// Trees captured from TestNewScreenKeepsOneSession and TestUserActionsRefuseASessionOfThisCore.
private actor OfflineChannel: CoreChannel {
    nonisolated let notifications = AsyncStream<ChannelNotification> { _ in }
    private(set) var opened: [String] = []

    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        func tree(_ route: String) throws -> JSONValue {
            let url = try XCTUnwrap(Bundle.module.url(forResource: route, withExtension: "json", subdirectory: "Fixtures"))
            return try JSONDecoder().decode(JSONValue.self, from: Data(contentsOf: url))
        }
        switch method {
        case "ui.open":
            let route = try XCTUnwrap(params["route"]?.stringValue)
            opened.append(route)
            return .object(["sub": .string(route), "epoch": .string("e"), "rev": .number(1), "reset": .object(["tree": try tree(route)])])
        case "ui.read":
            let screens = try (params["screens"]?.arrayValue ?? []).map { screen -> JSONValue in
                let route = try XCTUnwrap(screen["route"]?.stringValue)
                if route == "backlog.list" { return .object(["rev": .number(1), "gone": .bool(true)]) }
                return .object(["rev": .number(1), "reset": .object(["tree": try tree(route)])])
            }
            return .object(["screens": .array(screens)])
        default: return .object([:])
        }
    }

    func close() async {}
}

extension WorkspaceTests {
    func testBothNewFormsBeforeFirstVisitAndUndo() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        let queue = try await Outbox.open(storage)
        let client = ClientWorkspace(ref: ref.workspace, env: ScreenEnv(idiom: "phone", width: "compact", input: "touch"), caps: nil, storage: storage, queue: queue) { _, _ in }
        let channel = OfflineChannel()
        let signedIn = #"{"computer":{"id":"mac","name":"Mac"},"core":{"version":"1","protocol":1,"minProtocol":1},"subject":{"person":"owner","device":"phone-1","local":false,"kind":"app","rights":[]},"plugins":[],"caps":[]}"#
        client.connect(ClientLine(channel: channel, signedIn: try JSONDecoder().decode(ClientSignedIn.self, from: Data(signedIn.utf8))))
        let prefetch = Prefetch(client, storage: storage)
        prefetch.start(["agents.offline", "backlog.offline"])
        let new = ScreenRef(workspace: ref.workspace, route: "agents.new")
        let task = ScreenRef(workspace: ref.workspace, route: "backlog.new")
        for _ in 0..<200 {
            if await client.stored(new) != nil, await client.stored(task) != nil { break }
            try await Task.sleep(for: .milliseconds(50))
        }
        let visited = await channel.opened
        XCTAssertEqual(Set(visited), ["agents.offline", "backlog.offline"])
        prefetch.stop()
        client.disconnect()
        var start = client.open(new)
        let backlog = client.open(task)
        try await until("both cached forms") { start.tree?.node("start") != nil && backlog.tree?.node("title") != nil }
        let files = JSONValue.array([.object(["ref": .string("blob:photo")])])
        start.set(ScreenModel.composerFiles("start"), files)
        start.send(node: "start", action: "submit", value: .object(["text": .string(""), "attachments": files, "session": .string("agt_0123456789abcdef")]))
        try await until("attachment alone") { queue.actions.count == 1 && start.tree?.node("start")?.props["draftFiles"] == nil }
        try await queue.cancel(try XCTUnwrap(queue.actions.first?.id))
        try await until("photo restored") { start.tree?.node("start")?.props["draftFiles"] == files }
        start.set(ScreenModel.composerFiles("start"), .array([]))
        let options: JSONValue = .object(["root": .string("/checkout"), "agent": .string("claude"), "branch": .string("feature")])
        start.set(ScreenModel.composerStart("start"), options)
        start.set("start", .string("First message"))
        client.close(new)
        try await client.flush()
        start = client.open(new)
        try await until("reopened") { start.tree?.node("start")?.props["draftStart"] == options }
        XCTAssertEqual(start.tree?.node("start")?.string("text"), "First message")
        start.send(node: "start", action: "submit", value: .object(["text": .string("First message"), "session": .string("agt_1234567890abcdef")]))
        try await until("queued") { queue.actions.count == 1 && start.tree?.node("start")?.string("text") != "First message" }
        let entry = try XCTUnwrap(queue.actions.first)
        XCTAssertEqual(entry.text, "First message")
        XCTAssertEqual(entry.act.action, "start")
        XCTAssertNil(start.tree?.node("start")?.props["draftStart"])
        try await queue.cancel(entry.id)
        try await until("undo") { start.tree?.node("start")?.string("text") == "First message" }
        XCTAssertEqual(start.tree?.node("start")?.props["draftStart"], options)
    }
}

extension WorkspaceTests {
    func testInboxReadWaitsOutsideTheVisibleQueue() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        let queue = try await Outbox.open(storage)
        try await queue.goOffline("mac")
        let place = ScreenRef(workspace: WorkspaceRef(computer: "mac", workspace: ""), route: "agents.inbox")
        let fixture = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures/agents.inbox.json")
        let raw = try JSONDecoder().decode(JSONValue.self, from: Data(contentsOf: fixture))
        let copy = try ScreenCopy(reset: .object(["tree": raw]), marks: nil)
        try await storage.keep(StoredScreen(body: copy.body, epoch: "e", rev: 1, at: Date()), for: place)
        let client = ClientWorkspace(ref: place.workspace, env: ScreenEnv(idiom: "pad", width: "regular", input: "touch"), caps: nil, storage: storage, queue: queue) { _, _ in }
        let page = client.open(place)
        try await until("cached inbox") { page.tree != nil }
        page.send(node: "notices", action: "select", value: .object(["ids": .array([.string("ntf_001")])]))
        for _ in 0..<100 where try await storage.queued().isEmpty { try await Task.sleep(for: .milliseconds(10)) }
        page.send(node: "notices", action: "select", value: .object(["ids": .array([.string("ntf_002")])]))
        for _ in 0..<100 where try await storage.queued().count < 2 { try await Task.sleep(for: .milliseconds(10)) }
        let kept = try await storage.queued()
        XCTAssertEqual(kept.map(\.act.action), ["opened", "opened"])
        let restarted = try await Outbox.open(storage)
        let channel = try PageChannel("{}")
        try await restarted.connectAdmitted("mac", .init(channel: channel, local: false))
        for _ in 0..<100 where await channel.acts.count < 2 { try await Task.sleep(for: .milliseconds(10)) }
        let received = await channel.acts.compactMap { $0.value?["ids"]?.arrayValue?.first?.stringValue }
        XCTAssertEqual(received.sorted(), ["ntf_001", "ntf_002"])
        XCTAssertTrue(queue.actions.isEmpty)
    }
}

extension WorkspaceTests {
    func testReportSheetFirstOpensOfflineForItsOwnRun() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let tree = #"{"id":"run","type":"button","on":{"tap":{"do":"present","route":"agents.new","params":{"from":"second"}}}}"#
        let (client, page, channel) = try await open(tree, in: folder)
        let form = try XCTUnwrap(client.presentedSheet(on: page, button: "run"))
        XCTAssertEqual(form, ScreenRef(workspace: ref.workspace, route: "agents.new", params: ["from": "second"]))
        for id in ["first", "second"] {
            let sheet = ScreenRef(workspace: ref.workspace, route: form.route, params: ["from": id])
            try await channel.replaceTree(#"{"id":"start","type":"composer","props":{"from":"\#(id)","root":"/\#(id)","report":"Sunrise 03:00"}}"#)
            try await client.fetch([sheet])
        }
        client.disconnect()
        let saved = client.open(form)
        try await until("offline form") { saved.tree != nil }
        XCTAssertEqual(saved.tree?.string("from"), "second")
        XCTAssertEqual(saved.tree?.string("root"), "/second")
        client.close(form)
        client.close(ref)
    }

    func testExistingContinuationKeepsUnsentDraftAfterReopen() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let tree = #"{"id":"new","type":"form","children":[{"id":"start","type":"composer","props":{"from":"agt_report"},"on":{"submit":{"do":"event","action":"continue","offline":"queue"}}}]}"#
        let report = ScreenRef(workspace: ref.workspace, route: "agents.new", params: ["from": "agt_report"])
        var question: ScreenQuestion?
        var opened: ScreenRef?
        let (client, page, channel) = try await open(tree, in: folder, at: report) { _, effect in
            if case .confirm(let ask) = effect { question = ask }
            if case .replace(let target, _) = effect { opened = target }
        }
        let queue = try XCTUnwrap(client.queue as? Outbox)
        try await queue.connectAdmitted(report.workspace.computer, .init(channel: channel, local: false))
        let files = JSONValue.array([.string("photo")])
        page.set("start", .string("my reply"))
        page.set(ScreenModel.composerFiles("start"), files)
        page.send(node: "start", action: "submit", value: .object(["text": .string("my reply"), "attachments": files]))
        for _ in 0..<100 where await channel.acts.isEmpty { try await Task.sleep(for: .milliseconds(10)) }
        try await until("explanation") { question != nil }
        XCTAssertNil(opened)
        XCTAssertFalse(try XCTUnwrap(question).destructive)
        question?.yes()
        XCTAssertEqual(opened?.params["session"], "agt_other")
        client.close(report)
        try await client.flush()
        let (second, restored, _) = try await open(tree, in: folder, at: report)
        XCTAssertEqual(restored.tree?.node("start")?.string("text"), "my reply")
        XCTAssertEqual(restored.tree?.node("start")?.props["draftFiles"], files)
        let sent = await channel.acts
        XCTAssertEqual(sent.count, 1)
        second.close(report)
    }
}

extension WorkspaceTests {
    // Subtrees captured from agents.session and agents.askdoc, with the session ID shortened.
    private func phone(_ name: String, _ folder: URL) async throws -> (ClientWorkspace, ScreenModel, Outbox) {
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        if !name.isEmpty {
            let url = try XCTUnwrap(Bundle.module.url(forResource: "phone-" + name, withExtension: "json", subdirectory: "Fixtures"))
            let tree = try JSONDecoder().decode(JSONValue.self, from: Data(contentsOf: url))
            let copy = try ScreenCopy(reset: .object(["tree": tree]), marks: nil)
            try await storage.keep(StoredScreen(body: copy.body, epoch: "e", rev: 1, at: Date()), for: ref)
        }
        let queue = try await Outbox.open(storage)
        let client = ClientWorkspace(ref: ref.workspace, env: ScreenEnv(idiom: "phone", width: "compact", input: "touch"), caps: nil, storage: storage, queue: queue) { _, _ in }
        let model = client.open(ref)
        try await until("phone copy") { model.tree != nil }
        return (client, model, queue)
    }

    private func nodes(_ node: SDUINode) -> [SDUINode] { [node] + node.children.flatMap { nodes($0) } }

    func testTouchTaskNoteUndoAfterRestart() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        let url = try XCTUnwrap(Bundle.module.url(forResource: "task-note", withExtension: "json", subdirectory: "Fixtures"))
        let copy = try ScreenCopy(reset: JSONDecoder().decode(JSONValue.self, from: Data(contentsOf: url)), marks: nil)
        try await storage.keep(StoredScreen(body: copy.body, epoch: "e", rev: 1, at: Date()), for: ref)
        let (first, page, queue) = try await phone("", folder)
        page.send(node: "noteOpen", action: "tap")
        XCTAssertTrue(nodes(try XCTUnwrap(page.tree)).contains { $0.id == "note" })
        page.set("note", .string("offline"))
        page.send(node: "noting", action: "note", value: .object(["note": .string("offline")]))
        try await until("queued task note") { queue.actions.count == 1 }
        let entry = try XCTUnwrap(queue.actions.first)
        XCTAssertEqual(entry.text, "offline")
        XCTAssertEqual(entry.act.action, "note")
        first.close(ref)
        try await first.flush()
        let (second, _, pending) = try await phone("", folder)
        XCTAssertEqual(pending.actions.map(\.id), [entry.id])
        try await pending.cancel(entry.id)
        second.close(ref)
        try await second.flush()
        let (_, restored, empty) = try await phone("", folder)
        XCTAssertTrue(empty.actions.isEmpty)
        XCTAssertEqual(nodes(try XCTUnwrap(restored.tree)).first { $0.id == "note" }?.props["value"], .string("offline"))
    }

    func testLocalGateAndDecisionsRestart() async throws {
        for name in ["send-back", "decisions-touch", "decisions-pointer"] {
            let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
            defer { try? FileManager.default.removeItem(at: folder) }
            let storage = try Storage(folder: folder, fold: ScreenFold.fold)
            let data = try Data(contentsOf: XCTUnwrap(Bundle.module.url(forResource: name, withExtension: "json", subdirectory: "Fixtures")))
            let copy = try ScreenCopy(reset: JSONDecoder().decode(JSONValue.self, from: data), marks: nil)
            try await storage.keep(StoredScreen(body: copy.body, epoch: "e", rev: 1, at: Date()), for: ref)
            let (client, page, queue) = try await phone("", folder)
            let tree = try XCTUnwrap(page.tree)
            let field = try XCTUnwrap(tree.firstNode(type: "textField")?.id)
            page.set(field, .string("Please fix caching"))
            if name == "send-back" {
                page.set(try XCTUnwrap(tree.firstNode(type: "choice")?.id), .string("design"))
            } else if name == "decisions-pointer" {
                page.send(node: "keys", action: "key", value: .string("return"))
            } else {
                XCTAssertEqual(nodes(tree).filter { $0.type == "list" }.count, 4)
                page.send(node: "card/decided/more", action: "tap")
                let lists = nodes(try XCTUnwrap(page.tree)).filter { $0.type == "list" }
                XCTAssertEqual(lists.count, 5)
                page.send(node: try XCTUnwrap(lists.last?.id), action: "select", item: "4")
                XCTAssertTrue(nodes(try XCTUnwrap(page.tree)).contains { $0.props["text"] == .string("Reason 4") })
            }
            XCTAssertTrue(queue.actions.isEmpty)
            client.close(ref)
            try await client.flush()
            let (second, restored, _) = try await phone("", folder)
            let form = try XCTUnwrap(restored.tree)
            XCTAssertEqual(form.firstNode(type: "textField")?.props["value"], .string("Please fix caching"))
            if name == "send-back" {
                second.close(ref)
                try await second.flush()
                let reset = try JSONDecoder().decode(JSONValue.self, from: data)
                let json = String(decoding: try JSONEncoder().encode(reset["tree"]), as: UTF8.self)
                var sent = false
                let (online, active, channel) = try await open(json, in: folder) { _, effect in
                    if case .acted = effect { sent = true }
                }
                let view = try XCTUnwrap(active.tree)
                let choice = try XCTUnwrap(view.firstNode(type: "choice"))
                let step = try XCTUnwrap(choice.choiceOptions().first(where: \.on)?.value)
                let text = try XCTUnwrap(view.firstNode(type: "textField")?.props["value"])
                let key = try XCTUnwrap(choice.id)
                let button = try XCTUnwrap(nodes(view).first { $0.string("action") == "flowAnswer" }?.id)
                active.send(node: button, action: "flowAnswer", value: UIForm.collect([key: .string(step), field: text], in: view))
                try await until("sent") { sent }
                let acts = await channel.acts
                XCTAssertEqual(acts.map(\.action), ["flowAnswer"])
                XCTAssertEqual(acts.first?.value?[key], .string("design"))
                XCTAssertEqual(acts.first?.value?[field], .string("Please fix caching"))
                online.close(ref)
            } else if name == "decisions-pointer" {
                XCTAssertTrue(nodes(form).contains { $0.props["text"] == .string("Reason 0") })
            } else {
                XCTAssertTrue(nodes(form).contains { $0.props["text"] == .string("Reason 4") })
            }
        }
    }

    func testDisconnectMarksOpenPopoverAndKeepsItsDraftEditable() throws {
        let send = SDUINode(type: "button", props: ["label": .string("Send back"), "action": .string("sendBack"), "withForm": .bool(true), "offline": .string("refuse")])
        let form = SDUINode(type: "form", props: ["offline": .string("refuse")], children: [SDUINode(type: "textField"), send])
        let opener = SDUINode(type: "button", children: [form])
        let routes = ClientRoutes()
        let marked = routes.marked(opener, on: LinkStatus(computer: "Mac")).tree
        let opened = try XCTUnwrap(marked.children.first)
        XCTAssertEqual(opened.bool("disabled"), true)
        XCTAssertNotEqual(opened.children.first?.bool("disabled"), true)
        let button = try XCTUnwrap(opened.children.last)
        XCTAssertEqual(button.bool("disabled"), true)
        XCTAssertEqual(button.props["menu"]?["detail"]?.stringValue, "Can't send back — Mac is offline")
        XCTAssertEqual(routes.marked(opener, on: LinkStatus(computer: "Mac", state: .online)).tree, opener)
    }

    func testOfflineQuestionBlocksFormSubmitAndSkipButKeepsInput() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let (client, model, _) = try await phone("workers", folder)
        defer { client.close(ref) }
        let tree = try XCTUnwrap(model.tree)
        let routes = ClientRoutes()
        let offline = routes.marked(tree, on: LinkStatus(computer: "Mac"))
        let local = routes.marked(tree, on: LinkStatus(computer: "Mac", local: true))
        XCTAssertEqual(local.tree, offline.tree)
        XCTAssertEqual(local.line, offline.line)
        let controls = nodes(offline.tree)
        let buttons = controls.filter { $0.type == "button" }
        XCTAssertEqual(buttons.compactMap { $0.string("label") }, ["Skip", "Send"])
        XCTAssertTrue(buttons.allSatisfy { $0.bool("disabled") == true })
        XCTAssertEqual(offline.line, "Can't send — Mac is offline")
        let field = try XCTUnwrap(controls.first { $0.type == "textField" })
        XCTAssertNotEqual(field.bool("disabled"), true)
        let online = routes.marked(tree, on: LinkStatus(computer: "Mac", state: .online))
        XCTAssertNil(online.line)
        XCTAssertFalse(nodes(online.tree).contains { $0.bool("disabled") == true })
    }

    func testChoiceDraftAndHeaderActionAfterRestart() async throws {
        for name in ["open", "pending"] {
            let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
            defer { try? FileManager.default.removeItem(at: folder) }
            let (client, model, _) = try await phone(name, folder)
            let id = try XCTUnwrap(model.tree?.children.first?.id)
            let other = id + "/other"
            if name == "open" {
                model.set(id, .string("Yes"))
                model.set(id, .string(""))
                model.set(other, .string("after lunch"))
            } else { model.set(id, .string("Redis")) }
            client.close(ref)
            try await client.flush()
            let (again, restored, _) = try await phone("", folder)
            let form = try XCTUnwrap(restored.tree)
            let choice = try XCTUnwrap(form.children.first)
            if name == "open" {
                XCTAssertEqual(choice.choiceOther()?.value, "after lunch")
                XCTAssertEqual(choice.choiceOther()?.on, true)
                XCTAssertFalse(choice.choiceOptions().contains(where: \.on))
                restored.set(other, .null)
                restored.set(id, .string("No"))
                again.close(ref)
                try await again.flush()
                let (_, last, _) = try await phone("", folder)
                XCTAssertFalse(last.tree?.children.first?.choiceOther()?.on ?? true)
                XCTAssertEqual(last.tree?.children.first?.choiceOptions().first(where: \.on)?.value, "No")
            } else {
                let pick = try XCTUnwrap(choice.choiceOptions().first(where: \.on)?.value)
                let action = try XCTUnwrap(form.props["headerAction"]?["action"]?.stringValue)
                let answers = UIForm.collect([id: .string(pick), "outside": .string("ignored")], in: form)
                let event = UIAction.event(for: form, trigger: .named(action, answers), slot: "agents.main", workspaceID: "ws_1")
                XCTAssertEqual(event.action, "elicitationAskDoc")
                XCTAssertEqual(event.nodeId, form.id)
                XCTAssertEqual(event.value, .object([id: .string("Redis")]))
            }
        }
    }

    // Keyed trees captured from TestAskDocumentAcrossClients, TestAskDocOnTheCardPage
    // and TestCardRoutesLongNoteAndLocalPick. Test paths and the long note are shortened.
    private func documentTree(_ name: String) throws -> String {
        let url = try XCTUnwrap(Bundle.module.url(forResource: "doc-" + name, withExtension: "json", subdirectory: "Fixtures"))
        return try String(contentsOf: url, encoding: .utf8)
    }

    func testDocumentEntryPointsRestoreCommentsAndPopLocally() async throws {
        for (name, route) in [("agents", "agents.askdoc"), ("decision", "agents.decide"), ("factory", "factory.doc")] {
            let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
            defer { try? FileManager.default.removeItem(at: folder) }
            let doc = ScreenRef(workspace: ref.workspace, route: route)
            var popped = false
            let (client, page, channel) = try await open(documentTree(name), in: folder, at: doc) { _, effect in
                if case .pop = effect { popped = true }
            }
            client.disconnect()
            let id = try XCTUnwrap(page.tree?.firstNode(type: "document")?.id)
            let json = #"{"op":"comment","b":"b1","text":"remember","previous":""}"#
            let key = try XCTUnwrap(DocumentEdit(id, json)?.key)
            page.set(key, .string(json))
            page.send(node: id, action: "submit", value: .string(json))
            try await until("queued") { client.entries.count == 1 }
            let first = try XCTUnwrap(client.entries.first)
            XCTAssertEqual(first.act.action, "comment")
            if name != "decision" {
                let back = try XCTUnwrap(page.tree?.firstNode(type: "header")?.headerBack)
                page.enter(node: back.id, action: back.action, value: nil)
                XCTAssertTrue(popped)
            }
            client.close(doc)
            try await client.flush()
            let storage = try Storage(folder: folder, fold: ScreenFold.fold)
            let queue = try await Outbox.open(storage)
            let again = ClientWorkspace(ref: ref.workspace, env: client.env, caps: nil, storage: storage, queue: queue) { _, _ in }
            let reopened = again.open(doc)
            try await until("restored queue") { reopened.tree != nil && again.entries.count == 1 }
            try await queue.cancel(first.id)
            try await until("restored comment") { reopened.tree?.firstNode(type: "document")?.props["draftEdits"]?[key] == .string(json) }
            reopened.send(node: id, action: "submit", value: .string(json))
            try await until("queued again") { queue.actions.count == 1 }
            let repeated = try XCTUnwrap(queue.actions.first)
            let replay = try await Outbox.open(storage)
            try await replay.connectAdmitted("mac", .init(channel: channel, local: false))
            try await until("delivered") { replay.actions.isEmpty }
            let acts = await channel.acts
            XCTAssertEqual(acts, [repeated.act])
            again.close(doc)
        }
    }

    func testHeaderBackSendsItsOwnAction() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let tree = #"{"id":"0","type":"vstack","children":[{"id":"0/0","type":"header","props":{"title":"QA","back":{"id":"team:b/back","label":"Team","action":"teamBack"}}}]}"#
        let (client, page, channel) = try await open(tree, in: folder, at: ScreenRef(workspace: ref.workspace, route: "factory.team"))
        let back = try XCTUnwrap(page.tree?.firstNode(type: "header")?.headerBack)
        page.enter(node: back.id, action: back.action, value: nil)
        try await until("back sent") { page.acting == nil }
        let acts = await channel.acts
        XCTAssertEqual(acts.map(\.action), ["teamBack"])
        client.close(page.ref)
    }

    func testDocumentGateLinksUseTheRenderedDecision() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let doc = ScreenRef(workspace: ref.workspace, route: "factory.gate")
        let (client, page, channel) = try await open(documentTree("gate"), in: folder, at: doc)
        let decision = try XCTUnwrap(page.tree.flatMap(Decision.find))
        for link in [try XCTUnwrap(decision.cancel), try XCTUnwrap(decision.open)] {
            page.enter(node: link.id, action: link.action, value: nil)
            try await until("link sent") { page.acting == nil }
            let acts = await channel.acts
            XCTAssertEqual(acts.last?.action, link.action)
            XCTAssertEqual(acts.last?.node, link.id)
        }
        client.close(doc)
    }

    // Captured from TestAskDocumentAcrossClients with a multi-select Store question.
    func testMultiChoiceAfterOfflineOther() async throws {
        let none = #"{"op":"none","q":"question-0"}"#
        let pick = #"{"op":"pick","q":"question-0","value":"2"}"#
        let other = #"{"op":"other","q":"question-0","text":"SQLite"}"#
        let send = #"{"op":"send"}"#
        let newer = #"{"op":"other","q":"question-0","text":"MariaDB"}"#
        for (choice, replacement) in [(none, nil), (pick, nil), (none, newer)] as [(String, String?)] {
            let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
            defer { try? FileManager.default.removeItem(at: folder) }
            let doc = ScreenRef(workspace: ref.workspace, route: "agents.askdoc", params: ["session": "s", "doc": "ask-1"])
            var accepted: [String] = []
            let (client, page, channel) = try await open(documentTree("multi-before"), in: folder, at: doc) { _, effect in
                if case .acted(let press, _) = effect, let json = press.value?.stringValue { accepted.append(json) }
            }
            let line = try XCTUnwrap(client.line)
            let id = try XCTUnwrap(page.tree?.id)
            let key = try XCTUnwrap(DocumentEdit(id, other)?.key)
            client.disconnect()
            page.set(key, .string(other))
            client.connect(line)
            try await until("reconnected") { page.status == .live }
            page.send(node: id, action: "change", value: .string(choice))
            if let replacement { page.set(key, .string(replacement)) }
            try await until("choice accepted") { accepted == [choice] }
            if choice == none {
                try await channel.replaceTree(documentTree("multi-none"))
                client.latest(doc)
                try await until("confirmed None") { page.tree?.string("ask")?.contains(#""none":{"picked":true}"#) == true && page.status == .live }
                XCTAssertEqual(page.tree?.props["draftEdits"]?[key], replacement.map(JSONValue.string))
            } else {
                XCTAssertEqual(page.tree?.props["draftEdits"]?[key], .string(other))
            }
            page.send(node: id, action: "change", value: .string(send))
            try await until("answers sent") { accepted.last == send }
            let calls = await channel.acts.compactMap { $0.value?.stringValue }
            let pending = choice == none ? replacement : other
            XCTAssertEqual(calls, [choice, pending, send].compactMap { $0 })
            client.close(doc)
        }
    }

    func testDocumentSendAfterReconnectWaitsForTheEditedAnswer() async throws {
        let url = try XCTUnwrap(Bundle.module.url(forResource: "phone-doc", withExtension: "json", subdirectory: "Fixtures"))
        for text in ["SQLite", "refused", "replaced", "frozen"] {
            let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
            defer { try? FileManager.default.removeItem(at: folder) }
            let doc = ScreenRef(workspace: ref.workspace, route: "agents.askdoc", params: ["session": "s", "doc": "ask-1"])
            var done = false
            let (client, page, channel) = try await open(String(contentsOf: url, encoding: .utf8), in: folder, at: doc) { _, effect in
                switch effect {
                case .refused: done = true
                case .acted(let press, _) where press.value == .string(#"{"op":"send"}"#): done = true
                default: break
                }
            }
            let line = try XCTUnwrap(client.line)
            let id = try XCTUnwrap(page.tree?.id)
            let answer = #"{"op":"other","q":"question-0","text":"\#(text)"}"#
            let key = try XCTUnwrap(DocumentEdit(id, answer)?.key)
            client.disconnect()
            page.set(key, .string(answer))
            client.connect(line)
            try await until("reconnected") { page.status == .live }
            let send = #"{"op":"send"}"#
            let pick = #"{"op":"pick","q":"question-0","value":"2"}"#
            if text == "frozen" { line.invalidateAdmission() }
            if text == "replaced" { page.send(node: id, action: "change", value: .string(pick)) }
            page.send(node: id, action: "change", value: .string(send))
            try await until("explicit send") { done }
            let acts = await channel.acts
            if text == "frozen" {
                XCTAssertTrue(acts.isEmpty)
                XCTAssertEqual(page.tree?.props["draftEdits"]?[key], .string(answer))
                client.close(doc)
                continue
            }
            XCTAssertEqual(acts.compactMap { $0.value?.stringValue }, text == "refused" ? [answer] : [text == "replaced" ? pick : answer, send])
            XCTAssertEqual(page.tree?.props["draftEdits"]?[key], text == "refused" ? .string(answer) : nil)
            client.close(doc)
        }
    }

    func testOfflineDocumentUndoAfterRestartPreservesOtherBlocks() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let (client, model, queue) = try await phone("doc", folder)
        let id = try XCTUnwrap(model.tree?.id)
        let answer = #"{"op":"other","q":"question-0","text":"SQLite"}"#
        let comment = #"{"op":"comment","b":"b2","text":"check this","previous":""}"#
        let later = #"{"op":"text","q":"other","text":"another answer"}"#
        func key(_ event: String) throws -> String { try XCTUnwrap(DocumentEdit(id, event)?.key) }
        let block = try key(comment)
        model.set(try key(answer), .string(answer))
        model.set(block, .string(comment))
        model.enter(node: id, action: "submit", value: .string(comment))
        try await until("comment left") { queue.actions.count == 1 && model.tree?.props["draftEdits"]?[block] == nil }
        XCTAssertEqual(queue.actions.first?.text, "check this")
        model.set(try key(later), .string(later))
        client.close(ref)
        try await client.flush()
        let (again, page, waiting) = try await phone("", folder)
        XCTAssertEqual(waiting.actions.count, 1)
        XCTAssertEqual(page.tree?.props["draftEdits"]?[try key(answer)], .string(answer))
        try await waiting.cancel(XCTUnwrap(waiting.actions.first?.id))
        try await until("restored comment") { page.tree?.props["draftEdits"]?[block] == .string(comment) }
        again.close(ref)
        try await again.flush()
        let (_, reopened, empty) = try await phone("", folder)
        XCTAssertTrue(empty.actions.isEmpty)
        for event in [comment, answer, later] {
            XCTAssertEqual(reopened.tree?.props["draftEdits"]?[try key(event)], .string(event))
        }
    }
}

extension WorkspaceTests {
    func testDocumentNotesHaveIndependentUndoAndAnswersStayLocal() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let (client, page, queue) = try await phone("doc", folder)
        defer { client.close(ref) }
        let id = try XCTUnwrap(page.tree?.id)
        for json in [#"{"op":"note","q":"question-0","text":"first"}"#, #"{"op":"docNote","text":"second"}"#] {
            let edit = try XCTUnwrap(DocumentEdit(id, json))
            page.set(edit.key, .string(json))
            page.send(node: id, action: "tap", value: .string(json))
            try await until("queued note") { queue.actions.count == 1 && page.tree?.props["draftEdits"]?[edit.key] == nil }
            let entry = try XCTUnwrap(queue.actions.first)
            XCTAssertEqual(entry.act.action, "note")
            XCTAssertEqual(entry.text, edit.text)
            try await queue.cancel(entry.id)
            try await until("restored note") { page.tree?.props["draftEdits"]?[edit.key] == .string(json) }
        }
        let answer = #"{"op":"text","q":"question-0","text":"draft"}"#
        let key = try XCTUnwrap(DocumentEdit(id, answer)?.key)
        page.set(key, .string(answer))
        page.send(node: id, action: "change", value: .string(answer))
        try await client.flush()
        XCTAssertTrue(queue.actions.isEmpty)
        XCTAssertEqual(page.tree?.props["draftEdits"]?.objectValue?.count, 3)
    }
}

extension WorkspaceTests {
    func testTypingInAFormOpenedRightAfterASend() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let tree = #"{"id":"new","type":"form","children":[{"id":"start","type":"composer","on":{"submit":{"do":"event","action":"note","offline":"queue"}}}]}"#
        let form = ScreenRef(workspace: ref.workspace, route: "agents.new")
        let (client, page, channel) = try await open(tree, in: folder, at: form)
        let queue = try XCTUnwrap(client.queue as? Outbox)
        try await queue.connectAdmitted(form.workspace.computer, .init(channel: channel, local: false))
        page.set("start", .string("first"))
        page.send(node: "start", action: "submit", value: .object(["text": .string("first"), "session": .string("agt_1234567890abcdef")]))
        for _ in 0..<100 where await channel.acts.isEmpty { try await Task.sleep(for: .milliseconds(10)) }
        try await until("delivered") { queue.actions.isEmpty && page.tree?.node("start")?.string("text") != "first" }
        client.close(form)
        let next = client.open(form)
        try await until("the next form") { next.tree != nil }
        next.set("start", .string("second"))
        // The closed form drops its answered action after two seconds.
        try await Task.sleep(for: .seconds(2.2))
        let kept = try await client.storage.draft(form)
        XCTAssertEqual(kept?["fields"]?["start"], .string("second"))
        next.set("start", .string("second task"))
        XCTAssertEqual(next.tree?.node("start")?.string("text"), "second task")
        client.close(form)
    }
}
