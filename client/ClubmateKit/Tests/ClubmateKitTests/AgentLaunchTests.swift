import XCTest

import ClubmateKit

final class AgentLaunchTests: XCTestCase {
    func testOnlyADirectStartFromAnAgentSessionIsRefused() {
        let agent = ["CLUBMATE_AGENT_SESSION": "agt_1"]
        XCTAssertTrue(AgentLaunch.refused(env: agent, parent: 4242, testMode: false))
        XCTAssertFalse(AgentLaunch.refused(env: agent, parent: 1, testMode: false), "opened through LaunchServices")
        XCTAssertFalse(AgentLaunch.refused(env: agent, parent: 4242, testMode: true), "test app")
        XCTAssertFalse(AgentLaunch.refused(env: [:], parent: 4242, testMode: false), "the user's terminal")
    }
}
