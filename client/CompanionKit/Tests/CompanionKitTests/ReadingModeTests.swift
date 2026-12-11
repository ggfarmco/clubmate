import Foundation
import XCTest

import CompanionKit

final class ReadingModeTests: XCTestCase {
    private func scrolled(_ mode: inout ReadingMode, from start: Double, by steps: [Double]) {
        var offset = start
        for step in steps {
            offset += step
            mode.handle(.scrolled(offset: offset, delta: step))
        }
    }

    private func reading() -> ReadingMode {
        var mode = ReadingMode()
        scrolled(&mode, from: 160, by: [20, 20])
        return mode
    }

    func testReadingModeNeverUnderAccessibility() {
        for assistive in [ReadingMode.Assistive.voiceOver, .switchControl, .reduceMotion] {
            var mode = reading()
            mode.handle(.accessibility(assistive))
            XCTAssertFalse(mode.active)
            scrolled(&mode, from: 200, by: [50, 50])
            XCTAssertFalse(mode.active)
        }
    }
}
