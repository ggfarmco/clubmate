import XCTest

final class TimesTests: E2ETestCase {
    func testTheLongestCallOfASessionOpensTheChatAtThatCall() throws {
        let session = try mac.newSession("E2E times")
        eventually("the turn to end") { try status(session) == "done" }
        let app = try launch(open: "agents/\(session)")
        XCTAssertTrue(app.staticTexts["Line 40 of the report."].waitForExistence(timeout: 15))
        let call = step(app, "go test ./...")
        XCTAssertFalse(call.exists && call.isHittable, "the call must start off screen, else the jump proves nothing")
        app.navigationBars.buttons["More"].firstMatch.tap()
        app.buttons["session.times"].tap()
        let longest = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@ AND label CONTAINS %@", "sdui.table.link.", "Longest")).firstMatch
        XCTAssertTrue(longest.waitForExistence(timeout: 15))
        screenshot(app, "times-session")
        longest.tap()
        XCTAssertTrue(wait(for: call, "exists == true AND isHittable == true", timeout: 15))
        screenshot(app, "times-chat-at-call")
    }
}
