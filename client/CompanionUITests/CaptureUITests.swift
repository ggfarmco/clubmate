import XCTest

@MainActor
final class CaptureUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()
    private static let pairLink = "clubmate://pair?v=1&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000"

    override func setUp() {
        continueAfterFailure = false
    }

    func testThoughtsGoOutOneAfterAnotherAndOneOpens() {
        let app = launch("tab:agents")
        app.buttons["New Session"].firstMatch.tap()
        let text = app.textViews["capture.text"]
        XCTAssertTrue(text.waitForExistence(timeout: 10))
        text.typeText("Why do cards 12 and 13 wait so long?")
        XCTAssertTrue(app.buttons["capture.row.session"].wait(for: \.isSelected, toEqual: true, timeout: 5))
        app.buttons["capture.send"].tap()
        text.typeText("Check the question block on the iPad")
        app.buttons["capture.row.task"].tap()
        app.buttons["capture.send"].tap()
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label MATCHES '#[0-9]+ Check the question block on the iPad'")).firstMatch.waitForExistence(timeout: 10))
        XCTAssertEqual(text.value as? String ?? "", "")
        let opens = app.buttons.matching(NSPredicate(format: "label == 'Open'"))
        XCTAssertTrue(opens.element(boundBy: 1).waitForExistence(timeout: 10))
        opens.element(boundBy: 1).tap()
        XCTAssertTrue(text.waitForNonExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["Check the question block on the iPad"].firstMatch.waitForExistence(timeout: 10))
    }

    func testBacklogPicksTheTaskAndOptionsTakesTheKeptText() {
        let app = launch("tab:backlog")
        app.buttons["New Task"].firstMatch.tap()
        let text = app.textViews["capture.text"]
        XCTAssertTrue(text.waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["capture.row.task"].isSelected)
        text.typeText("Rename the export button")
        app.buttons["capture.close"].tap()
        XCTAssertTrue(text.waitForNonExistence(timeout: 5))
        app.buttons["New Task"].firstMatch.tap()
        XCTAssertTrue(text.waitForExistence(timeout: 5))
        XCTAssertEqual(text.value as? String, "Rename the export button")
        app.buttons["capture.options"].tap()
        XCTAssertTrue(app.navigationBars["New Task"].waitForExistence(timeout: 10))
        app.navigationBars["New Task"].buttons["Add"].tap()
        app.navigationBars.buttons.firstMatch.tap()
        app.buttons["New Task"].firstMatch.tap()
        XCTAssertTrue(text.waitForExistence(timeout: 10))
        XCTAssertEqual(text.value as? String ?? "", "")
    }

    func testTheRowsStayInReachOnALowScreen() throws {
        try XCTSkipIf(UIDevice.current.userInterfaceIdiom == .pad, "an iPad has no low screen")
        XCUIDevice.shared.orientation = .landscapeLeft
        defer { XCUIDevice.shared.orientation = .portrait }
        let app = launch("tab:agents")
        app.buttons["New Session"].firstMatch.tap()
        let text = app.textViews["capture.text"]
        XCTAssertTrue(text.waitForExistence(timeout: 10))
        text.typeText("Check the question block")
        for kind in ["task", "session", "card"] {
            let row = app.buttons["capture.row." + kind]
            XCTAssertTrue(row.isHittable, kind)
            row.tap()
            XCTAssertTrue(row.wait(for: \.isSelected, toEqual: true, timeout: 5), kind)
        }
        let keyboard = app.keyboards.firstMatch
        if keyboard.exists { XCTAssertLessThanOrEqual(app.buttons["capture.send"].frame.maxY, keyboard.frame.minY + 1) }
        XCTAssertGreaterThanOrEqual(text.frame.minY, app.navigationBars["New"].frame.maxY - 1)
        app.buttons["capture.send"].tap()
        app.buttons["capture.notes"].tap()
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label CONTAINS 'Check the question block'")).firstMatch.waitForExistence(timeout: 5))
    }

    func testLettingTheMicGoInsertsAndSendsNothing() {
        let app = launch("tab:agents")
        app.buttons["New Session"].firstMatch.tap()
        let text = app.textViews["capture.text"]
        XCTAssertTrue(text.waitForExistence(timeout: 10))
        app.buttons["capture.mic"].press(forDuration: 2)
        XCTAssertTrue(app.buttons["capture.cancelDictation"].waitForNonExistence(timeout: 10))
        XCTAssertNotEqual(text.value as? String ?? "", "")
        XCTAssertTrue(app.buttons["capture.send"].isEnabled)
    }

    private func launch(_ target: String) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-autoConfirmPairing", "YES", "-pair", Self.pairLink, "-captureFixture", "YES", "-open", target]
        app.launch()
        XCTAssertTrue(app.buttons[target == "tab:agents" ? "New Session" : "New Task"].firstMatch.waitForExistence(timeout: 30))
        return app
    }
}
