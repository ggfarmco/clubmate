import Foundation
import XCTest

import ClubmateKit

final class SettingsPageTests: XCTestCase {
    func testSettingsPageArgument() {
        XCTAssertEqual(SettingsPage(argument: "this-mac"), .thisMac)
        XCTAssertEqual(SettingsPage(argument: "general"), .general)
        XCTAssertEqual(SettingsPage(argument: "shortcuts"), .shortcuts)
        XCTAssertEqual(SettingsPage(argument: "remote"), .plugin("remote"))
        XCTAssertEqual(SettingsPage(argument: "devices"), .plugin("remote"))
        XCTAssertEqual(SettingsPage(argument: "voice"), .plugin("voice"))
        XCTAssertEqual(SettingsPage.slot(plugin: "voice"), "voice.settings")
    }
}
