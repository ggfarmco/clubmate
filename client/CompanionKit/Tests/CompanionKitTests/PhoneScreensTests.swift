import Foundation
import XCTest
import ClubmateProtocol
@testable import CompanionKit

final class PhoneScreensTests: XCTestCase {
    func testDockAnswerAfterInlineError() {
        var answers = DockAnswers()
        for id in ["a/elicitation/1", "b/elicitation/1"] {
            answers.submitted(id)
            XCTAssertFalse(answers.refused(id))
            XCTAssertTrue(answers.removed(id))

            answers.submitted(id)
            XCTAssertFalse(answers.removed(id))
            XCTAssertTrue(answers.refused(id))

            answers.submitted(id)
            XCTAssertFalse(answers.refused(id))
            answers.submitted(id)
            answers.accepted(id)
            XCTAssertFalse(answers.removed(id))

            answers.submitted(id)
            XCTAssertFalse(answers.removed(id))
            answers.accepted(id)
            XCTAssertTrue(answers.removed(id + "-next"))
        }
    }

    // Captured from TestListScreensAndInbox with a fake agent.
    private func tree(_ route: String) throws -> SDUINode {
        let url = try XCTUnwrap(Bundle.module.url(forResource: route, withExtension: "json", subdirectory: "Fixtures"))
        let raw = try JSONDecoder().decode(JSONValue.self, from: Data(contentsOf: url))
        return try XCTUnwrap(SDUINode(raw))
    }

    func testListAndHistoryShareRows() throws {
        let root = try tree("agents.list")
        let data = PhoneSessions(try XCTUnwrap(root.node("sessions")))
        XCTAssertEqual(data.groups.map(\.key), ["mine", "closed"])
        XCTAssertEqual(data.groups.map { data.roots($0).count }, [2, 1])
        let closed = try XCTUnwrap(data.groups.last.flatMap { data.roots($0).first })
        XCTAssertTrue(data.menus[closed.id]?.contains { $0.action == "delete" } == true)
        XCTAssertEqual(data.dock.map(\.id), ["gates", "graphs", "times"])
        XCTAssertEqual(PhoneSessions.destination("run:abc"), .run("abc"))
    }

    func testOpenItemsPrecedePersonalSessions() throws {
        var node = try XCTUnwrap(tree("agents.list").node("sessions"))
        let empty = PhoneSessions(node)
        XCTAssertEqual(empty.sections.map(\.id), ["mine", "closed"])
        // The open link from the live agents.list tree with one pending decision.
        let link = Data(#"{"id":"open","label":"Open items","icon":"tray","detail":"1","phoneDetail":"1"}"#.utf8)
        let entry = try JSONDecoder().decode(JSONValue.self, from: link)
        node.props["phoneDock"] = .array([entry] + (node.props["phoneDock"]?.arrayValue ?? []))
        let list = PhoneSessions(node)
        XCTAssertEqual(list.sections.map(\.id), ["open", "mine", "closed"])
        XCTAssertEqual(list.dock, empty.dock)
        guard case .openItems(let open) = list.sections.first else { return XCTFail("Missing queue") }
        XCTAssertEqual(open.phoneDetail, "1")
        XCTAssertEqual(PhoneSessions.destination(open.id), .section(id: AgentsPluginInfo.openQueue, item: nil))
        var groups = try XCTUnwrap(node.props["phoneGroups"]?.arrayValue)
        let index = try XCTUnwrap(groups.firstIndex { $0["key"]?.stringValue == "needsYou" })
        var needs = try XCTUnwrap(groups[index].objectValue)
        let row = try XCTUnwrap(empty.groups.first?.rows?.first)
        XCTAssertTrue(empty.waiting.isEmpty)
        needs["rows"] = .array([.string(row)])
        needs["count"] = .number(1)
        groups[index] = .object(needs)
        node.props["phoneGroups"] = .array(groups)
        XCTAssertEqual(PhoneSessions(node).waiting, [row])
        XCTAssertEqual(PhoneSessions(node).sections.map(\.id), ["needsYou", "open", "mine", "closed"])
    }

    func testInboxSameNoticeOnDifferentComputers() throws {
        let rows = try XCTUnwrap(tree("agents.inbox").props["notices"]?.arrayValue)
        var inbox = Inbox()
        for computer in ["a", "b", "a"] { inbox.replaceNotices(rows, computer: computer) }
        XCTAssertEqual(inbox.unread, ["a|ntf_001", "b|ntf_001"])
        var fields = try XCTUnwrap(rows.first?.objectValue)
        fields["read"] = .bool(true)
        inbox.replaceNotices([.object(fields)], computer: "b")
        XCTAssertEqual(inbox.unread, ["a|ntf_001"])
        inbox.replaceNotices(rows, computer: "b")
        XCTAssertEqual(inbox.unread, ["a|ntf_001"], "a cached snapshot must not undo the local mark")
        inbox.replaceNotices([], computer: "a")
        XCTAssertEqual(inbox.items.map(\.computerID), ["b"])
    }
}

extension PhoneScreensTests {
    func testFactoryMirrorAndClearedNotices() throws {
        let card = "fc_0123456789abcdef"
        XCTAssertEqual(PhoneSessions.destination("card:" + card), Destination.of(entry: card))
        XCTAssertNil(PhoneSessions.destination("card:"))
        let rows = try XCTUnwrap(tree("agents.inbox").props["notices"]?.arrayValue)
        var inbox = Inbox()
        inbox.replaceNotices(rows, computer: "a")
        let suite = UUID().uuidString
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        inbox.clear(in: defaults)
        inbox = Inbox()
        inbox.replaceNotices(rows, computer: "a", defaults: defaults)
        inbox.replaceNotices(rows, computer: "b")
        XCTAssertEqual(inbox.items.map(\.id), ["b|ntf_001"])
        inbox.replaceNotices(rows, computer: "a")
        XCTAssertEqual(inbox.items.map(\.id), ["b|ntf_001"])
        inbox.remove(computer: "a", defaults: defaults)
        inbox.replaceNotices(rows, computer: "a", defaults: defaults)
        XCTAssertEqual(inbox.items.count, 2)
    }
}

extension PhoneScreensTests {
    func testChoiceUsesSelectedAgentAndSendsRestoredFields() throws {
        let agents: [JSONValue] = [.object(["agent": .string("codex"), "blocked": .string("Use Claude")]), .object(["agent": .string("claude")])]
        let raw: JSONValue = .object(["type": .string("composer"), "id": .string("start"), "props": .object(["agent": .string("codex")])])
        var choice = SessionStartChoice(try XCTUnwrap(SDUINode(raw)))
        XCTAssertEqual(choice.restriction(in: agents), "Use Claude")
        choice["root"] = "/checkout"
        choice["agent"] = "claude"
        XCTAssertNil(choice.restriction(in: agents))
        choice["branch"] = " feature "
        choice["model"] = "custom"
        choice["effort"] = "high"
        choice["mode"] = "plan"
        var next = try XCTUnwrap(raw.objectValue)
        next["props"] = .object(["draftStart": choice.draft])
        var restored = SessionStartChoice(try XCTUnwrap(SDUINode(.object(next))))
        XCTAssertEqual(restored, choice)
        let outgoing = restored.submit(session: "agt_1", text: "dictated", attachments: [])
        for (key, value) in ["root": "/checkout", "agent": "claude", "branch": "feature", "model": "custom", "effort": "high", "mode": "plan", "text": "dictated"] {
            XCTAssertEqual(outgoing[key]?.stringValue, value)
        }
        restored["agent"] = "codex"
        XCTAssertEqual(restored.restriction(in: agents), "Use Claude")
        XCTAssertEqual(restored["model"], "")
    }
}

extension PhoneScreensTests {
    @MainActor
    func testInboxConfirmationAfterRemovalIsForOneRequest() throws {
        let mac = Computer(id: "mac", name: "Studio", hosts: [], port: 47621)
        let connection = ComputerConnection(computer: mac, token: "sample", transport: FakeTransport())
        let workspace = Workspace(id: "one", name: "First")
        let row = try JSONDecoder().decode(WaitingRow.self, from: Data(#"{"id":"paper","needsKey":"paper/q2"}"#.utf8))
        let items = NeedsYouItem.collect([.init(computer: mac.id, mac: nil, workspace: workspace, rows: [row])])
        var trail = WaitingTrail<NeedsYouItem>()
        connection.acceptedAnswer("paper/elicitation/q1", workspace: workspace.id)
        connection.acceptedAnswer("paper/elicitation/q2", workspace: "two")
        func word(_ item: NeedsYouItem) -> String {
            connection.word(for: item.row!, workspace: item.workspace.id)
        }
        trail.update(items, listed: { _ in true }, word: word)
        trail.update([], listed: { _ in true }, word: word)
        XCTAssertEqual(trail.last, WaitingAnswer.elsewhere)
        connection.acceptedAnswer("paper/elicitation/q2", workspace: workspace.id)
        XCTAssertEqual(trail.resolving(word).last, WaitingAnswer.here)
        trail.update(items, listed: { _ in true }, word: word)
        trail.update([], listed: { _ in true }, word: word)
        XCTAssertEqual(trail.last, WaitingAnswer.here)
    }
}
