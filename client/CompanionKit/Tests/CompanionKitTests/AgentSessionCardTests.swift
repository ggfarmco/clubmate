import Foundation
import XCTest

import CompanionKit

final class AgentSessionCardTests: XCTestCase {
    private func decode(_ json: String) throws -> AgentSession {
        try JSONDecoder().decode(AgentSession.self, from: Data(json.utf8))
    }

    func testAnEntryRowDecodesAndShowsTheBoardThenWhatWaits() throws {
        let entry = try decode(##"{"id":"fc_0123456789abcdef","kind":"card","home":"factory","label":"Product","title":"#12 Add a login","needsYou":true,"inboxKey":"0x fc_0123456789abcdef","pendingSummary":{"kind":"question","text":"Answer on the Mac · Waits for your approval","at":"2026-12-20T10:00:00Z"},"card":{"board":"bd_1","id":"fc_0123456789abcdef","number":12}}"##)

        XCTAssertTrue(entry.isCardEntry)
        XCTAssertEqual(entry.label, "Product")
        XCTAssertEqual(entry.cardEntryLine, "Product · Waits for your approval")
        XCTAssertNil(entry.cardChip)
        XCTAssertTrue(CardEntry.matches(entry.id))
        XCTAssertEqual(CardEntry.page(of: entry.id), "card:fc_0123456789abcdef")
    }

    func testASettingsEntrySaysToAnswerOnTheMac() throws {
        let entry = try decode(#"{"id":"sec_0123456789abcdef","kind":"card","home":"secrets","label":"Secrets","settings":"secrets","title":"Nightly could not use GH_TOKEN","needsYou":true,"pendingSummary":{"kind":"question","text":"Answer on the Mac · It needs a grant for this job","at":"2026-12-21T10:00:00Z"}}"#)

        XCTAssertEqual(entry.cardEntryLine, "Answer on the Mac · It needs a grant for this job")
        XCTAssertFalse(CardEntry.matches(entry.id))
    }

    func testACardSessionRowCarriesTheChipAndIsNoEntry() throws {
        let numbered = try decode(#"{"id":"agt_0123456789abcdef","card":{"board":"bd_1","id":"fc_1","number":12,"stepTitle":"Develop"}}"#)
        let plain = try decode(#"{"id":"agt_0123456789abcdef","card":{"board":"bd_1","id":"fc_1","stepTitle":"Develop"}}"#)

        XCTAssertFalse(numbered.isCardEntry)
        XCTAssertNil(numbered.cardEntryLine)
        XCTAssertEqual(numbered.cardChip, "#12 · Develop step")
        XCTAssertEqual(plain.cardChip, "Develop step")
        XCTAssertEqual(try decode(##"{"id":"agt_0123456789abcdef","title":"#12 Add a login","card":{"board":"bd_1","id":"fc_1","number":12,"stepTitle":"Develop"}}"##).cardChip, "Develop step")
        XCTAssertEqual(try decode(##"{"id":"agt_0123456789abcdef","title":"#123 Add a login","card":{"board":"bd_1","id":"fc_1","number":12,"stepTitle":"Develop"}}"##).cardChip, "#12 · Develop step")
    }

    func testARowWithoutCardFieldsDecodesAsBefore() throws {
        let row = try decode(#"{"id":"agt_0123456789abcdef","title":"Fix the build","status":"running"}"#)

        XCTAssertNil(row.home)
        XCTAssertNil(row.card)
        XCTAssertNil(row.label)
        XCTAssertFalse(row.isCardEntry)
        XCTAssertNil(row.cardChip)
    }

    func testAPageLinkNamesItsPageOnlyInItsOwnSection() {
        XCTAssertEqual(PagePush.page(of: "factory:page/card:fc_1", section: "factory"), "card:fc_1")
        XCTAssertNil(PagePush.page(of: "agents:session/agt_1", section: "factory"))
        XCTAssertNil(PagePush.page(of: "factory:page/", section: "factory"))
        XCTAssertNil(PagePush.page(of: nil, section: "factory"))
        XCTAssertEqual(PagePush.section(ofSlot: "factory.main"), "factory")
    }

    func testTheAskingSessionSitsUnderItsEntryAndOutsideItsWorktreeGroup() throws {
        let entry = try decode(#"{"id":"fc_0123456789abcdef","kind":"card","home":"factory","needsYou":true,"inboxKey":"0 a fc_0123456789abcdef"}"#)
        let asking = try decode(#"{"id":"agt_0123456789abcdef","status":"waiting","needsYou":true,"rowUnder":"fc_0123456789abcdef","rowWord":"↑ asks","listGroupKey":"1 w","listGroupLabel":"w"}"#)

        let sections = AgentsTree.sections([entry, asking])

        XCTAssertEqual(sections.count, 1)
        XCTAssertEqual(sections[0].rows(expanded: [], folded: [], unfolded: []).map { [$0.session, String($0.item.depth)] }, [[entry.id, "0"], [asking.id, "1"]])
    }
}
