import Foundation
import XCTest

import ClubmateKit

final class TreeKeysTests: XCTestCase {
    func testTreeCursorMoves() throws {
        let tree = SDUINode(type: "tree", props: ["items": .array([
            item("a", expanded: true, children: [item("a1", children: [item("a1x")])]),
            item("b"),
        ])])

        let rows = TreeCursor.rows(tree.treeItems())

        XCTAssertEqual(rows, [
            TreeRow(id: "a", depth: 0, parent: nil, hasChildren: true, expanded: true),
            TreeRow(id: "a1", depth: 1, parent: "a", hasChildren: true, expanded: false),
            TreeRow(id: "b", depth: 0, parent: nil, hasChildren: false, expanded: false),
        ])
        XCTAssertEqual(tree.treeItems().flatMap(\.visibleItems).map(\.id), rows.map(\.id))
        XCTAssertEqual(TreeCursor.move("a1", by: 1, in: rows), "b")
        XCTAssertEqual(TreeCursor.move("b", by: 1, in: rows), "b")
        XCTAssertEqual(TreeCursor.move(nil, by: 1, in: rows), "a")
    }

    func testJKSkipSectionLabels() throws {
        let tree = try JSONDecoder().decode(SDUINode.self, from: Data("""
        {"type": "tree", "props": {"items": [
          {"id": "a", "label": "A"},
          {"id": "sec", "label": "guides", "action": true, "hasChildren": true, "expanded": true, "children": [
            {"id": "sub", "label": "plain", "action": true, "hasChildren": true, "expanded": true, "children": [{"id": "x", "label": "X"}]}
          ]},
          {"id": "done", "label": "Done", "action": true, "hasChildren": true}
        ]}}
        """.utf8))
        let rows = TreeCursor.rows(tree.treeItems())

        XCTAssertEqual(rows.filter(\.heading).map(\.id), ["sec", "sub", "done"])
        XCTAssertEqual(TreeCursor.move("a", by: 1, in: rows), "x")
        XCTAssertEqual(TreeCursor.move("x", by: -1, in: rows), "a")
        XCTAssertEqual(TreeCursor.resolve(.collapse, cursor: "x", in: rows), .cursor("sub"))
        XCTAssertEqual(TreeCursor.move("x", by: 1, in: rows), "done")
        XCTAssertEqual(TreeCursor.resolve(.expand, cursor: "done", in: rows), .expand("done"))
    }

    func testTreeCursorResolve() {
        let rows = [
            TreeRow(id: "a", depth: 0, parent: nil, hasChildren: true, expanded: true),
            TreeRow(id: "a1", depth: 1, parent: "a", hasChildren: true, expanded: false),
            TreeRow(id: "b", depth: 0, parent: nil, hasChildren: false, expanded: false),
        ]
        let cases: [(TreeKeyAction, String?, TreeCommand?)] = [
            (.move(1), "a", .cursor("a1")),
            (.move(1), nil, .cursor("a")),
            (.activate, "b", .select("b")),
            (.activate, nil, nil),
            (.expand, "a1", .expand("a1")),
            (.expand, "a", .cursor("a1")),
            (.expand, "b", nil),
            (.collapse, "a", .collapse("a")),
            (.collapse, "a1", .cursor("a")),
            (.collapse, "b", nil),
            (.focusMain, nil, .focusMain),
        ]
        for (action, cursor, command) in cases {
            XCTAssertEqual(TreeCursor.resolve(action, cursor: cursor, in: rows), command, "\(action) at \(cursor ?? "nil")")
        }
    }

    func testOptionReturnOnARowDoesNothing() {
        XCTAssertNil(TreeKeys.action(keyCode: 36, control: false, command: false, side: .left, option: true))
    }

    func testTreeCursorSettles() {
        let old = ["a", "more", "b"]
        XCTAssertEqual(TreeCursor.settle("more", activated: true, from: old, to: ["a", "c1", "c2", "b"]), "c1")
        XCTAssertEqual(TreeCursor.settle("b", activated: false, from: old, to: ["a", "more"]), "more")
        XCTAssertEqual(TreeCursor.settle("more", activated: true, from: old, to: ["a", "c1", "more", "b"]), "c1")
        XCTAssertNil(TreeCursor.settle("more", activated: false, from: old, to: ["a", "c1", "more", "b"]))
    }

    func testTreeKeyActions() {
        let rows: [(UInt16, Bool, TreeKeyAction)] = [
            (38, false, .move(1)),
            (125, false, .move(1)),
            (40, false, .move(-1)),
            (126, false, .move(-1)),
            (37, false, .expand),
            (124, false, .expand),
            (4, false, .collapse),
            (123, false, .collapse),
            (36, false, .open),
            (31, false, .activate),
            (53, false, .escape),
            (33, true, .escape),
        ]
        for (keyCode, control, action) in rows {
            for side in SidebarSide.allCases {
                XCTAssertEqual(TreeKeys.action(keyCode: keyCode, control: control, command: false, side: side), action, "\(keyCode) control=\(control) \(side)")
            }
        }
        XCTAssertNil(TreeKeys.action(keyCode: 40, control: false, command: true, side: .left))
    }

    func testChordKeys() {
        XCTAssertEqual([8, 0, 18].map { TreeChord.resolve($0) }, [.focusField, nil, nil])
        XCTAssertEqual([18, 25, 37, 45, 17, 34, 0].map { TreeChord.resolve($0, sessions: true) }, [.jump(1), .jump(9), .last, .needs(1), .tree, .composer, nil])
        XCTAssertEqual([45, 8].map { TreeChord.resolve($0, shift: true, sessions: true) }, [.needs(-1), nil])
    }

    func testShiftedKeyAfterGPassesOutsideAgents() {
        XCTAssertTrue(TreeChord.passes(command: false, control: false, option: false, shift: true, sessions: false))
        XCTAssertFalse(TreeChord.passes(command: false, control: false, option: false, shift: true, sessions: true))
        XCTAssertTrue(TreeChord.passes(command: true, control: false, option: false, shift: false, sessions: true))
        XCTAssertFalse(TreeChord.passes(command: false, control: false, option: false, shift: false, sessions: false))
    }

    func testControlDownLandsTheHeldTreeOnceAndTimesTheDigits() {
        var keys = ControlHoldKeys()
        XCTAssertEqual(keys.flags(control: true, command: false, option: false, shift: false), [.land, .start])
        XCTAssertEqual(keys.flags(control: true, command: true, option: false, shift: false), [.cancel])
        XCTAssertEqual(keys.flags(control: false, command: false, option: false, shift: false), [.cancel])
        XCTAssertEqual(keys.flags(control: true, command: true, option: false, shift: false), [.land, .cancel])
    }

    func testControlTabIsLastSessionOnlyAlone() {
        XCTAssertTrue(SessionKeys.isLast(keyCode: 48, control: true, command: false, option: false, shift: false))
        XCTAssertFalse(SessionKeys.isLast(keyCode: 48, control: true, command: false, option: false, shift: true))
        XCTAssertFalse(SessionKeys.isLast(keyCode: 48, control: false, command: false, option: false, shift: false))
    }

    func testCommandConfirmDecoded() throws {
        let commands = try JSONDecoder().decode([Command].self, from: Data(#"""
        [{"id":"alpha.discard","title":"Discard","plugin":"alpha","hidden":false,"confirm":"Discard changes?"},
         {"id":"alpha.stage","title":"Stage","plugin":"alpha","hidden":false}]
        """#.utf8))
        XCTAssertEqual(commands.map(\.confirm), ["Discard changes?", ""])
    }

    private func docked() -> [TreeRow] {
        let run: JSONValue = .object(["id": .string("run:gr_1"), "label": .string("Review gate"), "open": .string("run"), "hasChildren": .bool(true), "expanded": .bool(true), "children": .array([item("agt_c")])])
        let tree = SDUINode(type: "tree", props: [
            "items": .array([item("wt", expanded: true, children: [run])]),
            "dock": .array([
                .object(["id": .string("gates"), "label": .string("Land gates"), "rows": .array([item("gate-help")]), "cap": .number(6)]),
                .object(["id": .string("graphs"), "label": .string("Graphs"), "expanded": .bool(true), "cap": .number(6), "rows": .array([item("graph:nightly")])]),
            ]),
        ])
        return TreeCursor.rows(tree.treeItems(), dock: tree.treeDock())
    }

    func testEscFoldsOpenDockRow() {
        let rows = docked()
        XCTAssertEqual(TreeKeys.action(keyCode: 53, control: false, command: false, side: .left), .escape)
        XCTAssertEqual(TreeCursor.resolve(.escape, cursor: "graphs", in: rows), .collapse("graphs"))
        XCTAssertEqual(TreeCursor.resolve(.escape, cursor: "graph:nightly", in: rows), .collapse("graphs"))
        XCTAssertEqual(TreeCursor.resolve(.escape, cursor: "agt_c", in: rows), .focusMain)
        XCTAssertEqual(TreeCursor.resolve(.open, cursor: "gates", in: rows), .expand("gates"))
    }

    func testCmdDeleteRemovesTheCursorRow() throws {
        XCTAssertEqual(TreeKeys.action(keyCode: 51, control: false, command: true, side: .left), .remove)
        XCTAssertNil(TreeKeys.action(keyCode: 51, control: false, command: true, side: .left, option: true))
        XCTAssertEqual(TreeCursor.resolve(.remove, cursor: "agt_c", in: docked()), .remove("agt_c"))
        let entry = try XCTUnwrap(SDUIMenuEntry(.object(["action": .string("delete"), "label": .string("Delete Session"), "key": .string("cmd+delete")])))
        XCTAssertEqual(entry.key, "cmd+delete")
    }

    func testMenuEntryKeys() {
        XCTAssertEqual(MenuEntryKey("cmd+delete"), .commandDelete)
        XCTAssertEqual(MenuEntryKey("cmd+return"), .commandReturn)
        XCTAssertEqual(MenuEntryKey("c"), .plain("c"))
        XCTAssertNil(MenuEntryKey(nil))
    }

    func testReturnOnFolderRowStillFolds() {
        XCTAssertEqual(TreeCursor.resolve(.open, cursor: "wt", in: docked()), .collapse("wt"))
    }

    func testAFixedGroupDoesNotFoldByKey() {
        let rows = [
            TreeRow(id: "g", depth: 0, parent: nil, hasChildren: true, expanded: true, fixed: true),
            TreeRow(id: "g1", depth: 1, parent: "g", hasChildren: false, expanded: false),
        ]
        XCTAssertNil(TreeCursor.resolve(.open, cursor: "g", in: rows))
        XCTAssertNil(TreeCursor.resolve(.collapse, cursor: "g", in: rows))
        XCTAssertEqual(TreeCursor.resolve(.expand, cursor: "g", in: rows), .cursor("g1"))
    }
}

private func item(_ id: String, expanded: Bool = false, children: [JSONValue] = []) -> JSONValue {
    .object([
        "id": .string(id),
        "label": .string(id),
        "hasChildren": .bool(!children.isEmpty),
        "expanded": .bool(expanded),
        "children": .array(children),
    ])
}
