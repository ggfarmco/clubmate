import XCTest

final class SecretsTests: E2ETestCase {

    func testAPrintedValueReachesThePhoneAsItsName() throws {
        _ = try mac.run("secrets.set", ["name": "E2E_TOKEN", "kind": "env", "value": "e2e-dummy-9f3kQ7zLw2Xp", "allWorkspaces": true])
        let session = try mac.newSession("E2E secret")
        let app = try launch(open: "agents/\(session)")
        XCTAssertTrue(text(app, containing: "It printed ‹E2E_TOKEN› and stopped.").waitForExistence(timeout: 20))
        let shown = app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'e2e-dummy' OR label CONTAINS '3kQ7zLw2Xp'"))
        XCTAssertEqual(shown.count, 0)
        step(app, "Print the token").tap()
        XCTAssertTrue(text(app, containing: "token=‹E2E_TOKEN›").waitForExistence(timeout: 10))
        XCTAssertEqual(shown.count, 0)
        screenshot(app, "masked-value")
    }

    func testASignatureIsReadInFullAnsweredAndListed() throws {
        _ = try mac.run("secrets.set", ["name": "E2E_BOT", "kind": "signer", "from": "new", "algorithm": "secp256k1", "allWorkspaces": true])
        let session = try mac.newSession("E2E sign")
        let app = try launch(open: "agents/\(session)")
        let decision = text(app, containing: "Base · 0.2 ETH → 0x000000000000000000000000000000000000dEaD")
        XCTAssertTrue(decision.waitForExistence(timeout: 20))
        XCTAssertLessThanOrEqual(decision.frame.maxX, app.frame.maxX, "the recipient runs out of the card")
        screenshot(app, "sign-card")
        app.buttons.matching(NSPredicate(format: "label CONTAINS 'Show all'")).firstMatch.tap()
        XCTAssertTrue(text(app, containing: "Network fee").waitForExistence(timeout: 5))
        screenshot(app, "sign-card-whole")
        app.buttons["Done"].tap()
        let allow = app.buttons["Allow once"].firstMatch
        XCTAssertTrue(allow.waitForExistence(timeout: 5))
        allow.tap()
        eventually("the signature") { try status(session) == "done" }
        app.terminate()
        let listed = try launch(open: "agents")
        XCTAssertTrue(listed.buttons["More"].firstMatch.waitForExistence(timeout: 20))
        listed.buttons["More"].firstMatch.tap()
        listed.staticTexts["Secrets audit"].firstMatch.tap()
        let record = text(listed, containing: "E2E_BOT")
        XCTAssertTrue(record.waitForExistence(timeout: 20))
        screenshot(listed, "audit")
        record.tap()
        XCTAssertTrue(text(listed, containing: "0.2 ETH").waitForExistence(timeout: 10))
        screenshot(listed, "record")
    }
}
