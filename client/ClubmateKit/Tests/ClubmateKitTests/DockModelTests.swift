import XCTest

import ClubmateKit

final class DockModelTests: XCTestCase {
    private let plugins = ["agents", "backlog", "wiki", "graphs", "cron", "triggers", "processes"]

    func testFourSlotsAt256() {
        XCTAssertEqual(DockModel.visible(order: plugins, more: [], width: 256), ["agents", "backlog", "wiki", "graphs"])
        XCTAssertFalse(DockModel.compact(width: 256))
    }

    func testThreeAt200() {
        XCTAssertEqual(DockModel.visible(order: plugins, more: ["backlog"], width: 200), ["agents", "wiki", "graphs"])
        XCTAssertTrue(DockModel.compact(width: 200))
    }

    func testLongNamePushesSlotsToMoreUpToTheCap() {
        XCTAssertEqual(DockModel.slots(width: 256, name: 100), 4)
        XCTAssertEqual(DockModel.slots(width: 256, name: 131), 3)
        XCTAssertEqual(DockModel.slots(width: 320, name: 400), DockModel.slots(width: 320, name: DockModel.switcherCap))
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
