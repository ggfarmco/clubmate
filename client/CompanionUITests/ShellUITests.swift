import XCTest

@MainActor
final class ShellUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent().appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()
    private static let link = "clubmate://pair?v=1&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000"
    func testDemoFromWelcome() {
        let app = XCUIApplication()
        app.launchArguments = ["-fresh", "YES", "-fixtures", Self.fixtures]
        app.launch()
        let start = app.buttons["demo.try"]
        XCTAssertTrue(start.waitForExistence(timeout: 10))
        start.tap()
        let exit = app.buttons["demo.exit"]
        XCTAssertTrue(exit.waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["Refactor the cart total into its own function"].firstMatch.waitForExistence(timeout: 15))
        let shot = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        shot.lifetime = .keepAlways
        add(shot)
        if UIDevice.current.userInterfaceIdiom == .pad {
            app.staticTexts["Refactor the cart total into its own function"].firstMatch.tap()
            let reply = app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'computed inline'")).firstMatch
            XCTAssertTrue(reply.waitForExistence(timeout: 10))
        }
        let factory = app.buttons["Factory"].firstMatch
        XCTAssertTrue(factory.waitForExistence(timeout: 10))
        factory.tap()
        XCTAssertTrue(app.staticTexts["Product board"].firstMatch.waitForExistence(timeout: 10))
        app.staticTexts["Product board"].firstMatch.tap()
        let card = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS 'Add a login'")).firstMatch
        XCTAssertTrue(card.waitForExistence(timeout: 10))
        exit.tap()
        XCTAssertTrue(start.waitForExistence(timeout: 10))
    }

    #if DEBUG
    func testFactoryTracksFirstAndLastBoard() {
        let app = XCUIApplication()
        app.launchArguments = ["-fresh", "YES", "-fixtures", Self.fixtures, "-cycleBoards", "YES"]
        app.launch()
        let start = app.buttons["demo.try"]
        XCTAssertTrue(start.waitForExistence(timeout: 10))
        start.tap()
        let tab = app.buttons["Factory"].firstMatch
        XCTAssertTrue(tab.waitForExistence(timeout: 10))
        XCTAssertTrue(tab.waitForNonExistence(timeout: 10))
        XCTAssertTrue(tab.waitForExistence(timeout: 10))
    }

    func testGateInAnotherWorkspace() throws {
        try XCTSkipIf(UIDevice.current.userInterfaceIdiom == .pad)
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-autoConfirmPairing", "YES", "-pair", Self.link,
                               "-open", "tab:agents", "-workspace", "prj_00000000000000f2", "-landReview", "YES", "-gateTrust", "YES",
                               "-notify", "prj_00000000000000f1", "-notifyCold", "YES", "-notifyDelay", "2",
                               "-notifyPlace", "agents.gates.page?gate=gt_00000000000000d1"]
        app.launch()
        // The fixture only returns this slot for f1.
        let gate = app.staticTexts["Done · plans and specs"].firstMatch
        XCTAssertTrue(gate.waitForExistence(timeout: 15))
        app.buttons["back.chip"].firstMatch.tap()
        XCTAssertTrue(gate.waitForNonExistence(timeout: 5))
        let capsule = app.buttons["workspace.capsule"].firstMatch
        XCTAssertTrue(capsule.waitForExistence(timeout: 5))
        XCTAssertTrue(capsule.label.contains("clubmate"))
    }

    func testWikiChatFailedSendSurvivesRestart() throws {
        try XCTSkipUnless(UIDevice.current.userInterfaceIdiom == .pad)
        let app = XCUIApplication()
        let shared = ["-fixtures", Self.fixtures, "-wiki", "YES", "-restoreStacks", "YES", "-open", "tab:wiki", "-workspace", "prj_00000000000000f1",
                      "-notify", "prj_00000000000000f1", "-notifyPlace", "wiki.page?page=shop/README.md"]
        func open() {
            app.launch()
            let chat = app.buttons["wiki.chat"].firstMatch
            XCTAssertTrue(chat.waitForExistence(timeout: 15))
            chat.tap()
            let row = app.staticTexts["Rate-limit notifications"].firstMatch
            XCTAssertTrue(row.waitForExistence(timeout: 10))
            row.tap()
        }
        app.launchArguments = shared + ["-autoConfirmPairing", "YES", "-pair", Self.link, "-offline", "18"]
        open()
        let field = app.descendants(matching: .any)["chat.composer"].firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.tap()
        field.typeText("Keep this draft")
        let text = try XCTUnwrap(field.value as? String)
        XCTAssertTrue(text.contains("Keep this draft"))
        XCTAssertTrue(app.descendants(matching: .any)["screen.copy"].firstMatch.waitForExistence(timeout: 25))
        app.buttons["Send"].firstMatch.tap()
        XCTAssertTrue(app.alerts.firstMatch.waitForExistence(timeout: 8))
        app.terminate()
        app.launchArguments = shared + ["-slowChatSend", "YES"]
        open()
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        XCTAssertEqual(field.value as? String, text)
        app.buttons["Send"].firstMatch.tap()
        field.tap()
        field.typeText("New edit")
        let send = app.buttons["Send"].firstMatch
        XCTAssertTrue(send.wait(for: \.isEnabled, toEqual: true, timeout: 6))
        XCTAssertTrue((field.value as? String)?.contains("New edit") == true)
        send.tap()
        let cleared = NSPredicate(format: "value == nil OR value == '' OR value == 'Message'")
        let sent = XCTNSPredicateExpectation(predicate: cleared, object: field)
        XCTAssertEqual(XCTWaiter.wait(for: [sent], timeout: 7), .completed)
    }

    func testPushThenRestartWithoutNetwork() {
        let app = XCUIApplication()
        let shared = ["-fixtures", Self.fixtures, "-restoreStacks", "YES", "-wiki", "YES"]
        app.launchArguments = shared + ["-autoConfirmPairing", "YES", "-pair", Self.link, "-notify", "prj_00000000000000f1",
                                        "-notifyPlace", "wiki.page?page=shop/README.md", "-offline", "5"]
        app.launch()
        let text = app.webViews.staticTexts["Part 1"].firstMatch
        let offline = app.descendants(matching: .any)["screen.copy"]
        XCTAssertTrue(text.waitForExistence(timeout: 15))
        XCTAssertTrue(offline.waitForExistence(timeout: 15))
        app.terminate()
        app.launchArguments = shared + ["-offline", "0"]
        app.launch()
        XCTAssertTrue(text.waitForExistence(timeout: 15))
        XCTAssertTrue(offline.waitForExistence(timeout: 10))
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
    }
    #endif
}
