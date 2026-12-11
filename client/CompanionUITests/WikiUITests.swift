import XCTest

@MainActor
final class WikiUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()
    private static let pairLink = "clubmate://pair?v=1&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000"

    override func setUp() {
        continueAfterFailure = false
    }

    func testATapBelowTheTreeDropsTheSearchKeyboard() {
        let app = launch(["-wiki", "YES"])
        let tab = app.tabBars.firstMatch.buttons["Wiki"]
        XCTAssertTrue(tab.waitForExistence(timeout: 10))
        tab.tap()
        let field = app.searchFields["Search wiki"]
        XCTAssertTrue(field.waitForExistence(timeout: 10))
        let keyboard = app.keyboards.firstMatch
        field.tap()
        XCTAssertTrue(keyboard.waitForExistence(timeout: 5))
        field.tap()
        XCTAssertFalse(wait { !keyboard.exists })
        for _ in 0..<3 {
            field.tap()
            field.typeText("ch")
            XCTAssertTrue(keyboard.waitForExistence(timeout: 5))
            app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: keyboard.frame.midX, dy: keyboard.frame.minY - 80)).tap()
            XCTAssertTrue(wait { !keyboard.exists })
        }
    }

    private func openCheckoutFlow() -> XCUIApplication {
        let app = launch(["-wiki", "YES"])
        let tab = app.tabBars.firstMatch.buttons["Wiki"]
        XCTAssertTrue(tab.waitForExistence(timeout: 10))
        tab.tap()
        let row = app.buttons["Checkout flow"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 10))
        row.tap()
        XCTAssertTrue(app.navigationBars["Checkout flow"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.webViews.staticTexts["Checkout flow part 1 explains one step of the shop in detail."].waitForExistence(timeout: 10))
        return app
    }

    private func drag(_ app: XCUIApplication, by points: CGFloat) {
        let start = app.webViews.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.6))
        start.press(forDuration: 0.1, thenDragTo: start.withOffset(CGVector(dx: 0, dy: points)), withVelocity: .slow, thenHoldForDuration: 0.3)
    }

    private func color(at point: CGPoint, in shot: XCUIScreenshot) -> [UInt8] {
        guard let image = shot.image.cgImage else { return [] }
        let scale = CGFloat(image.width) / shot.image.size.width
        var pixel = [UInt8](repeating: 0, count: 4)
        let context = CGContext(data: &pixel, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4, space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
        context?.draw(image, in: CGRect(x: -point.x * scale, y: point.y * scale - CGFloat(image.height) + 1, width: CGFloat(image.width), height: CGFloat(image.height)))
        return Array(pixel.prefix(3))
    }

    private func wait(_ condition: @escaping () -> Bool) -> Bool {
        let met = NSPredicate { _, _ in condition() }
        return XCTWaiter().wait(for: [XCTNSPredicateExpectation(predicate: met, object: nil)], timeout: 5) == .completed
    }

    private func launch(_ extra: [String]) -> XCUIApplication {
        launch(extra, open: "tab:agents")
    }

    private func launch(_ extra: [String], open target: String) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-autoConfirmPairing", "YES", "-pair", Self.pairLink, "-open", target] + extra
        app.launch()
        return app
    }
}
