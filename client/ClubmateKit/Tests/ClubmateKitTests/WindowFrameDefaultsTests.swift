import Foundation
import XCTest

import ClubmateKit

@MainActor
final class WindowFrameDefaultsTests: XCTestCase {
    func testRemovesOldWindowGroupKeysAndKeepsTheCurrentOneAndOtherFrames() throws {
        let name = "WindowFrameDefaultsTests-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        addTeardownBlock { defaults.removePersistentDomain(forName: name) }
        let current = "NSWindow Frame SwiftUI.WindowGroup<SwiftUI.PresentedWindowContent<Swift.String, Clubmate.AppWindowRoot>>"
        let old = "NSWindow Frame SwiftUI.WindowGroup<SwiftUI.PresentedWindowContent<Swift.String, Clubmate.(unknown context at $1).EventBannerModifier>>-1-AppWindow-1"
        let kept = ["\(current)-1-AppWindow-1", "\(current)-1-AppWindow-2", "NSWindow Frame SUUpdateAlert2", "theme"]
        defaults.set("0 0 10 10", forKey: old)
        for key in kept { defaults.set("x", forKey: key) }

        WindowFrameDefaults.removeStale(applicationID: name, currentPrefix: current)

        XCTAssertNil(defaults.object(forKey: old))
        for key in kept { XCTAssertNotNil(defaults.object(forKey: key), key) }
    }
}
