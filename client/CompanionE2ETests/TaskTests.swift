import XCTest

final class TaskTests: E2ETestCase {
    private func owner(_ title: String) throws -> String {
        let session = try mac.newSession(title)
        eventually("the owner's turn to end") { try status(session) == "done" }
        return session
    }

    private func askToConnect(_ owner: String, _ path: String) throws {
        _ = try mac.run("agents.connect-repo", ["repos": [["path": path, "reason": "the shared code lives there", "landsBy": "merge", "source": "its CLAUDE.md"]]], caller: owner, agent: true)
        eventually("the connect request on the Mac") { !(try requests(owner)).isEmpty }
    }

    private func requests(_ session: String) throws -> [String] {
        try mac.session(session)?["requests"] as? [String] ?? []
    }

    private func connectButton(_ app: XCUIApplication) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Connect'")).firstMatch
    }

    func testAConnectQueuedWhileTheMacIsAwayGoesThroughOnce() throws {
        let owner = try owner("E2E task offline")
        let lib = try mac.repo("offline-lib")
        try askToConnect(owner, lib)
        let app = try launch(open: "agents/\(owner)")
        let connect = connectButton(app)
        XCTAssertTrue(connect.waitForExistence(timeout: 15))
        XCTAssertTrue(wait(for: connect, "isEnabled == true"))
        try mac.setRemote(false)
        defer { try? mac.setRemote(true) }
        XCTAssertTrue(text(app, containing: "offline").waitForExistence(timeout: 30) || text(app, containing: "Offline").exists)
        XCTAssertTrue(wait(for: connect, "isEnabled == true"))
        connect.tap()
        let queued = text(app, containing: "queued")
        XCTAssertTrue(queued.waitForExistence(timeout: 10) || text(app, containing: "Queued").exists)
        screenshot(app, "queued-connect")
        XCTAssertFalse(try mac.folders().contains(lib))
        try mac.setRemote(true)
        eventually("the queued connect to go through", timeout: 60) { try mac.folders().contains(lib) }
        eventually("the request to be answered") { try requests(owner).isEmpty }
        XCTAssertTrue(wait(for: queued, "exists == false", timeout: 20))
        XCTAssertEqual(try mac.folders().filter { $0 == lib }.count, 1)
    }
}
