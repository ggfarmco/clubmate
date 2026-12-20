import Foundation
import XCTest

import ClubmateProtocol

final class AgentSessionTests: XCTestCase {

    func testCardEntryCountsOnItsHomeDotOnly() throws {
        let entry = #"{"id":"fc_0123456789abcdef","kind":"card","home":"factory","label":"Product","inboxKey":"020261220T100000.000000000Z fc_0123456789abcdef","needsYou":true,"card":{"board":"bd_1","id":"fc_0123456789abcdef","number":12,"stepTitle":"Plan"}}"#
        let session = #"{"id":"agt_0123456789abcdef","inboxKey":"020261220T100100.000000000Z agt_0123456789abcdef","needsYou":true}"#
        let rows = try JSONDecoder().decode([AgentSession].self, from: Data("[\(entry),\(session)]".utf8))

        XCTAssertEqual(rows.needsYouCount, 2)
        XCTAssertEqual(rows.needsYouCountOwn, 1)
        XCTAssertEqual(rows[0].home, "factory")
        XCTAssertEqual(rows[0].card, SessionCard(board: "bd_1", id: "fc_0123456789abcdef", number: 12, stepTitle: "Plan"))
        XCTAssertNil(rows[1].home)
    }
}
