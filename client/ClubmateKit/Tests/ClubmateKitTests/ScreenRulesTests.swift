import Foundation
import XCTest

import ClubmateKit
import ClubmateProtocol

final class ScreenRulesTests: XCTestCase {
    private let session = ActivityID.session("agt_1")
    private let nvim = ActivityID.nvim(root: "/r")
    private let terminal = ActivityID.terminal("t1")

    private func screens(_ activities: String...) -> Screens {
        activities.reduce(Screens(front: AgentsSection.id)) { ScreenRules.show($0, activity: $1) }
    }

    func testPickKeepsEachScreensPlace() {
        var screens = ScreenRules.focus(screens(session, nvim), .column)
        screens = ScreenRules.pick(screens, plugin: AgentsSection.id)
        XCTAssertEqual(screens.place, .main)
        XCTAssertEqual(screens.activity, session)

        screens = ScreenRules.pick(screens, plugin: CodeSection.id)

        XCTAssertEqual(screens.place, .column)
        XCTAssertEqual(screens.activity, nvim)
    }

    func testFirstVisitPutsKeysInTheTreeUnlessItIsHidden() {
        XCTAssertEqual(ScreenRules.pick(screens(session), plugin: "backlog").place, .sidebar)
        XCTAssertEqual(ScreenRules.pick(screens(session), plugin: "backlog", treeHidden: true).place, .main)
    }

    func testPluginWithoutATreeKeepsTheTree() {
        let screens = ScreenRules.pick(screens(nvim), plugin: "lazygit", hasTree: false)

        XCTAssertEqual(screens.front, "lazygit")
        XCTAssertEqual(screens.tree, CodeSection.id)
        XCTAssertEqual(screens.place, .main)
    }

    func testCodeGoesToTheWorktreeAndBack() {
        XCTAssertEqual(ScreenRules.code(screens(session), root: "/r", chat: "agt_9"), .success(.nvim(root: "/r")))
        XCTAssertEqual(ScreenRules.code(screens(nvim, session), root: nil, chat: nil), .failure(.noWorktree))
        XCTAssertEqual(ScreenRules.code(screens(nvim), root: nil, chat: "agt_1"), .success(.session("agt_1")))
        XCTAssertEqual(ScreenRules.code(screens(nvim), root: nil, chat: nil), .success(.agents))
        XCTAssertEqual(ScreenRules.code(screens(nvim, "backlog:main"), root: nil, chat: nil), .success(.nvim(root: "/r")))
        XCTAssertEqual(ScreenRules.code(screens("backlog:main"), root: nil, chat: nil), .failure(.noNvim))
    }

    func testTerminalGoesBackToTheScreenBefore() {
        let running = TerminalInstance(id: "t1", title: "zsh", root: "/r", session: "s")

        XCTAssertEqual(ScreenRules.terminal(screens(nvim), root: "/r", terminals: [running]), .show(running))
        XCTAssertEqual(ScreenRules.terminal(screens(nvim), root: "/other", terminals: [running]), .start(root: "/other"))
        XCTAssertEqual(ScreenRules.terminal(screens(nvim), root: nil, terminals: [running]), .refused(.noWorktree))
        XCTAssertEqual(ScreenRules.terminal(screens(session, nvim, terminal), root: "/r", terminals: [running]), .back(CodeSection.id))
        XCTAssertEqual(ScreenRules.terminal(ScreenRules.show(screens(nvim, terminal), activity: ActivityID.terminal("t2")), root: "/r", terminals: [running]), .back(CodeSection.id))
    }

    func testNeedsOpensInTheColumnOnlyForTheWorktreeOnScreen() {
        let same = ScreenRules.needs(screens(nvim), session: "agt_2", root: "/r/")
        XCTAssertEqual(same.front, CodeSection.id)
        XCTAssertEqual(same.place, .column)

        for other in [ScreenRules.needs(screens(nvim), session: "agt_2", root: "/other"), ScreenRules.needs(screens(nvim, session), session: "agt_2", root: "/r")] {
            XCTAssertEqual(other.activity, ActivityID.session("agt_2"))
            XCTAssertEqual(other.place, .main)
        }
    }

    func testGoneActivityLeavesTheScreenEmpty() {
        let left = ScreenRules.gone(screens(session, nvim), nvim)

        XCTAssertNil(left.activity)
        XCTAssertEqual(left.front, CodeSection.id)
        XCTAssertEqual(left.place, .sidebar)
        XCTAssertEqual(ScreenRules.gone(left, "backlog:main"), left)
    }

    func testSuccessorKeepsThePick() {
        XCTAssertEqual(ScreenRules.successor(screens(session, nvim), old: "agt_1", new: "agt_2").shown, [AgentsSection.id: ActivityID.session("agt_2"), CodeSection.id: nvim])
    }

    func testStepWalksSidebarMainColumn() {
        XCTAssertEqual(ScreenRules.step(.sidebar, by: 1, sidebar: true, column: true), .main)
        XCTAssertEqual(ScreenRules.step(.main, by: 1, sidebar: true, column: true), .column)
        XCTAssertNil(ScreenRules.step(.main, by: 1, sidebar: true, column: false))
        XCTAssertEqual(ScreenRules.step(.column, by: 1, sidebar: true, column: true, side: .right), .sidebar)
        XCTAssertNil(ScreenRules.step(.main, by: -1, sidebar: false, column: true))
    }

    func testReportNamesTheColumnsSession() {
        let screens = ScreenRules.focus(screens(session, terminal, nvim), .column)

        let report = ShellScreenReport(workspaceId: "w", screens: screens, place: .column, chat: "agt_2")

        XCTAssertEqual(report.views, [nvim, ActivityID.session("agt_2")])
        XCTAssertEqual(report.viewsBehind, [session, terminal])
        XCTAssertEqual(report.viewsKeys, ActivityID.session("agt_2"))
        XCTAssertEqual(report.onScreen, ["nvim:/r", "session:agt_2"])
        XCTAssertEqual(report.keys, "session:agt_2")
        XCTAssertEqual(report.scratchRoot, "/r")
        XCTAssertEqual(report.scratchSession, "agt_2")
        XCTAssertEqual(ShellScreenReport(workspaceId: "w", screens: screens, place: .sidebar).keys, "sidebar:editor-nvim")
    }

    private func tabs(_ json: String) throws -> SavedTabs {
        try JSONDecoder().decode(SavedTabs.self, from: Data(json.utf8))
    }

    private func part(_ id: String, _ activity: String?) -> String {
        #"{"part":{"id":"\#(id)"\#(activity.map { #","activity":"\#($0)""# } ?? "")}}"#
    }

    private func tab(_ keys: String, _ root: String, pad: String = #"{"keys":null}"#, padShown: Bool = false) -> String {
        #"{"id":"t","layout":{"root":\#(root),"keys":"\#(keys)"},"pad":\#(pad),"padShown":\#(padShown)}"#
    }

    func testMigrationTakesTheMostRecentPerPlugin() throws {
        let pair = #"{"axis":"right","ratio":0.5,"first":\#(part("p1", session)),"second":\#(part("p2", nvim))}"#
        let other = tab("p3", part("p3", ActivityID.session("agt_2")))
        let saved = try tabs(#"{"tabs":[\#(other),\#(tab("p2", pair))],"front":1,"recent":["\#(nvim)","agents:session/agt_2"]}"#)

        let screens = ScreenMigration.from(tabs: saved)

        XCTAssertEqual(screens.front, CodeSection.id)
        XCTAssertEqual(screens.shown, [CodeSection.id: nvim, AgentsSection.id: ActivityID.session("agt_2")])
        XCTAssertEqual(screens.place, .main)
    }

    func testMigrationTakesThePad() throws {
        let pad = #"{"root":\#(part("p2", nvim)),"keys":"p2"}"#

        let hidden = ScreenMigration.from(tabs: try tabs(#"{"tabs":[\#(tab("p1", part("p1", session), pad: pad))],"front":0}"#))
        let shown = ScreenMigration.from(tabs: try tabs(#"{"tabs":[\#(tab("p1", part("p1", session), pad: pad, padShown: true))],"front":0}"#))

        XCTAssertEqual(hidden.front, AgentsSection.id)
        XCTAssertEqual(hidden.nvimRoot, "/r")
        XCTAssertEqual(shown.front, CodeSection.id)
    }

    func testTheChatIsBesideTheNvimOnlyWhileTheNvimKeeps600() {
        let chat = ChatColumn.slot(for: CodeSection.id)

        XCTAssertEqual(ScreenRules.column(chat, width: 1000, gap: 8), .beside(392))
        XCTAssertEqual(ScreenRules.column(chat, width: 999, gap: 8), .sheet(392))
        XCTAssertEqual(ScreenRules.column(chat, width: 300, gap: 8), .sheet(300))
    }

    func testTheAsideTakesTheWholeAreaWhenTwoPanesDoNotFit() {
        XCTAssertEqual(ScreenRules.column(AgentsSection.asideSlot, width: 1000, gap: 8), .beside(392))
        XCTAssertEqual(ScreenRules.column(AgentsSection.asideSlot, width: 1000, gap: 8, aside: 900), .beside(672))
        XCTAssertEqual(ScreenRules.column(AgentsSection.asideSlot, width: 647, gap: 8), .alone)
    }

    func testMigrationOfAnEmptyTabIsAgents() throws {
        let screens = ScreenMigration.from(tabs: try tabs(#"{"tabs":[\#(tab("p1", part("p1", nil)))],"front":0,"lastNvim":"/old"}"#))

        XCTAssertEqual(screens.front, AgentsSection.id)
        XCTAssertEqual(screens.shown, [CodeSection.id: ActivityID.nvim(root: "/old")])
    }

    func testMigratesTheShellStateBeforeTabs() {
        let old: [String: JSONValue] = [
            "section": .string("agents"),
            "screen": .string("scratch"),
            "scratchRoot": .string("/r"),
            "split": .object(["kind": .string("terminal"), "id": .string("t1")]),
            "scratch//r": .object(["column": .string("chat")]),
            "sidebarWidth": .number(240),
        ]

        let (screens, deleted) = ScreenMigration.from(shell: old, selected: "agt_1")

        XCTAssertEqual(screens.front, AgentsSection.id)
        XCTAssertEqual(screens.shown, [AgentsSection.id: session, TerminalsSection.id: terminal, CodeSection.id: nvim])
        XCTAssertEqual(deleted, ["screen", "split", "scratchRoot", "scratch//r"])
    }
}
