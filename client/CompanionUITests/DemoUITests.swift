import XCTest

@MainActor
final class DemoUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()

    override func setUp() {
        continueAfterFailure = false
    }

    func testTryDemoShowsAgentsAndBacklogThenExitsToPairing() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-fresh", "YES"]
        app.launch()
        let tryDemo = app.buttons["demo.try"]
        XCTAssertTrue(tryDemo.waitForExistence(timeout: 10))
        tryDemo.tap()

        XCTAssertTrue(app.otherElements["demo.banner"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["Explain the checkout flow"].waitForExistence(timeout: 10))
        app.tabBars.buttons["Backlog"].tap()
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Retry the charge step on 502")).firstMatch.waitForExistence(timeout: 10))

        app.buttons["demo.exit"].tap()
        XCTAssertTrue(app.buttons["Scan code"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["demo.try"].exists)
        XCTAssertFalse(app.otherElements["demo.banner"].exists)
    }
}
