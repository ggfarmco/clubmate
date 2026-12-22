import Foundation
import XCTest

import ClubmateKit

final class SettingsPageTests: XCTestCase {
    func testOldArgumentsAndLinksLandOnAPage() {
        let expected: [String: SettingsRequest] = [
            "this-mac": SettingsRequest(.thisMac), "general": SettingsRequest(.text), "shortcuts": SettingsRequest(.shortcuts),
            "agents": SettingsRequest(.agents), "voice": SettingsRequest(.voice), "awake": SettingsRequest(.awake),
            "remote": SettingsRequest(.phone), "devices": SettingsRequest(.phone),
            "terminals": SettingsRequest(.code), "editor-nvim": SettingsRequest(.code), "editor-vscode": SettingsRequest(.plugins, anchor: "plugins/editor-vscode"),
            "secrets": SettingsRequest(.secrets), "docs": SettingsRequest(.plugins, anchor: "plugins/docs"),
        ]
        for (argument, request) in expected {
            XCTAssertEqual(SettingsRequest(argument: argument), request, argument)
        }
    }

    func testSecretsHasARowOnlyWithItsPlugin() {
        XCTAssertFalse(SettingsPage.shown(installed: ["agents"]).contains(.secrets))
        XCTAssertEqual(SettingsPage.shown(installed: ["agents", "secrets"]), SettingsPage.topics)
    }
}
