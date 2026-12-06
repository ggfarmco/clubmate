import Foundation
import XCTest

import ClubmateKit

final class ShellRulesTests: XCTestCase {
    private let roots = ["a": "r1", "b": "r1", "c": "r2"]

    private func main(_ session: String, split: SplitContent? = nil, keys: ShellPane = .main) -> ShellState {
        ShellState(selected: session, keys: keys, split: split, mainPlugin: "agents", pickedPlugin: "agents")
    }

    private func session(_ id: String, option: Bool = false, in state: ShellState) -> ShellChange {
        ShellRules.select(row: id, plugin: "agents", option: option, root: roots[id], in: state)
    }

    func testPlainClickOnTaskShowsItInMainPane() {
        let change = ShellRules.select(row: "t1", plugin: "backlog", option: false, in: main("a", keys: .sidebar))

        XCTAssertEqual(change.state.mainPlugin, "backlog")
        XCTAssertEqual(change.state.keys, .main)
        XCTAssertEqual(change.state.selected, "a")
        XCTAssertNil(change.select)
    }

    func testOptionClickPutsRowInSplitReplacingIt() {
        let change = session("b", option: true, in: main("a", split: .terminal("x")))

        XCTAssertEqual(change.state.split, .session("b"))
        XCTAssertEqual(change.state.keys, .split)
        XCTAssertEqual(change.state.selected, "a")
    }

    func testOptionClickOnSelectedSessionSwaps() {
        let change = session("a", option: true, in: main("a", split: .session("b")))

        XCTAssertEqual(change.state.mainSession, "b")
        XCTAssertEqual(change.state.split, .session("a"))
        XCTAssertEqual(change.select, "b")
    }

    func testOptionClickTaskPutsPageInSplitUnlessMainShowsIt() {
        let change = ShellRules.select(row: "t1", plugin: "backlog", option: true, in: main("a", split: .session("b"), keys: .sidebar))

        XCTAssertEqual(change.state.split, .page(plugin: "backlog"))
        XCTAssertEqual(change.state.keys, .split)
        XCTAssertEqual(change.state.mainSession, "a")
        var page = main("a")
        page.mainPlugin = "backlog"
        XCTAssertEqual(ShellRules.select(row: "t2", plugin: "backlog", option: true, in: page).state.split, nil)
    }

    func testNarrowAreaOpensSplitFullWidth() {
        XCTAssertTrue(SplitLayout.fullWidth(.askPage(parent: "a"), area: 900))
        XCTAssertFalse(SplitLayout.fullWidth(.session("b"), area: 900))
        XCTAssertTrue(SplitLayout.fullWidth(.session("b"), area: 600))
        XCTAssertEqual(SplitLayout.width(.session("b"), area: 900, saved: 700), 580)
    }

    func testRowAndMarkMapToSplitContent() {
        XCTAssertEqual(RowSplit.session("mirror:agt_1a"), "agt_1a")
        XCTAssertNil(RowSplit.session("wt:/r"))
        XCTAssertEqual(RowSplit.mark("nvim", row: "mirror:wt:/r/x"), .nvim(root: "/r/x"))
        XCTAssertNil(RowSplit.mark("terminals", row: "wt:/r"))
    }

    func testSplitSessionThatBecomesSelectedLeavesSplit() {
        let state = ShellRules.selected("b", in: main("a", split: .session("b"), keys: .split))

        XCTAssertEqual(state.mainSession, "b")
        XCTAssertNil(state.split)
        XCTAssertEqual(state.keys, .main)
        XCTAssertEqual(ShellRules.selected("c", in: main("a", split: .session("b"))).split, .session("b"))
    }

    func testPlainClickOnSessionInSplitFocusesSplit() {
        let change = session("b", in: main("a", split: .session("b"), keys: .sidebar))

        XCTAssertEqual(change.state.keys, .split)
        XCTAssertEqual(change.state.mainSession, "a")
        XCTAssertNil(change.select)
    }

    func testBoundContentHidesWhenMainIsNotParent() {
        let away = session("c", in: main("a", split: .aside(parent: "a")))

        XCTAssertEqual(away.state.split, .aside(parent: "a"))
        XCTAssertNil(away.state.visibleSplit)
        XCTAssertNil(ShellRules.select(row: "t1", plugin: "backlog", option: false, in: main("a", split: .aside(parent: "a"))).state.visibleSplit)
        XCTAssertEqual(session("a", in: away.state).state.visibleSplit, .aside(parent: "a"))
    }

    func testCmdWInSplitHidesIt() {
        let change = ShellRules.closeKey(in: main("a", split: .terminal("x"), keys: .split))

        XCTAssertNil(change.state.split)
        XCTAssertEqual(change.state.keys, .main)
    }

    func testCmdWOnMainPromotesSessionSplit() {
        let change = ShellRules.closeKey(in: main("a", split: .session("b")))

        XCTAssertEqual(change.state.mainSession, "b")
        XCTAssertNil(change.state.split)
        XCTAssertEqual(change.note, .now(.session("b")))
        XCTAssertEqual(change.note?.text { _ in "Fix login" }, "Now: Fix login")
        XCTAssertEqual(change.select, "b")
    }

    func testCmdWOnMainWithPageSplitDoesNothing() {
        let state = main("a", split: .page(plugin: "backlog"))

        XCTAssertEqual(ShellRules.closeKey(in: state), ShellChange(state: state))
    }

    func testCmdWOnScratchDoesNothing() {
        var state = main("a", split: .session("b"), keys: .scratchEditor)
        state.screen = .scratch

        XCTAssertEqual(ShellRules.closeKey(in: state), ShellChange(state: state))
        state.keys = .sidebar
        XCTAssertEqual(ShellRules.closeKey(in: state), ShellChange(state: state))
    }

    func testCmdJUsesKeysHolderSession() {
        let change = ShellRules.toggleScratch(selected: "c", keysSession: "b", rootOf: { self.roots[$0] }, in: main("c", split: .session("b"), keys: .split))

        XCTAssertEqual(change.state.screen, .scratch)
        XCTAssertEqual(change.state.scratchRoot, "r1")
        XCTAssertEqual(change.state.selected, "b")
        XCTAssertEqual(change.select, "b")
        XCTAssertEqual(ShellRules.toggleScratch(selected: "b", keysSession: nil, rootOf: { self.roots[$0] }, in: change.state).state.screen, .main)
    }

    func testCmdJDisabledWithoutWorktree() {
        let state = ShellRules.select(row: "run1", plugin: "graphs", option: false, in: main("a")).state

        let change = ShellRules.toggleScratch(selected: "a", keysSession: nil, rootOf: { self.roots[$0] }, in: state)

        XCTAssertEqual(change, ShellChange(state: state, note: .noWorktree))
        XCTAssertEqual(change.note?.text { _ in "" }, "No worktree for this page")
    }

    func testCmdBCyclesOnScratch() {
        var state = main("a", keys: .scratchEditor)
        state.screen = .scratch

        XCTAssertTrue(ShellRules.scratchChat(hidden: true, in: state) == (.scratchColumn, true))
        XCTAssertTrue(ShellRules.scratchChat(hidden: false, in: state) == (.scratchColumn, false))
        state.keys = .scratchColumn
        XCTAssertTrue(ShellRules.scratchChat(hidden: false, in: state) == (.scratchEditor, false))
    }

    func testCmdJMovesNvimOutOfSplit() {
        let change = ShellRules.toggleScratch(selected: "a", keysSession: "a", rootOf: { self.roots[$0] }, in: main("a", split: .nvim(root: "r1")))

        XCTAssertNil(change.state.split)
        XCTAssertEqual(change.state.screen, .scratch)
    }

    func testSelectOnScratchShowsItsPair() {
        let scratch = ShellRules.toggleScratch(selected: "a", keysSession: nil, rootOf: { self.roots[$0] }, in: main("a")).state

        let change = session("c", in: scratch)

        XCTAssertEqual(change.state.scratchRoot, "r2")
        XCTAssertEqual(change.state.screen, .scratch)
        XCTAssertEqual(change.select, "c")
        XCTAssertEqual(ShellRules.select(row: "t1", plugin: "backlog", option: false, in: scratch).state.screen, .main)
    }

    func testDrawerPickOnScratchFindsTheSessionsWorktree() throws {
        let sidebar = try JSONDecoder().decode(SDUINode.self, from: Data(#"""
        {"type": "stack", "children": [{"type": "tree", "id": "sessions", "props": {"items": [
          {"id": "wt:inbox:needs", "label": "Needs you", "hasChildren": true, "children": [{"id": "mirror:b", "label": "B", "mirrorOf": "b"}]},
          {"id": "h", "label": "H"},
          {"id": "wt:/r1", "label": "main", "hasChildren": true, "children": [{"id": "a", "label": "A"}]},
          {"id": "wt:/r2", "label": "side", "hasChildren": true, "children": [{"id": "b", "label": "B"}]},
          {"id": "wt:service", "label": "Service", "hasChildren": true, "children": [{"id": "s", "label": "S"}]}]}}]}
        """#.utf8))

        XCTAssertEqual(AgentsSection.worktree(of: "mirror:b", sidebar: sidebar, home: "/h"), "/r2")
        XCTAssertEqual(AgentsSection.worktree(of: "a", sidebar: sidebar, home: "/h"), "/r1")
        XCTAssertEqual(AgentsSection.worktree(of: "h", sidebar: sidebar, home: "/h"), "/h")
        XCTAssertNil(AgentsSection.worktree(of: "s", sidebar: sidebar, home: "/h"))
        XCTAssertEqual(AgentsSection.branch(of: "/r2", sidebar: sidebar), "side")
        XCTAssertNil(AgentsSection.branch(of: "/gone", sidebar: sidebar))
    }

    func testScratchReportsTheColumnsSessionNotTheSelected() throws {
        let column = try JSONDecoder().decode(SDUINode.self, from: Data(#"{"type": "stack", "children": [{"type": "composer", "id": "agt_b/composer/3"}]}"#.utf8))
        let picker = try JSONDecoder().decode(SDUINode.self, from: Data(#"{"type": "list", "id": "chat/sessions"}"#.utf8))

        XCTAssertEqual(AgentsSection.columnSession(column), "agt_b")
        XCTAssertNil(AgentsSection.columnSession(picker))
    }

    func testPickPluginCountsMore() {
        let dock = DockState(order: ["agents", "backlog", "wiki", "graphs", "cron"], more: ["graphs"])

        let change = ShellRules.pickPlugin(index: 4, dock: dock, in: main("a"))

        XCTAssertEqual(change.state.pickedPlugin, "graphs")
        XCTAssertEqual(change.state.mainPlugin, "agents")
        XCTAssertEqual(change.state.keys, .sidebar)
        XCTAssertEqual(ShellRules.pickPlugin(index: 6, dock: dock, in: main("a")).state, main("a"))
    }

    func testEscFromTranscriptStaysWhenSidebarHidden() {
        XCTAssertEqual(ShellRules.escape(sidebarOnScreen: false, in: main("a")).state.keys, .main)
        XCTAssertEqual(ShellRules.escape(sidebarOnScreen: true, in: main("a")).state.keys, .sidebar)
    }

    func testTerminalKeyTogglesSelectedRootsTerminal() {
        let shown = ShellRules.terminalKey(selectedRoot: "r1", terminal: "t1", in: main("a", split: .terminal("t2")))

        XCTAssertEqual(shown.state.split, .terminal("t1"))
        XCTAssertEqual(shown.state.keys, .split)
        XCTAssertNil(ShellRules.terminalKey(selectedRoot: "r1", terminal: "t1", in: shown.state).state.split)
    }

    func testTerminalTargetIsTheFrontOneElseTheLastUsedLiveOne() {
        let list = [
            TerminalInstance(id: "t1", title: "1", root: "/r1", session: "t1", lastUsed: 1),
            TerminalInstance(id: "t2", title: "2", root: "/r1", session: "t2", lastUsed: 2),
            TerminalInstance(id: "t3", title: "3", root: "/r1", session: "t3", exited: true, lastUsed: 3),
            TerminalInstance(id: "t4", title: "4", root: "/r2", session: "t4", lastUsed: 4),
        ]

        XCTAssertEqual(TerminalInstances.target(root: "/r1", shown: "t4", in: list)?.id, "t2")
        XCTAssertEqual(TerminalInstances.target(root: "/r1", shown: "t1", in: list)?.id, "t1")
    }

    func testSessionGoneSuccessorTakesItsPlace() {
        let change = ShellRules.sessionGone("b", successor: "b2", in: main("a", split: .session("b")))

        XCTAssertEqual(change.state.split, .session("b2"))
        XCTAssertEqual(change.state.selected, "a")
        XCTAssertNil(change.select)
        XCTAssertEqual(ShellRules.sessionGone("a", successor: "a2", in: main("a")).select, "a2")
        XCTAssertEqual(ShellRules.sessionGone("a", successor: nil, in: main("a")).state.selected, "a")
    }

    func testRootGoneSendsScratchToMain() {
        let scratch = ShellRules.toggleScratch(selected: "a", keysSession: nil, rootOf: { self.roots[$0] }, in: main("a")).state

        let change = ShellRules.rootGone("r1", in: scratch)

        XCTAssertEqual(change.state.screen, .main)
        XCTAssertNil(change.state.scratchRoot)
        XCTAssertEqual(change.note, .worktreeRemoved)
    }

    func testNarrowKeepsKeysInSplit() {
        let change = ShellRules.narrow(true, in: main("a", split: .session("b"), keys: .split))

        XCTAssertEqual(change.state.keys, .split)
        XCTAssertEqual(change.state.front(narrow: true), .split)
    }

    func testNarrowSelectBringsMainToFront() {
        let narrow = ShellRules.narrow(true, in: main("a", split: .session("b"), keys: .split)).state

        let change = session("c", in: narrow)

        XCTAssertEqual(change.state.front(narrow: true), .main)
        XCTAssertEqual(change.state.split, .session("b"))
    }

    func testCmdNIsPluginNewWhenTreeHasKeys() {
        var state = main("a", keys: .sidebar)
        state.pickedPlugin = "backlog"

        XCTAssertEqual(ShellRules.newTarget(in: state), .plugin("backlog"))
        state.keys = .main
        XCTAssertEqual(ShellRules.newTarget(in: state), .session)
    }

    func testPaneKeysStepAcrossPanesToTheSidebar() {
        let state = main("a", split: .session("b"))
        let panes = state.panes(columnShown: false)

        XCTAssertEqual(ShellRules.stepPane(1, panes: panes, in: state).state.keys, .split)
        XCTAssertEqual(ShellRules.stepPane(1, panes: panes, in: main("a", split: .session("b"), keys: .split)).state.keys, .split)
        XCTAssertEqual(ShellRules.stepPane(-1, panes: panes, in: state).state.keys, .sidebar)
    }

    func testDockKeepsSavedOrderAndAddsNewPlugins() {
        let dock = DockState(order: ["wiki", "gone", "agents"], more: ["gone", "wiki"])

        XCTAssertEqual(dock.resolved(["agents", "backlog", "wiki"]), DockState(order: ["wiki", "agents", "backlog"], more: ["wiki"]))
    }

    func testSplitContentRoundTripsAsJSON() throws {
        let contents: [SplitContent] = [.session("s"), .aside(parent: "a"), .tour(parent: "a"), .askPage(parent: "a"), .terminal("t"), .nvim(root: "/r"), .page(plugin: "wiki")]

        let decoded = try JSONDecoder().decode([SplitContent].self, from: JSONEncoder().encode(contents))

        XCTAssertEqual(decoded, contents)
    }

    func testOfferRunsItsMoveInTheShell() {
        let scratch = ShellRules.offer(OfferMove(kind: .scratch, root: "r1", session: "b"), in: main("a", split: .session("b")))
        XCTAssertEqual([scratch.state.screen == .scratch, scratch.state.keys == .scratchEditor], [true, true])
        XCTAssertEqual(scratch.state.scratchRoot, "r1")
        XCTAssertEqual(scratch.state.split, .session("a"))
        XCTAssertEqual(scratch.select, "b")

        let terminal = ShellRules.offer(OfferMove(kind: .terminal, terminal: "t1"), in: main("a"))
        XCTAssertEqual(terminal.state.split, .terminal("t1"))
        XCTAssertEqual(terminal.state.keys, .split)

        let place = ShellRules.offer(OfferMove(kind: .place, section: "backlog", slot: "backlog.main"), in: main("a", keys: .sidebar))
        XCTAssertEqual(place.state.mainPlugin, "backlog")
        XCTAssertEqual(place.state.keys, .main)
        XCTAssertEqual(place.state.selected, "a")
    }
}
