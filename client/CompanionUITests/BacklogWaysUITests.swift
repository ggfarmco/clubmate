import XCTest

@MainActor
final class BacklogWaysUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()
    private static let pairLink = "clubmate://pair?v=1&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000"

    override func setUp() {
        continueAfterFailure = false
    }

    func testDiscussFirstOpensTheChatAndTheTaskShowsIt() {
        let app = launch("backlog/2117")
        XCTAssertTrue(app.buttons["way.start"].waitForExistence(timeout: 30))
        XCTAssertTrue(app.buttons["way.send"].exists)
        app.buttons["way.discuss"].tap()
        XCTAssertTrue(app.textFields["discussWords"].waitForExistence(timeout: 10) || app.textViews["discussWords"].exists)
        app.navigationBars.buttons["Discuss"].tap()
        XCTAssertTrue(app.staticTexts["I read the task. Which of the two cases do you want first?"].waitForExistence(timeout: 15))
        app.navigationBars.buttons.matching(NSPredicate(format: "label CONTAINS '2117'")).firstMatch.tap()
        XCTAssertTrue(app.buttons["way.open-discussion"].waitForExistence(timeout: 10))
        XCTAssertFalse(app.buttons["way.start"].exists)
    }

    func testSendAndReturn() {
        let app = launch("backlog/2117")
        XCTAssertTrue(app.buttons["way.send"].waitForExistence(timeout: 30))
        app.buttons["way.send"].tap()
        XCTAssertTrue(app.navigationBars.buttons["Send"].waitForExistence(timeout: 10))
        app.navigationBars.buttons["Send"].tap()
        let back = app.buttons["way.return"]
        XCTAssertTrue(back.waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["way.open-card"].exists)
        back.tap()
        app.alerts.buttons["Stop and return"].tap()
        XCTAssertTrue(app.buttons["way.start"].waitForExistence(timeout: 10))
    }

    func testNoBoardMeansNoWordAboutBoards() {
        let app = launch("backlog/2117", ["-waysNoBoards", "YES"])
        XCTAssertTrue(app.buttons["way.discuss"].waitForExistence(timeout: 30))
        XCTAssertFalse(app.buttons["way.send"].exists)
    }

    func testTheAgreementOffersWhatIsNextInTheChat() {
        let app = launch("agents/agt_00000000000000e2")
        XCTAssertTrue(app.staticTexts["#2119 is updated"].waitForExistence(timeout: 30))
        XCTAssertTrue(app.buttons["way.send"].exists)
        XCTAssertTrue(app.buttons["way.keep"].exists)
        app.buttons["way.work-here"].tap()
        XCTAssertTrue(app.staticTexts["#2119 is updated"].waitForNonExistence(timeout: 10))
    }

    func testTypingFoldsTheWaysAndLeavesRoomForTheComposer() throws {
        XCUIDevice.shared.orientation = .landscapeLeft
        defer { XCUIDevice.shared.orientation = .portrait }
        let app = launch("agents/agt_00000000000000e2")
        XCTAssertTrue(app.buttons["way.work-here"].waitForExistence(timeout: 30))
        let field = app.textViews["composer"]
        field.tap()
        let keyboard = app.keyboards.firstMatch
        guard keyboard.waitForExistence(timeout: 5), keyboard.frame.height > 150 else { throw XCTSkip("a hardware keyboard is connected") }
        XCTAssertTrue(app.buttons["way.work-here"].waitForNonExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["#2119 is updated"].exists)
        XCTAssertLessThanOrEqual(field.frame.maxY, keyboard.frame.minY)
    }

    private func launch(_ target: String, _ extra: [String] = []) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-autoConfirmPairing", "YES", "-pair", Self.pairLink, "-ways", "YES", "-open", target] + extra
        app.launch()
        return app
    }
}
