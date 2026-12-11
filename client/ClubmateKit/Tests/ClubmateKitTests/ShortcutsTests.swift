import Foundation
import XCTest

import ClubmateKit

final class ShortcutsTests: XCTestCase {
    func testEveryAppKeyIsInTheShortcutsDoc() throws {
        let repo = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let doc = try String(contentsOf: repo.appending(path: "docs/shortcuts.md"), encoding: .utf8).lowercased()
        for shortcut in AppShortcuts.groups.flatMap(\.shortcuts) {
            for label in shortcut.labels {
                XCTAssertTrue(doc.contains(label.lowercased()), "\(shortcut.id): \(label)")
            }
        }
    }
}
