import XCTest

import ClubmateKit

final class RowFitTests: XCTestCase {
    func testChipFoldsBeforeTheTitleOfARowWithoutDetailIsCut() {
        XCTAssertFalse(RowFit.badgesFit(available: 240, label: 110, badges: 140, detail: nil, gap: 8, keptLabel: 80, keptDetail: 60))
        XCTAssertTrue(RowFit.badgesFit(available: 280, label: 110, badges: 140, detail: nil, gap: 8, keptLabel: 80, keptDetail: 60))
    }
}
