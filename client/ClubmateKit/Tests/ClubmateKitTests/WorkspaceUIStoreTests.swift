import XCTest

@testable import ClubmateKit
import ClubmateProtocol

@MainActor
final class WorkspaceUIStoreTests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    func testAPageSlotKeepsTheWholePageIDAndASessionSlotDropsItsTail() {
        XCTAssertEqual(WorkspaceUIStore.activity(ofSlot: "agents.view/page/ask:agt_1/ask-2"), "agents:page/ask:agt_1/ask-2")
        XCTAssertEqual(WorkspaceUIStore.activity(ofSlot: "agents.view/session/agt_1/composer"), "agents:session/agt_1")
    }

}
