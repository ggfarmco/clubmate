import XCTest

import ClubmateKit

final class AgentTallyTests: XCTestCase {
    func testCountsTheNeedsYouGroupAndTheOpenItems() {
        let tally = AgentTally([
            AgentSession(id: "a", status: .waiting, needsYou: true, active: true, openCount: 1, listOpen: 3, inboxKey: "0 t1 a"),
            AgentSession(id: "b", parentSession: "a", status: .waiting, needsYou: true, active: true, openCount: 2),
            AgentSession(id: "c", status: .running, active: true),
            AgentSession(id: "o", status: .done, inboxKey: "1 t2 o"),
            AgentSession(id: "d", status: .done, needsYou: true, group: .closed),
        ])
        XCTAssertEqual(tally.active, 3)
        XCTAssertEqual(tally.needYou, 1)
        XCTAssertEqual(tally.open, 3)
    }
}
