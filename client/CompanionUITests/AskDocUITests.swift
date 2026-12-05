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

    func testSendWithOpenQuestionsSendsNothingAndTurnsTheLineAmber() {
        let app = launch(Self.doc)
        let send = app.buttons["askdoc.answer.send"]
        XCTAssertTrue(send.waitForExistence(timeout: 20))
        XCTAssertEqual(send.label, "Send, 2 questions left")
        send.tap()
        let left = app.staticTexts["askdoc.answer.left"]
        XCTAssertTrue(left.waitForExistence(timeout: 5))
        XCTAssertEqual(left.label, "↑ 2 left")
        XCTAssertTrue(send.exists)
    }

    func testClosingTheAsideClosesItsSheetAndKeepsTheDoc() {
        let app = launch(Self.doc + "/agt_aside1")
        let close = app.buttons["aside.close"]
        XCTAssertTrue(close.waitForExistence(timeout: 20))
        XCTAssertTrue(app.staticTexts["Forked from the ask doc"].waitForExistence(timeout: 10))
        close.tap()
        let confirm = app.buttons["Close"]
        XCTAssertTrue(confirm.waitForExistence(timeout: 5))
        confirm.tap()
        XCTAssertTrue(close.waitForNonExistence(timeout: 10))
        XCTAssertTrue(app.buttons["askdoc.answer.send"].exists)
    }

    func testKeepingTheAsideLeavesTheDocPageOpen() {
        let app = launch(Self.doc + "/agt_aside1")
        let keep = app.buttons["aside.keep"]
        XCTAssertTrue(keep.waitForExistence(timeout: 20))
        XCTAssertTrue(app.staticTexts["Forked from the ask doc"].waitForExistence(timeout: 10))
        keep.tap()
        XCTAssertTrue(keep.waitForNonExistence(timeout: 10))
        XCTAssertFalse(app.buttons["askdoc.answer.send"].waitForNonExistence(timeout: 3))
        app.buttons["BackButton"].tap()
        XCTAssertTrue(app.buttons["askdoc.bar.open"].waitForExistence(timeout: 5))
        XCTAssertFalse(app.buttons["askdoc.bar.open"].waitForNonExistence(timeout: 3))
    }

    func testTheAsideSheetNamesTheAskDocAndHasNoSwipeHint() {
        let app = launch(Self.doc + "/agt_aside1")
        XCTAssertTrue(app.buttons["aside.close"].waitForExistence(timeout: 20))
        XCTAssertTrue(app.staticTexts["Forked from the ask doc"].exists)
        XCTAssertFalse(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'swipe down'")).firstMatch.exists)
    }

    func testTheSentBarShowsTheShortLineBesideNext() throws {
        try XCTSkipUnless(UIDevice.current.userInterfaceIdiom == .phone)
        let app = launch(Self.doc, ["-askDocSent", "YES"])
        XCTAssertTrue(app.buttons["askdoc.answer.nextSession"].waitForExistence(timeout: 20))
        XCTAssertTrue(app.staticTexts["Sent"].exists)
    }

    func testTheDocMenuIsInTheNavigationBarNotInThePage() {
        let app = launch(Self.doc)
        let more = app.buttons["askdoc.more"]
        XCTAssertTrue(more.waitForExistence(timeout: 20))
        XCTAssertFalse(app.webViews.buttons["More"].exists)
        let asides = app.buttons["Asides · 2"]
        for _ in 0..<3 where !asides.exists {
            more.tap()
            _ = asides.waitForExistence(timeout: 3)
        }
        XCTAssertTrue(asides.exists)
        XCTAssertFalse(app.buttons["Dismiss…"].exists)
        XCTAssertTrue(app.buttons["Not this approach…"].exists)
        XCTAssertLessThan(app.buttons["Not this approach…"].frame.maxY, asides.frame.maxY)
    }

    func testNotThisApproachGoesBackToTheSessionAndReopenBringsTheDocBack() {
        let app = launch(Self.doc)
        let more = app.buttons["askdoc.more"]
        XCTAssertTrue(more.waitForExistence(timeout: 20))
        let reject = app.buttons["Not this approach…"]
        for _ in 0..<3 where !reject.exists {
            more.tap()
            _ = reject.waitForExistence(timeout: 3)
        }
        reject.tap()
        let reason = app.descendants(matching: .any)["askdoc.dock.reason"]
        XCTAssertTrue(reason.waitForExistence(timeout: 10))
        XCTAssertFalse(more.exists)
        XCTAssertTrue(app.staticTexts["Why not this approach · goes to Claude"].exists)
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
        let keyboard = app.keyboards.firstMatch
        let composer = app.textViews["composer"]
        let reopen = app.buttons["askdoc.dock.reopen"]
        XCTAssertTrue(wait { composer.frame.maxY <= keyboard.frame.minY && reopen.frame.maxY <= composer.frame.minY }, "composer \(composer.frame), keyboard \(keyboard.frame)")
        app.staticTexts["Review PR #212 and ask me what you need."].tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 5))
        app.buttons["askdoc.dock.reopen"].tap()
        XCTAssertTrue(more.waitForExistence(timeout: 10))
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

    func testSendNowEndsTheHoldAndTheSentBarOffersNext() {
        let app = launch("push:session/agt_00000000000000d1", ["-askDocStage", "held"])
        let now = app.buttons["askdoc.dock.sendNow"]
        XCTAssertTrue(now.waitForExistence(timeout: 20))
        now.tap()
        XCTAssertTrue(app.buttons["askdoc.dock.next"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["askdoc.record.change"].exists)
        app.buttons["askdoc.dock.close"].tap()
        XCTAssertTrue(app.buttons["askdoc.dock.next"].waitForNonExistence(timeout: 10))
    }

    func testChangeAnswersOpensTheCopyAndCancelGoesBackToTheSession() {
        let app = launch("push:session/agt_00000000000000d1", ["-askDocStage", "sent"])
        let change = app.buttons["askdoc.record.change"]
        XCTAssertTrue(change.waitForExistence(timeout: 20))
        change.tap()
        let cancel = app.buttons["askdoc.answer.cancel"]
        XCTAssertTrue(cancel.waitForExistence(timeout: 10))
        cancel.tap()
        XCTAssertTrue(cancel.waitForNonExistence(timeout: 10))
        XCTAssertTrue(change.waitForExistence(timeout: 10))
    }

    func testCommandZUndoesTheHeldSendOnThePad() throws {
        try XCTSkipUnless(UIDevice.current.userInterfaceIdiom == .pad)
        let app = launch("push:session/agt_00000000000000d1", ["-askDocStage", "held"])
        XCTAssertTrue(app.buttons["askdoc.dock.undo"].waitForExistence(timeout: 30))
        app.typeKey(XCUIKeyboardKey.shift, modifierFlags: [])
        app.typeKey("z", modifierFlags: .command)
        XCTAssertTrue(app.buttons["askdoc.more"].waitForExistence(timeout: 10))
    }

    func testALongTitleKeepsTheBarsOpenButtonOnOneLine() {
        let app = launch("push:session/agt_00000000000000d1")
        let open = app.buttons["askdoc.bar.open"]
        XCTAssertTrue(open.waitForExistence(timeout: 20))
        let title = app.staticTexts["5 questions · PR #212 · Retry on 429 with backoff and jitter"]
        XCTAssertTrue(title.exists)
        XCTAssertGreaterThanOrEqual(open.frame.width - open.frame.height, title.frame.height)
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

    func testAFigureOpensFullScreenSwipeBackReturnsAndCommentOpensTheBand() {
        let app = launch(Self.doc)
        let more = app.buttons["askdoc.more"]
        XCTAssertTrue(more.waitForExistence(timeout: 20))
        let enlarge = app.webViews.buttons["Enlarge"].firstMatch
        XCTAssertTrue(enlarge.waitForExistence(timeout: 10))
        for _ in 0..<8 where !enlarge.isHittable { app.webViews.firstMatch.swipeUp(velocity: .slow) }
        enlarge.tap()
        let image = app.descendants(matching: .any)["figure.image"]
        XCTAssertTrue(image.waitForExistence(timeout: 10))
        XCTAssertTrue(app.navigationBars.staticTexts["Figure 1 · diagram"].exists)
        XCTAssertFalse(more.exists)
        XCTAssertFalse(app.buttons["askdoc.answer.send"].exists)
        let window = app.windows.firstMatch
        window.coordinate(withNormalizedOffset: CGVector(dx: 0.01, dy: 0.5)).press(forDuration: 0.05, thenDragTo: window.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5)))
        XCTAssertTrue(image.waitForNonExistence(timeout: 5))
        XCTAssertTrue(more.waitForExistence(timeout: 5))
        enlarge.tap()
        let comment = app.buttons["figure.comment"]
        XCTAssertTrue(comment.waitForExistence(timeout: 10))
        comment.tap()
        XCTAssertTrue(image.waitForNonExistence(timeout: 5))
        XCTAssertTrue(app.webViews.textViews.firstMatch.waitForExistence(timeout: 5))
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
