import Foundation
import XCTest

import ClubmateProtocol
@testable import ClubmateClient

@MainActor
final class WaitingEditsTests: XCTestCase {
    private let place = WorkspaceRef(computer: "mac", workspace: "ws_1")

    private func until(_ what: String, _ met: @escaping @MainActor () -> Bool) async throws {
        for _ in 0..<800 where !met() { try await Task.sleep(for: .milliseconds(5)) }
        guard met() else { XCTFail("not in time: \(what)"); throw CancellationError() }
    }

    private func stored(_ tree: String) throws -> StoredScreen {
        let copy = try ScreenCopy(reset: JSONDecoder().decode(JSONValue.self, from: Data(#"{"tree":\#(tree)}"#.utf8)), marks: nil)
        return StoredScreen(body: copy.body, epoch: "e", rev: 1, at: Date())
    }

    func testAPickFromAMenuShowsAtOnceInTheListAndOnThePageAndNamesBothValues() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        let queue = try await Outbox.open(storage)
        let picks = ["high": "High", "normal": "Normal", "low": "Low"].sorted { $0.key < $1.key }.map { value, label in
            #"{"action":"priority.\#(value)","label":"\#(label)","offline":"queue","change":{"field":"priority","value":"\#(value)","label":"Priority","names":{"high":"High","normal":"Normal","low":"Low"}}}"#
        }.joined(separator: ",")
        let menu = #"[{"action":"priority","label":"Priority","children":[\#(picks)]}]"#
        let list = ScreenRef(workspace: place, route: "demo.list"), page = ScreenRef(workspace: place, route: "demo.page", params: ["id": "2"])
        try await storage.keep(try stored(#"""
        {"id":"tasks","type":"tree","props":{"labelField":"title","rowMenu":\#(menu),
          "looks":{"priority":{"high":{"word":"High","touch":"!!"},"low":{"word":"Low","touch":"↓"},"normal":{}}},
          "items":[{"id":"g","label":"Todo","hasChildren":true,"expanded":true,"children":[
            {"id":"2","label":"Bread","detail":"#2 · shop","touchDetail":"card · #2 · note","activity":"task/2","seen":"row","menuOff":["priority.normal"],"fields":{"priority":"normal"}}]}]},
          "on":{"menu":{"do":"event","action":"status","title":{"$x":["+",["lit","Edit #"],["item","id"]]}}}}
        """#), for: list)
        try await storage.keep(try stored(#"""
        {"id":"edit","type":"form","on":{"submit":{"do":"event","action":"save","offline":"queue","target":"task/2","value":{"seen":"page"}}},"children":[
          {"id":"heading","type":"header","props":{"title":"Bread","number":"#2","field":"title","fields":{"priority":"normal"},"menu":\#(menu),"state":{"place":"Todo","text":"saved","idle":true,"field":"status"}},
            "on":{"menu":{"do":"event","action":"status","title":"Edit #2","target":"task/2","value":{"seen":"page"}}}},
          {"id":"low","type":"text","props":{"text":"Low"},"showIf":["==",["field","priority"],["lit","low"]]}]}
        """#), for: page)
        let client = ClientWorkspace(ref: place, env: ScreenEnv(idiom: "phone", width: "compact", input: "touch"), caps: nil, storage: storage, queue: queue) { _, _ in }
        let rows = client.open(list), task = client.open(page)
        try await until("copies") { rows.tree != nil && task.tree != nil }
        func row() -> JSONValue? { rows.tree?.props["items"]?.arrayValue?.first?["children"]?.arrayValue?.first }
        func header() -> SDUINode? { task.tree?.children.first }

        rows.send(node: "tasks", action: "priority.high", value: .string("2"))
        XCTAssertEqual(row()?["detail"], .string("#2 · High · shop"), "the press itself shows it")
        try await until("on the page") { header()?.props["fields"]?["priority"] == .string("high") }
        try await until("marked") { header()?.props["state"]?["text"] == .string("queued") }
        XCTAssertEqual(row()?["detail"], .string("Queued · #2 · High · shop"))
        XCTAssertEqual(row()?["touchDetail"], .string("Queued · card · !! · #2 · note"))
        XCTAssertEqual(row()?["menuOff"], .array([.string("priority.high")]))

        task.send(node: "heading", action: "priority.low")
        try await until("the second on the first") { row()?["detail"] == .string("Queued · #2 · Low · shop") }
        XCTAssertEqual(task.tree?.children.last?.id, "low", "a word beside the header follows it")
        XCTAssertEqual(queue.actions.map(\.title), ["Edit #2", "Edit #2"])
        XCTAssertEqual(queue.actions.map(\.changes), [
            [ActionChange(field: "priority", label: "Priority", base: .string("normal"), mine: .string("high"), names: ["high": "High", "normal": "Normal", "low": "Low"])],
            [ActionChange(field: "priority", label: "Priority", base: .string("high"), mine: .string("low"), names: ["high": "High", "normal": "Normal", "low": "Low"])],
        ])

        var first = queue.actions[0]
        (first.state, first.answer) = (.changed, ScreenActed(ok: false, code: "stale", current: .object(["priority": .string("low"), "seen": .string("new")])))
        first.learn(first.answer?.current ?? .null)
        XCTAssertEqual(OutboxWords.question(first)?.title, "Change priority from Low to High?")
        XCTAssertEqual(OutboxRules.behind(first, in: queue.actions).map(\.state), [.changed], "the pick over the first one asks too")
        let next = OutboxRules.followers(of: queue.actions[0], answer: ScreenActed(ok: true, current: .object(["seen": .string("new")])), in: [queue.actions[1]])
        XCTAssertEqual(next.map(\.act.seen), ["new"], "it was made on another screen, over the first one")
        var (pick, form) = (queue.actions[0], queue.actions[1])
        (pick.act.seen, form.act.seen) = ("f1:status=s1;priority=p1", "f1:title=t1;status=s0;priority=p1")
        let saved = OutboxRules.followers(of: pick, answer: ScreenActed(ok: true, current: .object(["seen": .string("f1:status=s1;priority=p2")])), in: [form])
        XCTAssertEqual(saved.map(\.act.seen), ["f1:title=t1;status=s0;priority=p2"], "a form has marks that a row does not, and keeps them")

        try await queue.cancel(queue.actions[1].id)
        try await until("undone") { row()?["detail"] == .string("Queued · #2 · High · shop") && header()?.props["fields"]?["priority"] == .string("high") }
        try await queue.cancel(queue.actions[0].id)
        try await until("as before") { row()?["detail"] == .string("#2 · shop") && header()?.props["state"]?["text"] == .string("saved") }
    }
}
