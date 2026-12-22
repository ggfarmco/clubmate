import Foundation
import XCTest

import ClubmateKit

@MainActor
final class AppSettingsTests: XCTestCase {
    func testAppSettingsDefaults() throws {
        let name = "AppSettingsTests-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        let settings = AppSettings(defaults: defaults)
        XCTAssertEqual(settings.sidebarSide, .left)
        XCTAssertEqual(settings.interfaceFontSize, 12)
        XCTAssertFalse(settings.ghosttyImportOffered)

        settings.sidebarSide = .right
        settings.interfaceFontSize = 14
        settings.ghosttyImportOffered = true
        let saved = AppSettings(defaults: defaults)
        XCTAssertEqual(saved.sidebarSide, .right)
        XCTAssertEqual(saved.interfaceFontSize, 14)
        XCTAssertTrue(saved.ghosttyImportOffered)

        defaults.set(15.0, forKey: "terminalFontSize")
        XCTAssertEqual(saved.takeLegacyTerminalFontSize(), 15)
        XCTAssertNil(saved.takeLegacyTerminalFontSize())
    }

    func testSlotKeyedPaneSizesBecomePluginKeyed() throws {
        let name = "AppSettingsTests-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        defaults.set(["backlog.main": 14.0, "backlog.sidebar": 13.0, "chat": 15.0], forKey: "paneFontSizes")
        let settings = AppSettings(defaults: defaults)
        XCTAssertEqual(settings.paneFontSize("backlog"), 14)
        XCTAssertEqual(settings.paneFontSize("chat"), 15)
        XCTAssertEqual(PaneFont.key(slot: "agents.main", composer: true), PaneFont.chat)
    }

    func testAPaneFontGoesBackToTheInterfaceFontAlone() throws {
        let name = "AppSettingsTests-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        let settings = AppSettings(defaults: defaults)
        settings.setPaneFontFamily("backlog", "Menlo")
        settings.setPaneFontFamily("wiki", "Menlo")

        settings.clearPaneFont("backlog")

        let saved = AppSettings(defaults: defaults)
        XCTAssertEqual(saved.paneFontKeys, ["wiki"])
        XCTAssertEqual(saved.paneFontFamily("backlog"), saved.interfaceFontFamily)
    }

    func testIgnoredSpellingIsLearnedAndSurvivesRestart() throws {
        let name = "AppSettingsTests-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        let settings = AppSettings(defaults: defaults)
        settings.spellingWords = SpellingWords.parse("Гейт, гейт; ворктри")
        let applied = Set(SpellingWords.kept(user: settings.spellingWords))

        settings.learnSpelling(SpellingWords.learned(ignored: Array(applied) + ["Кложура", "хуки"], applied: applied))

        let saved = AppSettings(defaults: defaults)
        XCTAssertEqual(saved.spellingWords, ["гейт", "ворктри", "кложура"])
        XCTAssertTrue(SpellingWords.kept(user: saved.spellingWords).contains("хуки"))
    }
}
