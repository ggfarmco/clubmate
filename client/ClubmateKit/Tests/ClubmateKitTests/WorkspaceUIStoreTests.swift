import XCTest

import ClubmateKit

final class WorkspaceUIStoreTests: XCTestCase {
    func testReviewLayoutGoesInlineBelow900() {
        XCTAssertEqual([899, 900, 0].map(CodeSection.reviewLayout), ["inline", "split", "split"])
    }
}
