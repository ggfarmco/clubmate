import XCTest

import ClubmateKit

@MainActor
final class PaneFocusTests: XCTestCase {
    func testFocusReportSetsKeysHolder() {
        let focus = PaneFocus()
        var slots: [String] = []
        focus.onSlot = { slots.append($0) }

        focus.report(.field, from: "f", slot: "agents.sidebar.field", focused: true)
        focus.report(.composer(running: false, queues: false), from: "c", slot: "agents.aside", focused: true)
        focus.report(.transcript, from: "t", slot: "agents.main.transcript", focused: true)

        XCTAssertEqual(slots, ["agents.sidebar.field", "agents.aside", "agents.main.transcript"])
    }

    func testOnlyTheFocusedPaneClearsIt() {
        let focus = PaneFocus()
        focus.report(.tree(field: true), from: "sidebar", focused: true)
        focus.report(.table, from: "main", focused: true)
        focus.report(.tree(field: true), from: "sidebar", focused: false)

        XCTAssertEqual(focus.hints, "j/k · h/l fold")

        focus.report(.table, from: "main", focused: false)

        XCTAssertNil(focus.pane)
    }

    func testMainPaneWithAComposerHandsItFocus() {
        XCTAssertTrue(SDUINode(type: "stack", children: [SDUINode(type: "transcript"), SDUINode(type: "composer")]).hasComposer)
        XCTAssertFalse(SDUINode(type: "stack", children: [SDUINode(type: "transcript", children: [SDUINode(type: "composer")])]).hasComposer)
    }

    func testFontSlotFollowsFocusAndSkipsTerminals() {
        let focus = PaneFocus()
        focus.report(.terminal, from: "t", slot: "editor-nvim.main", focused: true)
        XCTAssertNil(focus.fontSlot)

        focus.report(.composer(running: false, queues: false), from: "c", slot: "agents.main", focused: true)
        XCTAssertEqual(focus.fontSlot, "agents.main")

        focus.report(.field, from: "f", slot: "agents.sidebar.field", focused: true)
        XCTAssertEqual(focus.fontSlot, "agents.sidebar")
    }
}
