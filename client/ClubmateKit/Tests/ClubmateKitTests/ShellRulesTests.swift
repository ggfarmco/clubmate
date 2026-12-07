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
        XCTAssertEqual(ShellRules.newTarget(place: .part("p1"), picked: "backlog"), .session)
        XCTAssertEqual(ShellRules.newTarget(place: .sidebar, picked: AgentsSection.id), .session)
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
}
