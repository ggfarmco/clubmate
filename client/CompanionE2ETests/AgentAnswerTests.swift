import XCTest

final class AgentAnswerTests: E2ETestCase {
    func testInstantAnswersWaitForConnection() throws {
        try mac.setRemote(true)
        addTeardownBlock { [mac] in try mac?.setRemote(true) }
        let session = try mac.newSession("E2E push")
        let app = try launch(open: "push:session/" + session)
        let yes = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Yes, Ship now'")).firstMatch
        let no = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'No, Wait'")).firstMatch
        XCTAssertTrue(yes.waitForExistence(timeout: 20))
        try mac.setRemote(false)
        XCTAssertTrue(text(app, containing: "Connect to send answers").waitForExistence(timeout: 30))
        XCTAssertFalse(yes.isEnabled)
        XCTAssertFalse(no.isEnabled)
        yes.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).tap()
        XCTAssertFalse(app.alerts.firstMatch.exists)
        XCTAssertFalse(yes.isSelected)
        screenshot(app, "offline")
        try mac.setRemote(true)
        XCTAssertTrue(wait(for: yes, "isEnabled == true", timeout: 40))
        yes.tap()
        XCTAssertTrue(text(app, containing: "Shipped.").waitForExistence(timeout: 20))
    }

    func testCancelledAnswerStaysWithItsQuestion() throws {
        try mac.setRemote(true)
        let session = try mac.newSession("E2E number")
        let app = try launch(open: "push:session/" + session)
        let number = app.textFields.matching(NSPredicate(format: "placeholderValue == 'Between 1 and 16'")).firstMatch
        XCTAssertTrue(number.waitForExistence(timeout: 20))
        number.tap()
        app.typeText("11")
        _ = try mac.run("agents.cancel", ["session": session])
        let draft = text(app, containing: "Draft on this device\n11")
        XCTAssertTrue(draft.waitForExistence(timeout: 20))
        _ = try mac.run("agents.prompt", ["session": session, "text": "E2E number"])
        XCTAssertTrue(number.waitForExistence(timeout: 20))
        XCTAssertNotEqual(number.value as? String, "11")
        XCTAssertTrue(draft.exists)
        screenshot(app, "repeated")
    }
}
