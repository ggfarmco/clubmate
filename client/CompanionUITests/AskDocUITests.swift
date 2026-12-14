import XCTest

@MainActor
final class AskDocUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()
    private static let pairLink = "clubmate://pair?v=1&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000"
    private static let doc = "askdoc/agt_00000000000000d1/ask-3"

    override func setUp() {
        continueAfterFailure = false
    }

    func testThePadCapsuleRejectsTheDoc() throws {
        try XCTSkipUnless(UIDevice.current.userInterfaceIdiom == .pad)
        let app = launch(Self.doc)
        let capsule = app.buttons["askdoc.reject"]
        XCTAssertTrue(capsule.waitForExistence(timeout: 30))
        XCTAssertEqual(capsule.label, "Not this approach…")
        capsule.tap()
        XCTAssertTrue(app.descendants(matching: .any)["askdoc.dock.reason"].waitForExistence(timeout: 10))
        XCTAssertFalse(capsule.exists)
    }

    func testUndoDuringTheHoldReopensTheDocWithANotice() {
        let app = launch("push:session/agt_00000000000000d1", ["-askDocStage", "held"])
        let undo = app.buttons["askdoc.dock.undo"]
        XCTAssertTrue(undo.waitForExistence(timeout: 20))
        XCTAssertTrue(app.buttons["askdoc.dock.sendNow"].exists)
        undo.tap()
        XCTAssertTrue(app.buttons["askdoc.more"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["Send undone · nothing went to Claude"].waitForExistence(timeout: 10))
    }

    func testCommandZUndoesTheHeldSendOnThePad() throws {
        try XCTSkipUnless(UIDevice.current.userInterfaceIdiom == .pad)
        let app = launch("push:session/agt_00000000000000d1", ["-askDocStage", "held"])
        XCTAssertTrue(app.buttons["askdoc.dock.undo"].waitForExistence(timeout: 30))
        app.typeKey(XCUIKeyboardKey.shift, modifierFlags: [])
        app.typeKey("z", modifierFlags: .command)
        XCTAssertTrue(app.buttons["askdoc.more"].waitForExistence(timeout: 10))
    }

    func testAPromptTypedWhileTheDocWaitsIsSentToClaude() {
        let app = launch("push:session/agt_00000000000000d1")
        let open = app.buttons["askdoc.bar.open"]
        XCTAssertTrue(open.waitForExistence(timeout: 20))
        let composer = app.textViews["composer"]
        composer.tap()
        composer.typeText("What if I skip it?")
        app.buttons["Queue"].tap()
        XCTAssertTrue(app.staticTexts["What if I skip it?"].waitForExistence(timeout: 10))
        XCTAssertTrue(open.exists)
    }

    func testSendBackFromADocAsideOffersTheDocsTargets() {
        let app = launch(Self.doc + "/agt_aside1")
        let sendBack = app.buttons["aside.sendBack"]
        XCTAssertTrue(sendBack.waitForExistence(timeout: 30))
        sendBack.tap()
        let docNote = app.buttons["Draft in the doc's note"]
        XCTAssertTrue(docNote.waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["Answer question 4"].isSelected)
        docNote.tap()
        XCTAssertTrue(app.staticTexts["Saved in the doc at once; Claude gets it with your answers."].exists)
        XCTAssertFalse(app.staticTexts["Picks"].exists)
    }

    private func wait(_ condition: @escaping () -> Bool) -> Bool {
        XCTWaiter().wait(for: [XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in condition() }, object: nil)], timeout: 5) == .completed
    }

    private func launch(_ target: String, _ extra: [String] = []) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-autoConfirmPairing", "YES", "-pair", Self.pairLink, "-askDoc", "YES", "-open", target] + extra
        app.launch()
        return app
    }
}
