import Foundation
import XCTest

import ClubmateKit

@MainActor
final class LaunchCacheTests: XCTestCase {
    private var url: URL!

    override func setUp() {
        url = FileManager.default.temporaryDirectory.appending(path: "launch-\(UUID().uuidString).json")
    }

    override func tearDown() {
        try? FileManager.default.removeItem(at: url)
    }

    func testNewAppVersionDropsTheCache() {
        let cache = LaunchCache(url: url, version: "1.0")
        cache.recentCount = 2
        cache.update("ws") { $0.selected = "agents" }
        cache.flush()
        let upgraded = LaunchCache(url: url, version: "1.1")
        XCTAssertNil(upgraded.record("ws"))
        XCTAssertEqual(upgraded.recentCount, 0)
    }
}

@MainActor
final class StartupWatchTests: XCTestCase {
}
