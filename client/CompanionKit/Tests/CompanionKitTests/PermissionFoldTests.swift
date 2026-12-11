import Foundation
import XCTest

import CompanionKit

final class PermissionFoldTests: XCTestCase {

    func testPermissionFoldNeverWhileComposerFocused() {
        var fold = PermissionFold()
        fold.handle(.liveEnd(below: 500))
        fold.handle(.composerFocused(true))
        XCTAssertFalse(fold.folded)
        fold.handle(.liveEnd(below: 500))
        XCTAssertFalse(fold.folded)
        fold.handle(.composerFocused(false))
        fold.handle(.liveEnd(below: 500))
        XCTAssertTrue(fold.folded)
    }
}
