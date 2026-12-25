import XCTest

@MainActor
final class FactoryUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()
    private static let pairLink = "clubmate://pair?v=1&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000"
    private static let entry = "fc_00000000000000c1"

    override func setUp() {
        continueAfterFailure = false
    }

    func testChangingARoleComesBackToTheTeam() {
        let app = launch("push:section/factory", ["-factory", "YES"])
        let board = app.staticTexts["Product board"]
        XCTAssertTrue(board.waitForExistence(timeout: 30))
        board.tap()
        let team = app.buttons["Team"]
        XCTAssertTrue(team.waitForExistence(timeout: 15))
        team.tap()
        let change = app.buttons["Change Developer"]
        XCTAssertTrue(change.waitForExistence(timeout: 15))
        change.tap()
        let apply = app.buttons["Apply changes"]
        XCTAssertTrue(apply.waitForExistence(timeout: 15))
        apply.tap()
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Dev-2'")).firstMatch.waitForExistence(timeout: 15))
        app.buttons["Workflow"].tap()
        XCTAssertTrue(app.staticTexts["Workflow page"].waitForExistence(timeout: 15))
        app.navigationBars.buttons.element(boundBy: 0).tap()
        XCTAssertTrue(app.staticTexts["Needs you"].waitForExistence(timeout: 15))
        XCTAssertFalse(change.exists)
        XCTAssertFalse(apply.exists)
    }

    func testASentAnswerGoesOnce() {
        let app = launch("more/factory/card:" + Self.entry, ["-factory", "YES", "-factorySimple", "YES"])
        let send = app.buttons["Send"].firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 30))
        XCTAssertFalse(send.isEnabled)
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'One shared'")).firstMatch.tap()
        send.doubleTap()
        if send.exists { send.tap() }
        XCTAssertTrue(app.staticTexts["Answers sent: 1"].waitForExistence(timeout: 10))
        XCTAssertFalse(app.staticTexts["Answers sent: 2"].waitForExistence(timeout: 3))
    }

    private func launch(_ target: String, _ extra: [String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-autoConfirmPairing", "YES", "-pair", Self.pairLink, "-open", target] + extra
        app.launch()
        return app
    }
}
