import XCTest

final class ConnectionTests: E2ETestCase {

    func testARevokedMacPairedAgainGetsItsTabsBack() throws {
        var app = try launch(open: "agents")
        let more = app.tabBars.buttons["More"]
        XCTAssertTrue(more.waitForExistence(timeout: 20))
        try mac.revokeDevices()
        XCTAssertTrue(wait(for: more, "exists == false", timeout: 30))
        app.terminate()
        app = try launch(open: "agents")
        XCTAssertTrue(app.tabBars.buttons["More"].waitForExistence(timeout: 20))
    }
}
