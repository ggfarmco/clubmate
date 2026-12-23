import XCTest

final class CaptureTests: E2ETestCase {
    func testAThoughtForAPluginThatIsOffComesBackWithTheReasonAndGoesOutLater() throws {
        let app = try launch(open: "tab:backlog")
        XCTAssertTrue(online(app, timeout: 30))
        app.buttons["New Task"].firstMatch.tap()
        let field = app.textViews["capture.text"]
        XCTAssertTrue(field.waitForExistence(timeout: 10))
        field.typeText("E2E thought")
        try mac.setRemote(false)
        defer { try? mac.setRemote(true) }
        XCTAssertTrue(wait(for: app.buttons["capture.row.task"], "label CONTAINS 'Goes out when'", timeout: 30))
        app.buttons["capture.send"].tap()
        try setBacklog(false)
        defer { try? setBacklog(true) }

        try mac.setRemote(true)

        let trouble = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS 'Not sent: Backlog is off or not running'")).firstMatch
        XCTAssertTrue(trouble.waitForExistence(timeout: 60))
        XCTAssertEqual(field.value as? String, "E2E thought")
        screenshot(app, "backlog-off")
        try setBacklog(true)
        XCTAssertTrue(app.buttons["capture.row.task"].wait(for: \.isEnabled, toEqual: true, timeout: 15))
        app.buttons["capture.row.task"].tap()
        app.buttons["capture.send"].tap()
        eventually("the task in the backlog") { try mac.tasks(titled: "E2E thought") == 1 }
    }

    private func setBacklog(_ enabled: Bool) throws {
        _ = try mac.rpc("plugin.set-enabled", ["id": "backlog", "enabled": enabled])
    }
}
