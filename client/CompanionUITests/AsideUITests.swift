import XCTest

@MainActor
final class AsideUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()
    private static let pairLink = "clubmate://pair?v=1&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000"
    private static let parent = "agents/agt_0000000000000004"

    override func setUp() {
        continueAfterFailure = false
    }

    func testLongPressOnTapAnswerCardDoesNotAnswer() {
        let app = launch(["-asideFixture", "empty", "-questionSingle", "YES"])
        longPress(option("24 hours", in: app))
        XCTAssertTrue(app.buttons["Ask aside"].waitForExistence(timeout: 5))
        app.buttons["Ask aside"].tap()
        XCTAssertTrue(app.staticTexts["Aside · 24 hours"].waitForExistence(timeout: 10))
        app.swipeDown(velocity: .fast)
        XCTAssertTrue(app.otherElements["elicitation-card"].waitForExistence(timeout: 5))
        XCTAssertFalse(option("24 hours", in: app).isSelected)
    }

    func testCloseAsksWhenUnsent() {
        let app = launch(["-asideFixture", "YES"])
        openAside(app)
        app.buttons["aside.close"].tap()
        XCTAssertTrue(app.staticTexts["Close without sending?"].waitForExistence(timeout: 10))
        app.buttons["Close"].tap()
        XCTAssertTrue(app.otherElements["elicitation-card"].waitForExistence(timeout: 10))
        XCTAssertFalse(app.buttons["aside.expand"].exists)
    }

    private func launch(_ extra: [String], open target: String = parent) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-latency", "20", "-autoConfirmPairing", "YES", "-pair", Self.pairLink, "-open", target] + extra
        app.launch()
        return app
    }

    private func option(_ label: String, in app: XCUIApplication) -> XCUIElement {
        let element = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", label)).firstMatch
        XCTAssertTrue(element.waitForExistence(timeout: 10))
        return element
    }

    private func longPress(_ element: XCUIElement) {
        element.press(forDuration: 1.2)
    }

    private func openAside(_ app: XCUIApplication) {
        longPress(option("30 minutes", in: app))
        app.buttons["Open aside"].tap()
        XCTAssertTrue(app.buttons["aside.expand"].waitForExistence(timeout: 10))
        shot(app, "sheet")
    }

    private func assertFreshQuote(_ app: XCUIApplication) {
        let card = app.descendants(matching: .any)["aside.forked"].firstMatch
        XCTAssertTrue(card.waitForExistence(timeout: 10))
        XCTAssertFalse(app.staticTexts["No Messages Yet"].exists)
        XCTAssertTrue(card.label.contains("how long a hold lasts"), card.label)
        XCTAssertFalse(card.label.contains("`"), card.label)
        XCTAssertFalse(card.label.contains("**"), card.label)
    }

    private func shot(_ app: XCUIApplication, _ name: String) {
        let shot = XCTAttachment(screenshot: app.screenshot())
        shot.name = name
        shot.lifetime = .keepAlways
        add(shot)
        if let dir = ProcessInfo.processInfo.environment["ASIDE_SHOTS"] {
            try? app.screenshot().pngRepresentation.write(to: URL(filePath: dir).appending(path: name + ".png"))
        }
    }
}
