import XCTest

import ClubmateKit

final class DockModelTests: XCTestCase {
    private let plugins = ["agents", "backlog", "wiki", "graphs", "cron", "triggers", "processes"]

    func testFourSlotsAt256() {
        XCTAssertEqual(DockModel.visible(order: plugins, more: [], width: 256), ["agents", "backlog", "wiki", "graphs"])
    }

    func testThreeAt200() {
        XCTAssertEqual(DockModel.visible(order: plugins, more: ["backlog"], width: 200), ["agents", "wiki", "graphs"])
    }

    func testSlotGoesToMoreOnlyWhenTheWholeNameThenFits() {
        XCTAssertEqual(DockModel.slots(width: 256, name: 60), 4)
        XCTAssertEqual(DockModel.slots(width: 256, name: 90), 3)
        XCTAssertEqual(DockModel.slots(width: 256, name: 400), 3)
        XCTAssertEqual(DockModel.slots(width: 200, name: 400), 2)
    }

    func testCutKeepsTheLastWordInTheMiddleAndEndsUnderTenCells() {
        let fits = { (n: Int) in { (s: String) in s.count <= n } }

        XCTAssertEqual(DockModel.cut("clubmate", fits: fits(10)), "clubmate")
        XCTAssertEqual(DockModel.cut("taxonomy-service-migration-2026", fits: fits(10)), "taxo…-2026")
        XCTAssertEqual(DockModel.cut("taxonomy-pipeline", fits: fits(10)), "taxon…line")
        XCTAssertEqual(DockModel.cut("taxonomy-pipeline", fits: fits(8)), "taxonom…")
    }

    func testSixAt320() {
        XCTAssertEqual(DockModel.slots(width: 320), 6)
    }

    func testIndexCountsMore() {
        let dock = DockModel.moveToMore("backlog", in: DockState(order: plugins))

        XCTAssertEqual(DockModel.overflow(order: dock.order, more: dock.more, width: 256), ["triggers", "processes", "backlog"])
        XCTAssertEqual(DockModel.plugin(at: 2, dock: dock), "wiki")
        XCTAssertEqual(DockModel.plugin(at: 7, dock: dock), "backlog")
        XCTAssertNil(DockModel.plugin(at: 8, dock: dock))
    }

    func testShowInDockTakesTheLastSlot() {
        let dock = DockModel.showInDock("processes", in: DockState(order: plugins, more: ["processes"]), width: 256)

        XCTAssertEqual(DockModel.visible(order: dock.order, more: dock.more, width: 256), ["agents", "backlog", "wiki", "processes"])
        XCTAssertEqual(DockModel.plugin(at: 5, dock: dock), "graphs")
    }

    func testResetRestoresAll() {
        let moved = DockModel.moveToMore("agents", in: DockState(order: plugins))

        XCTAssertEqual(DockModel.reset().resolved(plugins), DockState(order: plugins))
        XCTAssertNotEqual(moved.resolved(plugins), DockState(order: plugins))
    }

    func testNvimAndTerminalsGetSlots() throws {
        let ids = ["wiki", "backlog", "terminals", "editor-nvim", "agents", "graphs"]
        let list = ids.enumerated().map { #"{"id":"\#($1)","title":"\#($1)","icon":"x","order":\#($0),"scope":"workspace","plugin":"\#($1)","sidebar":\#($1 != "graphs")}"# }
        let sections = try JSONDecoder().decode([SectionInfo].self, from: Data("[\(list.joined(separator: ","))]".utf8))
        let plugins = DockModel.plugins(sections).map(\.id)

        XCTAssertEqual(plugins, ["agents", "editor-nvim", "terminals", "backlog", "wiki"])
        XCTAssertEqual(DockState(order: ["wiki", "agents", "backlog"]).resolved(plugins).order, ["wiki", "agents", "backlog", "editor-nvim", "terminals"])
    }
}
