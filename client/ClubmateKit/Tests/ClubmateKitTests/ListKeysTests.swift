import XCTest

import ClubmateKit

final class ListKeysTests: XCTestCase {
    func testFieldKeys() {
        let cases: [(UInt16, ListKeyAction)] = [
            (38, .move(1)), (45, .move(1)), (40, .move(-1)), (35, .move(-1)), (37, .open),
        ]
        for (keyCode, action) in cases {
            XCTAssertEqual(ListKeys.action(keyCode: keyCode, control: true, command: false, option: false), action, "\(keyCode)")
        }
        XCTAssertNil(ListKeys.action(keyCode: 38, control: false, command: false, option: false))
        XCTAssertNil(ListKeys.action(keyCode: 4, control: true, command: false, option: false))
        XCTAssertNil(ListKeys.action(keyCode: 38, control: true, command: true, option: false))
    }
}
