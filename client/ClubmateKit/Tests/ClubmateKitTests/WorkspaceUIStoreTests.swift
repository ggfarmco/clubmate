import XCTest

@testable import ClubmateKit

final class WorkspaceUIStoreTests: XCTestCase {

    @MainActor
    func testAPageSlotKeepsTheWholePageIDAndASessionSlotDropsItsTail() {
        XCTAssertEqual(WorkspaceUIStore.activity(ofSlot: "agents.view/page/ask:agt_1/ask-2"), "agents:page/ask:agt_1/ask-2")
        XCTAssertEqual(WorkspaceUIStore.activity(ofSlot: "agents.view/session/agt_1/composer"), "agents:session/agt_1")
    }
}
