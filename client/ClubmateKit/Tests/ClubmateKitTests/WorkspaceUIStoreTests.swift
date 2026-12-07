import XCTest

@testable import ClubmateKit

final class WorkspaceUIStoreTests: XCTestCase {
    func testReviewLayoutGoesInlineBelow900() {
        XCTAssertEqual([899, 900, 0].map(CodeSection.reviewLayout), ["inline", "split", "split"])
    }

    @MainActor
    func testAPageSlotKeepsTheWholePageIDAndASessionSlotDropsItsTail() {
        XCTAssertEqual(WorkspaceUIStore.activity(ofSlot: "agents.view/page/ask:agt_1/ask-2"), "agents:page/ask:agt_1/ask-2")
        XCTAssertEqual(WorkspaceUIStore.activity(ofSlot: "agents.view/session/agt_1/composer"), "agents:session/agt_1")
    }
}
