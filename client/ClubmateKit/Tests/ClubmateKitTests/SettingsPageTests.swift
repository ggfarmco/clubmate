import Foundation
import XCTest

import ClubmateKit

final class SettingsPageTests: XCTestCase {
    func testOldArgumentsAndLinksLandOnAPage() {
        let expected: [String: SettingsRequest] = [
            "this-mac": SettingsRequest(.thisMac), "general": SettingsRequest(.text), "shortcuts": SettingsRequest(.shortcuts),
            "agents": SettingsRequest(.agents), "voice": SettingsRequest(.voice), "awake": SettingsRequest(.awake),
            "remote": SettingsRequest(.phone), "devices": SettingsRequest(.phone),
            "terminals": SettingsRequest(.code), "editor-nvim": SettingsRequest(.code),
            "secrets": SettingsRequest(.secrets), "privacy": SettingsRequest(.privacy), "metrics": SettingsRequest(.privacy), "docs": SettingsRequest(.plugins, anchor: "plugins/docs"),
        ]
        for (argument, request) in expected {
            XCTAssertEqual(SettingsRequest(argument: argument), request, argument)
        }
    }

    func testSecretsAndPrivacyHaveARowOnlyWithTheirPlugin() {
        XCTAssertEqual(SettingsPage.shown(installed: ["agents"]), SettingsPage.topics.filter { $0 != .secrets && $0 != .privacy })
        XCTAssertEqual(SettingsPage.shown(installed: ["metrics", "secrets"]), SettingsPage.topics)
        XCTAssertEqual(SettingsPage.topics.suffix(3), [.secrets, .privacy, .shortcuts])
    }
}
