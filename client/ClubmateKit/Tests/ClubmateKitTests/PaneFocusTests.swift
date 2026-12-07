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

    func testSlotMapsToItsPlace() {
        var container = ContainerRules.split(Container(), .right).0
        let left = container.active.parts[0].id
        let right = container.active.parts[1].id
        container = ContainerRules.fill(container, activity: "wiki:page/x", in: left).0
        container = ContainerRules.focus(container, part: right).0

        XCTAssertEqual(Place(slot: "part.\(left)", in: container), .part(left))
        XCTAssertEqual(Place(slot: "wiki.view/page/x", in: container), .part(left))
        XCTAssertEqual(Place(slot: "agents.sidebar.field", in: container), .sidebar)
        XCTAssertEqual(Place(slot: "agents.aside", in: container), .part(right))
        XCTAssertNil(Place(slot: "docs.popup", in: container))
        XCTAssertNil(Place(slot: "part.gone", in: container))
        XCTAssertNil(Place(slot: "wiki.view/page/other", in: container))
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

    func testHintsFollowThePaneState() {
        XCTAssertEqual(FocusedPane.tree(field: false).hints, "j/k · ↩ open")
        XCTAssertEqual(FocusedPane.list.hints, "j/k · ↩ open")
        XCTAssertEqual(FocusedPane.graph(history: true).hints, "j/k · ↩ open · h history")
        XCTAssertEqual(FocusedPane.graph(history: false).hints, "j/k · ↩ open")
        XCTAssertEqual(FocusedPane.graph(history: true, edges: true).hints, "j/k · ↩ open · tab edge · h history")
        XCTAssertEqual(FocusedPane.graph(history: true, edges: true, output: true).hints, "j/k · ↩ open · tab edge · o output · h history")
        XCTAssertEqual(FocusedPane.graph(history: false, edges: true, opens: false).hints, "j/k · tab edge")
        XCTAssertEqual(FocusedPane.composer(running: false, queues: false).hints, "↩ send")
        XCTAssertEqual(FocusedPane.composer(running: true, queues: true).hints, "↩ queue · Esc stop")
        XCTAssertNil(FocusedPane.terminal.hints)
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

    func testAgentsPanesNameTheModeAndANoteReplacesTheKeys() {
        let focus = PaneFocus()
        focus.report(.transcript, from: "t", slot: "agents.main", focused: true)
        XCTAssertEqual(focus.mode, "READ")
        focus.report(.composer(running: false, queues: false), from: "c", slot: "code.chat", focused: true)
        XCTAssertNil(focus.mode)
        XCTAssertEqual(focus.hints, "↩ send")
        focus.report(.composer(running: true, queues: false, steps: true), from: "c", slot: "agents.aside", focused: true)
        XCTAssertEqual(focus.mode, "TYPE")
        XCTAssertEqual(focus.typedIn, "agents.aside")
        XCTAssertEqual(focus.hints, "⌘/ keys")
        focus.report(.tree(field: false), from: "s", slot: "agents.sidebar", focused: true)
        XCTAssertEqual(focus.hints, "? keys")

        focus.flash(StopHint.text, for: .seconds(60))

        XCTAssertEqual(focus.hints, StopHint.text)
    }
}
