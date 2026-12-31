import XCTest

final class RelayPathTests: E2ETestCase {
    override func setUp() async throws {
        try await super.setUp()
        try mac.setRemote(true)
        try mac.setTunnel(true)
        eventually("the Mac's stream to the relay") { try mac.tunnel()["connected"] as? Bool == true }
        try mac.revokeDevices()
        try mac.clearRelayLog()
        addTeardownBlock { [mac] in
            try? mac?.releaseRelayStreams()
            try? mac?.setTunnel(false)
            try? mac?.revokeDevices()
        }
    }

    func testAPhonePairedWithoutHostsSendsAPromptAndGetsTheReplyOverTheRelay() throws {
        let app = try launchOverRelay(open: "agents")
        XCTAssertTrue(online(app, timeout: 20))
        app.navigationBars.buttons["New Session"].tap()
        let composer = app.textViews["composer"]
        XCTAssertTrue(composer.waitForExistence(timeout: 10))
        XCTAssertTrue(wait(for: composer, "hasKeyboardFocus == true"))
        composer.typeText("E2E relay ping")
        let send = app.buttons["Send"]
        XCTAssertTrue(wait(for: send, "isEnabled == true"))
        send.tap()
        XCTAssertTrue(anywhere(app, containing: "Relay reply.").waitForExistence(timeout: 30))
        XCTAssertEqual(try mac.devices().first?["path"] as? String, "relay")
        eventually("one relay stream for this phone") { try mac.relayStreams() == 1 }
        let calls = try mac.relayLog()
        for path in ["/v1/d/open", "/v1/d/call", "/v1/d/stream"] {
            XCTAssertTrue(calls.contains { $0["path"] as? String == path && $0["status"] as? Int == 200 }, path)
        }
    }

    func testSwitchingTheMacToTailscaleLeavesOneStream() throws {
        let app = try launch(open: "mac")
        let picker = app.buttons["mac.path"]
        XCTAssertTrue(picker.waitForExistence(timeout: 20))
        for (choice, path, streams) in [("Relay", "relay", 1), ("Tailscale", "tailnet", 0), ("Auto", "tailnet", 0)] {
            picker.tap()
            app.buttons[choice].tap()
            XCTAssertTrue(wait(for: app.staticTexts["mac.path.value"], "label == '\(choice)'"))
            eventually("one stream on \(path)", timeout: 30) {
                let devices = try mac.devices()
                let open = try mac.relayStreams()
                return devices.count == 1 && devices.first?["path"] as? String == path && open == streams
            }
        }
    }

    private static func withoutHosts(_ link: String) -> String {
        guard var parts = URLComponents(string: link) else { return link }
        parts.queryItems = parts.queryItems?.filter { $0.name != "h" }
        return parts.string ?? link
    }

    private func launchOverRelay(open target: String) throws -> XCUIApplication {
        try launch(open: target, pairLink: Self.withoutHosts)
    }

    private func anywhere(_ app: XCUIApplication, containing label: String) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", label)).firstMatch
    }

}
