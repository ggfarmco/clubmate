import XCTest

import ClubmateKit

final class ShellRulesTests: XCTestCase {
    func testPickPluginCountsMore() {
        let dock = DockState(order: ["agents", "backlog", "wiki", "graphs", "cron"], more: ["graphs"])

        XCTAssertEqual(ShellRules.pickPlugin(index: 4, dock: dock), "graphs")
        XCTAssertNil(ShellRules.pickPlugin(index: 6, dock: dock))
    }

    func testCmdNIsPluginNewWhenTreeHasKeys() {
        XCTAssertEqual(ShellRules.newTarget(place: .sidebar, picked: "backlog"), .plugin("backlog"))
        XCTAssertEqual(ShellRules.newTarget(place: .main, picked: "backlog"), .session)
        XCTAssertEqual(ShellRules.newTarget(place: .sidebar, picked: AgentsSection.id), .session)
    }
}
