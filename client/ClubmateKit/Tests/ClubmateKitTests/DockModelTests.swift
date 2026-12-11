import XCTest

import ClubmateKit

final class DockModelTests: XCTestCase {
    private let plugins = ["agents", "backlog", "wiki", "graphs", "cron", "triggers", "processes"]

    func testIndexCountsMore() {
        let dock = DockModel.moveToMore("backlog", in: DockState(order: plugins))

        XCTAssertEqual(DockModel.overflow(order: dock.order, more: dock.more, width: 256), ["triggers", "processes", "backlog"])
        XCTAssertEqual(DockModel.plugin(at: 2, dock: dock), "wiki")
        XCTAssertEqual(DockModel.plugin(at: 7, dock: dock), "backlog")
        XCTAssertNil(DockModel.plugin(at: 8, dock: dock))
    }
}
