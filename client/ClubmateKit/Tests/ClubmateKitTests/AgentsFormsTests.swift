import XCTest
import ClubmateProtocol
@testable import ClubmateKit

final class AgentsFormsTests: XCTestCase {
    func testBatchAndKeysKeepSessionAndItemTogether() throws {
        func choice(_ id: String, _ option: String, _ style: String = "radio") -> SDUINode {
            SDUINode(type: "choice", id: id, props: ["style": .string(style), "options": .array([
                .object(["on": .bool(true), "value": .string(option)])])])
        }
        let answers = OpenAnswers(SDUINode(type: "keys", children: [
            choice("b/open/oi-1", "Global"), choice("a/open/oi-1", "Slow", "check"),
            choice("a/open/next", "oi-2", "check"), SDUINode(type: "choice", id: "c/open/oi-1")
        ]))
        let sessions = try XCTUnwrap(answers.batch["sessions"]?.arrayValue)
        XCTAssertEqual(sessions.count, 2)
        XCTAssertEqual(sessions.first?["session"], .string("a"))
        XCTAssertEqual(sessions.first?["offers"], .array([.string("oi-2")]))
        XCTAssertEqual(sessions.first?["answers"]?.arrayValue?.first?["options"], .array([.string("Slow")]))
        XCTAssertEqual(sessions.last?["answers"]?.arrayValue?.first?["option"], .string("Global"))
        let row = try XCTUnwrap(answers.rows.first)
        XCTAssertEqual(answers.target(row, key: "delete"), .object([
            "session": .string("b"), "items": .array([.string("oi-1")]), "key": .string("delete")]))
    }

    func testOnlyGroupedOffersUseTheOptionIndexAsAnItemIndex() throws {
        let options: JSONValue = .array(["oi-2", "oi-3"].map { .object(["value": .string($0)]) })
        let answers = OpenAnswers(SDUINode(type: "keys", children: [
            SDUINode(type: "choice", id: "s/open/oi-1"),
            SDUINode(type: "choice", id: "s/open/next", props: ["options": options])
        ]))
        let decision = try XCTUnwrap(answers.rows.first), offers = try XCTUnwrap(answers.rows.last)
        for key in ["delete", "2", "o"] {
            XCTAssertEqual(answers.target(decision, key: key, option: 1)["items"], .array([.string("oi-1")]))
            XCTAssertEqual(answers.target(offers, key: key, option: 1)["items"], .array([.string("oi-3")]))
        }
        XCTAssertEqual(answers.target(offers, key: "shift+delete", option: 1)["items"],
                       .array([.string("oi-1"), .string("oi-2"), .string("oi-3")]))
    }

    func testImpactUsesVisibleChoicesAndRejectsChangedSnapshot() throws {
        let tick = SDUINode(type: "toggle", id: "archiveSheet/tick//one", props: ["action": .string("archiveTick")])
        let folder = SDUINode(type: "toggle", id: "archiveSheet/folder//two", props: ["action": .string("archiveFolder")])
        let page = SDUINode(type: "vstack", props: ["seen": .string("v1")], children: [tick, folder])
        var tree = SDUINode(type: "vstack", children: [page])
        var selection = try XCTUnwrap(ImpactSelection(tree))
        selection.change(tick, to: .bool(true), in: tree)
        selection.change(folder, to: .bool(true), in: tree)
        XCTAssertEqual(selection.submission(tree, closeOnly: false)?["paths"], .array([.string("/one")]))
        XCTAssertEqual(selection.submission(tree, closeOnly: false)?["folders"], .array([.string("/two")]))
        XCTAssertEqual(selection.submission(tree, closeOnly: true)?["paths"], .array([]))
        tree.children[0].props["seen"] = .string("v2")
        XCTAssertNil(selection.submission(tree, closeOnly: false))
    }

    func testHistoryMenuUsesDisplayedIDAndSearchEmpties() throws {
        let tree = SDUINode(type: "tree", props: [
            "historyMenus": .array([.object(["items": .array([.string("mirror")]), "menu": .array([
                .object(["action": .string("reopen"), "label": .string("Reopen"), "key": .string("r")])])])]),
            "items": .array([.object(["id": .string("mirror"), "mirrorOf": .string("a"), "label": .string("Closed")])])
        ])
        XCTAssertEqual(tree.rowMenu(try XCTUnwrap(tree.treeItems().first)).first?.key, "r")
        var search = AgentSearch()
        XCTAssertNil(search.resultsTree())
        search.results = []
        XCTAssertEqual(search.resultsTree()?.type, "text")
        search.results = [.object(["session": .string("a"), "title": .string("A")])]
        XCTAssertEqual(search.resultsTree()?.treeItems().first?.id, "a")
    }
}
