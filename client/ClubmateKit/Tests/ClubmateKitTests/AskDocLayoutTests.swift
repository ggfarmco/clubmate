import XCTest

@testable import ClubmateKit

final class AskDocLayoutTests: XCTestCase {
    func testPageKeepsBareKeysAndItsOwnCommandKeys() {
        for code: UInt16 in [45, 38, 40, 18, 29, 31, 8, 0, 53] {
            XCTAssertFalse(AskDocKeys.host(keyCode: code, command: false, control: false, option: false, shift: false))
        }
        XCTAssertFalse(AskDocKeys.host(keyCode: 36, command: true, control: false, option: false, shift: false))
        XCTAssertFalse(AskDocKeys.host(keyCode: 42, command: true, control: false, option: false, shift: false))
        XCTAssertTrue(AskDocKeys.host(keyCode: 33, command: true, control: false, option: false, shift: false))
        XCTAssertTrue(AskDocKeys.host(keyCode: 12, command: false, control: false, option: true, shift: false))
        XCTAssertTrue(AskDocKeys.host(keyCode: 36, command: true, control: false, option: false, shift: true))
    }
}
