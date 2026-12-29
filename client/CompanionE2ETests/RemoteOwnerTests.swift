import XCTest

/// A real sign-in of a phone that holds the only screen of the computer: no Mac app is open.
final class RemoteOwnerTests: E2ETestCase {
    override func setUp() async throws {
        try await super.setUp()
        try mac.setRemote(true)
        try mac.revokeDevices()
    }

    func testTheOwnerSignsInAnswersACommandAndLosesAccess() throws {
        let app = try launch(open: "agents")
        XCTAssertTrue(online(app, timeout: 30))
        XCTAssertEqual(try mac.devices().count, 1)

        let question = app.staticTexts["approval.question"]
        for (answer, isAllowed) in [("approval.allow", true), ("approval.deny", false)] {
            let reply = ask()
            XCTAssertTrue(question.waitForExistence(timeout: 15))
            screenshot(app, answer)
            if isAllowed { lookAtControlCenter(app) }
            app.buttons[answer].tap()
            wait(for: [reply.done], timeout: 15)
            XCTAssertEqual(reply.error.contains("not a page"), isAllowed, reply.error)
            XCTAssertTrue(question.waitForNonExistence(timeout: 5))
        }

        // Nobody can answer on a phone that is put away.
        XCUIDevice.shared.press(.home)
        RunLoop.current.run(until: .now.addingTimeInterval(2))
        let refused = ask()
        wait(for: [refused.done], timeout: 15)
        XCTAssertFalse(refused.error.isEmpty || refused.error.contains("not a page"), refused.error)
        app.activate()
        XCTAssertTrue(online(app, timeout: 20))
        XCTAssertFalse(question.exists)

        screenshot(app, "back in front")
        try mac.revokeDevices()
        XCTAssertTrue(app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS[c] 'access revoked'")).firstMatch.waitForExistence(timeout: 20))
        screenshot(app, "revoked")
    }

    /// The app stays on the screen below it, so the question stays too.
    private func lookAtControlCenter(_ app: XCUIApplication) {
        let screen = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        screen.coordinate(withNormalizedOffset: CGVector(dx: 0.95, dy: 0.005)).press(forDuration: 0.1, thenDragTo: screen.coordinate(withNormalizedOffset: CGVector(dx: 0.95, dy: 0.6)))
        RunLoop.current.run(until: .now.addingTimeInterval(2))
        screenshot(app, "control center")
        screen.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.97)).tap()
        RunLoop.current.run(until: .now.addingTimeInterval(2))
        XCTAssertTrue(app.buttons["approval.allow"].isHittable)
    }

    private final class Reply: @unchecked Sendable {
        let done = XCTestExpectation(description: "the command ended")
        var error = ""
    }

    private func ask() -> Reply {
        let reply = Reply()
        Thread.detachNewThread { [mac] in
            do { _ = try mac!.run("wiki.delete", ["page": "not-there"], agent: true) } catch { reply.error = "\(error)" }
            reply.done.fulfill()
        }
        return reply
    }
}
