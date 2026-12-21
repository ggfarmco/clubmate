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

    func testVoiceColumnNeedsRoomForTheMainPaneElseTheFloatingPanelStays() {
        XCTAssertTrue(ScreenRules.voiceColumnFits(AgentsSection.id, width: 900, gap: 8))
        XCTAssertFalse(ScreenRules.voiceColumnFits(AgentsSection.id, width: 800, gap: 8))
        XCTAssertFalse(ScreenRules.voiceColumnFits(CodeSection.id, width: 1000, gap: 8))
        XCTAssertTrue(ScreenRules.voiceColumnFits(CodeSection.id, width: 1010, gap: 8))
    }

    func testFactoryColumnIsLeading() {
        let slot = ChatColumn.slot(for: FactorySection.id)

        XCTAssertEqual(ScreenRules.edge(of: slot), .leading)
        XCTAssertEqual(ScreenRules.step(.sidebar, by: 1, sidebar: true, column: true, leading: true), .column)
        XCTAssertEqual(ScreenRules.step(.column, by: 1, sidebar: true, column: true, leading: true), .main)
    }

    func testFactoryCardWidth() {
        let slot = ChatColumn.slot(for: FactorySection.id)
        let session = { (width: Double, card: Double?) in ScreenRules.column(slot, width: width, gap: 8, card: card) }

        XCTAssertEqual(session(744, nil), .beside(744 - 8 - 320))
        XCTAssertEqual(session(1024, nil), .beside(1024 - 8 - 410))
        XCTAssertEqual(session(1184, nil), .beside(1184 - 8 - 474))
        XCTAssertEqual(session(1472, nil), .beside(1472 - 8 - 540))
        XCTAssertEqual(session(620, nil), .sheet(ChatColumn.defaultWidth))
        XCTAssertEqual(session(1184, 460), .beside(1184 - 8 - 460))
        XCTAssertEqual(session(1024, 900), .beside(ChatColumn.minWidth))
        XCTAssertEqual(session(1184, 100), .beside(1184 - 8 - 320))
        XCTAssertFalse(ScreenRules.chatFits(FactorySection.id, width: 600, gap: 8))
    }

    func testAnAsideKeepsADocReadable() {
        let fit = { (width: Double, dragged: Double?) in ScreenRules.column(AgentsSection.asideSlot, width: width, gap: 8, aside: dragged, doc: true) }

        XCTAssertEqual(fit(980, nil), .below)
        XCTAssertEqual(fit(1310, nil), .beside(400))
        XCTAssertEqual(fit(1630, nil), .beside(440))
        XCTAssertEqual(fit(1310, 900), .beside(1310 - 8 - 590))
    }

    func testWikiColumnStaysTrailingWithItsOldWidth() {
        let slot = ChatColumn.slot(for: "wiki")

        XCTAssertEqual(ScreenRules.edge(of: slot), .trailing)
        XCTAssertEqual(ScreenRules.column(slot, width: 1200, gap: 8), .beside(ChatColumn.defaultWidth))
        XCTAssertEqual(ScreenRules.column(slot, width: 1200, gap: 8, chat: 900), .beside(596))
        XCTAssertTrue(ScreenRules.chatFits("wiki", width: 500, gap: 8))
    }
}
