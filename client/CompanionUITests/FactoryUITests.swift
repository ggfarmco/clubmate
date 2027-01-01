import XCTest

@MainActor
final class FactoryUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()

    override func setUp() {
        continueAfterFailure = false
    }

    func testASentAnswerGoesOnce() {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-autoConfirmPairing", "YES", "-pair", "mac-mock", "-factory", "YES", "-factorySimple", "YES",
                               "-notify", "prj_00000000000000f1", "-notifyPlace", "factory.card?card=fc_00000000000000c1"]
        app.launch()
        let send = app.buttons["Send"].firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 30))
        XCTAssertFalse(send.isEnabled)
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'One shared'")).firstMatch.tap()
        send.doubleTap()
        if send.exists { send.tap() }
        XCTAssertTrue(app.staticTexts["Answers sent: 1"].waitForExistence(timeout: 10))
        XCTAssertFalse(app.staticTexts["Answers sent: 2"].waitForExistence(timeout: 3))
    }
}
