import Foundation
import XCTest

import ClubmateProtocol

@testable import ClubmateKit

@MainActor
final class BrowserProtocolTests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    func testDetectsBlockPages() {
        XCTAssertTrue(BlockDetector.blocked(status: 403, title: "Zugriff verweigert / Access denied", html: ""))
        XCTAssertTrue(BlockDetector.blocked(status: 403, title: "Just a moment...", html: "<div id=\"challenge-form\"></div>"))
        XCTAssertTrue(BlockDetector.blocked(status: 200, title: "x", html: "<iframe src=\"https://geo.captcha-delivery.com/…\">"))
        XCTAssertFalse(BlockDetector.blocked(status: 200, title: "Access denied", html: ""))
        XCTAssertFalse(BlockDetector.blocked(status: 200, title: "PKW-Suche bei mobile.de", html: "<main>Skoda Superb</main>"))
        XCTAssertFalse(BlockDetector.blocked(status: 404, title: "Not found", html: ""))
    }
}
