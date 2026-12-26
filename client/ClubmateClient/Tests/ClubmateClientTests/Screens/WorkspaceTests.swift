import Foundation
import XCTest

import ClubmateProtocol
@testable import ClubmateClient

@MainActor
final class WorkspaceTests: XCTestCase {
    private let ref = ScreenRef(workspace: WorkspaceRef(computer: "mac", workspace: "ws_1"), route: "demo.list")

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
        XCTAssertEqual(sent.changes, [ActionChange(field: "title", label: "Title", base: .string("Bread"), mine: .string("Milk"))])

        try await queue.cancel(sent.id)
        try await until("undone") { model.tree?.children.first?.props["value"] == .string("Milk") }
    }

    func testAFormThatSendsAllItsFieldsChangesOnlyTheEditedOne() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        let queue = try await Outbox.open(storage)
        let screen = #"""
        {"tree":{"id":"edit","type":"form","props":{"autosave":true},"children":[{"id":"title","type":"textField","props":{"value":"Bread"}},{"id":"note","type":"textField","props":{"value":""}}],
          "on":{"submit":{"do":"event","action":"save","offline":"queue","value":{"seen":"s1"}}}}}
        """#
        let copy = try ScreenCopy(reset: JSONDecoder().decode(JSONValue.self, from: Data(screen.utf8)), marks: nil)
        try await storage.keep(StoredScreen(body: copy.body, epoch: "e", rev: 1, at: Date()), for: ref)
        let client = ClientWorkspace(ref: ref.workspace, env: ScreenEnv(idiom: "phone", width: "compact", input: "touch"), caps: nil, storage: storage, queue: queue) { _, _ in }
        let model = client.open(ref)
        try await until("copy") { model.tree != nil }
        func save(_ title: String, _ note: String) async throws -> QueuedAction {
            let count = queue.actions.count + 1
            model.send(node: "edit", action: "save", value: .object(["title": .string(title), "note": .string(note)]))
            try await until("queued") { queue.actions.count == count }
            return try XCTUnwrap(queue.actions.last)
        }
        let first = try await save("Milk", ""), second = try await save("Milk", "mine"), back = try await save("Bread", "mine")
        XCTAssertEqual([first, second, back].map { $0.changes.map(\.field) }, [["title"], ["note"], ["title"]], "the old title put back is a change too")
        XCTAssertEqual(model.tree?.children.map { $0.props["value"] }, [.string("Bread"), .string("mine")])
        XCTAssertEqual(second.act.value, .object(["title": .string("Bread"), "note": .string("mine"), "seen": .string("s1")]), "Undo of the title sends no Milk with the note")

        let again = OutboxRules.again(first, id: "r2", current: ["title": .string("Butter"), "note": .string("theirs")], seen: "s2", now: .now)
        XCTAssertEqual(again.act.value, .object(["title": .string("Milk"), "note": .string("theirs"), "seen": .string("s1")]))
        let followers = OutboxRules.followers(of: first, answer: ScreenActed(ok: true, current: .object(["seen": .string("s2")])), in: [second, back])
        XCTAssertEqual(followers.map { $0.act.value?["title"] }, [.string("Milk"), .string("Bread")])
    }
}
