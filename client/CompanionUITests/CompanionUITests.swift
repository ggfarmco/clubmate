import XCTest

@MainActor
final class CompanionUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()
    private static let pairLink = "clubmate://pair?v=1&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000"
    private static let relayQuery = "&r=https%3A%2F%2Frelay.clubmate.test&k=B6N8vBQgk8i3VdwbEOhstCY3StFqqFPtC9_AsrhtHHw&kid=aaa8fff703b50b22&pt=pt_mac-mock"
    private static let relayOnlyLink = "clubmate://pair?v=2&c=ABCDEF&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000" + relayQuery
    private static let bothPathsLink = "clubmate://pair?v=2&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000" + relayQuery
    private static let proLink = "clubmate://pair?v=1&c=ABCDEF&h=100.101.1.3&p=47622&id=mac-pro&n=MacBook%20Pro&e=4000000000"

    override func setUp() {
        continueAfterFailure = false
    }

    func testTreeRowWithAPageOpensItAndTheChevronFolds() {
        let app = XCUIApplication()
        app.launchArguments = ["-sdui-gallery", "phone-wiki-tree"]
        app.launch()
        let last = app.staticTexts["sdui.lastEvent"]
        func sent(_ action: String, _ value: String) -> Bool {
            let label = NSPredicate(format: "label CONTAINS %@ AND label CONTAINS %@", " · \(action) · ", value)
            return XCTWaiter().wait(for: [XCTNSPredicateExpectation(predicate: label, object: last)], timeout: 5) == .completed
        }

        app.buttons["SDUI protocol"].firstMatch.tap()
        XCTAssertTrue(sent("select", "sdui-index"))
        app.buttons["Collapse SDUI protocol"].tap()
        XCTAssertTrue(sent("collapse", "dir-sdui"))
        app.buttons["testing"].firstMatch.tap()
        XCTAssertTrue(sent("collapse", "dir-plain"))
    }

    func testTheSubagentCountUnfoldsTheTreeAndStaysOnTheList() {
        let app = launch(open: "agents", ["-perfFixture", "YES"])
        let show = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Show ' AND label ENDSWITH ' subagents'")).firstMatch
        let child = app.descendants(matching: .any)["row.agt_000000000000093d"]
        XCTAssertTrue(app.staticTexts["Add stock reservation expiry #0"].waitForExistence(timeout: 15))
        for _ in 0..<15 where !(show.exists && show.isHittable && clearOfTabBar(show, in: app)) {
            app.swipeUp()
        }
        XCTAssertTrue(show.exists && show.isHittable, "the subagent toggle is not on screen")
        XCTAssertFalse(child.exists)
        add(screenshot(app, "folded"))
        show.tap()
        XCTAssertTrue(child.waitForExistence(timeout: 5))
        XCTAssertFalse(app.textViews["composer"].exists)
    }

    func testASessionOpensInTheDemo() {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-fresh", "YES"]
        app.launch()
        let demo = app.buttons["demo.try"]
        XCTAssertTrue(demo.waitForExistence(timeout: 20))
        demo.tap()
        let session = app.staticTexts["Refactor the cart total into its own function"].firstMatch
        XCTAssertTrue(session.waitForExistence(timeout: 20))
        session.tap()
        XCTAssertTrue(app.buttons["Allow once"].waitForExistence(timeout: 20))
        XCTAssertTrue(app.buttons["demo.exit"].exists)
        add(screenshot(app, "demo-session"))
    }

    func testOpenReviewOnTheGateScreenOpensTheReviewersSession() {
        let app = launch(open: "agents", ["-landReview", "YES"])
        XCTAssertTrue(app.descendants(matching: .any)["inbox.agt_00000000000000b1"].waitForExistence(timeout: 10))
        let gates = app.staticTexts["Gates"]
        reveal(gates, in: app)
        gates.tap()
        let gate = app.staticTexts["clubmate"]
        XCTAssertTrue(gate.waitForExistence(timeout: 10))
        gate.tap()
        let open = app.buttons["sdui.table.link.1794837000000000000/agt_00000000000000b4"]
        XCTAssertTrue(open.waitForExistence(timeout: 10))
        reveal(open, in: app)
        add(screenshot(app, "gate"))
        open.tap()
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Three confirmed bugs")).firstMatch.waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["Round 1 review"].exists)
        add(screenshot(app, "reviewer"))
    }

    func testTrustAChangedGateGraphFromTheGatePageAsksOnce() {
        let app = launch(open: "agents", ["-landReview", "YES", "-gateTrust", "YES"])
        let needs = app.descendants(matching: .any)["inbox.gt_00000000000000d1"]
        XCTAssertTrue(needs.waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["Graph changed · 1 waits"].exists)
        XCTAssertEqual(app.descendants(matching: .any).matching(NSPredicate(format: "identifier ENDSWITH %@", "gt_00000000000000d1")).count, 1)
        add(screenshot(app, "needs-you"))
        needs.tap()
        let trust = app.buttons["Trust and run"]
        XCTAssertTrue(trust.waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["+ markdownlint --fix docs/"].exists)
        XCTAssertTrue(app.staticTexts["Simplify, Summary: unchanged"].exists)
        add(screenshot(app, "trust-card"))
        app.buttons["  4 unchanged lines"].tap()
        XCTAssertTrue(app.staticTexts["  Read the plan."].waitForExistence(timeout: 5))
        add(screenshot(app, "unfolded"))
        let alert = app.alerts["Trust this version of Plan pipeline?"]
        trust.tap()
        XCTAssertTrue(alert.waitForExistence(timeout: 5))
        XCTAssertTrue(alert.staticTexts["What the gate holds is reviewed by it."].exists)
        add(screenshot(app, "trust-confirm"))
        alert.buttons["Cancel"].tap()
        XCTAssertTrue(wait(for: alert, "exists == false"))
        trust.tap()
        XCTAssertTrue(alert.waitForExistence(timeout: 5))
        alert.buttons["Trust and run"].tap()
        XCTAssertTrue(app.staticTexts["Round 1 · reviewing"].waitForExistence(timeout: 10))
        XCTAssertTrue(wait(for: trust, "exists == false"))
        add(screenshot(app, "trusted"))
    }

    func testAHeldChangeNeverMovesTheRowAboutToBeTappedAndLandsOnThePill() {
        let app = launch(open: "agents", ["-holdFixture", "12"])
        let row = app.staticTexts["row.agt_0000000000000001"]
        XCTAssertTrue(row.waitForExistence(timeout: 10))
        let before = row.frame
        let pill = app.descendants(matching: .any)["list.hold"]
        XCTAssertTrue(pill.waitForExistence(timeout: 25))
        XCTAssertTrue(pill.label.hasPrefix("1 needs you · 1 new"), pill.label)
        XCTAssertEqual(row.frame, before)
        let nightly = app.descendants(matching: .any)["row.agt_0000000000000041"]
        XCTAssertFalse(nightly.exists)
        add(screenshot(app, "held"))
        pill.tap()
        XCTAssertTrue(nightly.waitForExistence(timeout: 5))
        XCTAssertTrue(wait(for: pill, "exists == false"))
        XCTAssertTrue(app.descendants(matching: .any)["inbox.agt_0000000000000004"].waitForExistence(timeout: 5))
        let moved = NSPredicate { element, _ in ((element as? XCUIElement)?.frame.minY ?? 0) > before.minY }
        XCTAssertEqual(XCTWaiter().wait(for: [XCTNSPredicateExpectation(predicate: moved, object: row)], timeout: 5), .completed)
    }

    func testAStaleEditShowsTheMacsVersionAndKeepsTheText() {
        let app = launch(open: "backlog/9", ["-staleEdit", "YES"])
        let title = refusedEdit(app) { app.buttons["Low"].tap() }
        XCTAssertTrue(app.staticTexts["Cart badge shows stale count after checkout (renamed on the Mac)"].exists)
        XCTAssertTrue((title.value as? String)?.contains(" fast") == true)
        add(screenshot(app, "stale-edit-editor"))
        app.buttons["Cancel"].tap()
        XCTAssertTrue(app.staticTexts["queuedText"].firstMatch.waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["queuedText"].firstMatch.label.contains(" fast"))
        XCTAssertEqual(app.staticTexts["queuedChange"].firstMatch.label, "Priority → Low")
        add(screenshot(app, "stale-edit"))
        app.navigationBars.buttons.firstMatch.tap()
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "(renamed on the Mac)")).firstMatch.waitForExistence(timeout: 5))
        add(screenshot(app, "backlog-after-delta"))
        app.tabBars.buttons["More"].tap()
        XCTAssertTrue(app.tabBars.buttons["More"].isSelected)
        XCTAssertTrue(app.buttons["Send again"].firstMatch.waitForExistence(timeout: 5))
        add(screenshot(app, "more-queued"))
        app.buttons["queued.dismiss"].tap()
        XCTAssertTrue(wait(for: app.staticTexts["Changed on the Mac"], "exists == false"))
    }

    private func landed(_ app: XCUIApplication) -> XCUIElement {
        app.staticTexts.matching(NSPredicate(format: "label CONTAINS ' fast' AND NOT label CONTAINS 'renamed'")).firstMatch
    }

    private func refusedEdit(_ app: XCUIApplication, waiting: UInt32 = 0, also: () -> Void = {}) -> XCUIElement {
        let edit = app.buttons["Edit"]
        XCTAssertTrue(edit.waitForExistence(timeout: 10))
        edit.tap()
        let title = app.textFields["taskTitle"]
        XCTAssertTrue(title.waitForExistence(timeout: 5))
        title.tap()
        title.typeText(" fast")
        also()
        sleep(waiting)
        app.buttons["Save"].tap()
        XCTAssertTrue(app.staticTexts["Changed on the Mac"].waitForExistence(timeout: 10))
        XCTAssertTrue(title.exists)
        return title
    }

    func testNewTaskDraftSurvivesLeavingTheForm() {
        let app = launch(open: "backlog")
        let new = app.buttons["New Task"]
        XCTAssertTrue(new.waitForExistence(timeout: 10))
        new.tap()
        let title = app.textFields["taskTitle"]
        XCTAssertTrue(title.waitForExistence(timeout: 5))
        title.typeText("Kept while away")
        app.navigationBars["New Task"].buttons.firstMatch.tap()
        XCTAssertTrue(new.waitForExistence(timeout: 5))
        new.tap()
        XCTAssertTrue(title.waitForExistence(timeout: 5))
        XCTAssertEqual(title.value as? String, "Kept while away")
    }

    func testSlowRepliesKeepTheWikiTabAcrossWorkspaceSwitchesAndTheTrayWorksAtLaunch() {
        let app = launch(open: "tab:agents", ["-macs", "3", "-wiki", "YES", "-wikiOnStudio", "YES", "-latency", "900"])
        let tray = app.buttons["inbox.tray"]
        let inbox = app.navigationBars["Inbox"]
        let wiki = app.tabBars.buttons["Wiki"]
        XCTAssertTrue(tray.waitForExistence(timeout: 10))
        tray.tap()
        XCTAssertTrue(inbox.waitForExistence(timeout: 5), "the tray did nothing right after launch")
        XCTAssertTrue(wiki.waitForExistence(timeout: 10))
        inbox.buttons.firstMatch.tap()
        switchWorkspace(app, "clubmate")
        XCTAssertTrue(stays { wiki.exists }, "Wiki left the tab bar on a switch to clubmate")
        tray.tap()
        XCTAssertTrue(inbox.waitForExistence(timeout: 5), "the tray did nothing after a switch to clubmate")
        app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "go test")).firstMatch.tap()
        XCTAssertTrue(app.textViews["composer"].waitForExistence(timeout: 10))
        app.buttons["back.chip"].tap()
        XCTAssertTrue(inbox.waitForExistence(timeout: 5))
        XCTAssertTrue(stays { wiki.exists }, "Wiki left the tab bar after an Inbox jump to shop")
    }

    private func largeTitle(_ app: XCUIApplication, _ title: String) -> Bool {
        let text = app.navigationBars[title].staticTexts[title].firstMatch
        return text.exists && text.frame.height > 30 && text.frame.minX < 40
    }

    func testAlwaysAllowConfirmsInASheetThenCollapsesToARow() {
        let app = launch(open: "agents/agt_0000000000000001")
        let always = app.buttons["Always allow…"]
        XCTAssertTrue(always.waitForExistence(timeout: 10))
        XCTAssertTrue(wait(for: always, "isEnabled == true"))
        always.tap()
        XCTAssertTrue(app.staticTexts["Always allow this command?"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["Bash(go test:*)"].exists)
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "in demo without asking, on this Mac")).firstMatch.exists)
        add(screenshot(app, "always-allow"))
        app.buttons["Always allow"].tap()
        XCTAssertTrue(app.staticTexts["Always allowed · go test ./..."].waitForExistence(timeout: 5))
        XCTAssertFalse(app.buttons["Allow once"].exists)
    }

    private func finishSwitch(_ app: XCUIApplication, _ more: XCUIElement, _ id: String) -> XCUIElement {
        more.tap()
        app.buttons["Session Settings"].tap()
        app.buttons["settings.part.finish"].tap()
        let toggle = app.switches[id]
        if !toggle.waitForExistence(timeout: 2) {
            app.swipeUp()
        }
        XCTAssertTrue(toggle.waitForExistence(timeout: 5))
        return toggle
    }

    func testOptionKeysAnswerThePermissionInButtonOrder() {
        let app = launch(open: "agents/agt_0000000000000001")
        XCTAssertTrue(app.buttons["Reject"].waitForExistence(timeout: 10))
        app.typeKey("2", modifierFlags: .option)
        XCTAssertTrue(app.staticTexts["Always allow this command?"].waitForExistence(timeout: 5))
        app.buttons["Cancel"].tap()
        XCTAssertTrue(wait(for: app.staticTexts["Always allow this command?"], "exists == false"))
        XCTAssertTrue(app.buttons["Reject"].exists)
        app.typeKey("1", modifierFlags: .option)
        XCTAssertTrue(wait(for: app.buttons["Reject"], "exists == false"))
    }

    func testAKeyPressedRightAfterLeavingASessionDoesNotAnswerIt() {
        let app = launch(open: "agents/agt_0000000000000001", ["-menuSettle", "8"])
        let reject = app.buttons["Reject"]
        XCTAssertTrue(reject.waitForExistence(timeout: 10))
        let confirm = app.staticTexts["Always allow this command?"]
        var armed = false
        for _ in 0..<12 where !armed {
            app.typeKey("2", modifierFlags: .option)
            armed = confirm.waitForExistence(timeout: 1.5)
        }
        XCTAssertTrue(armed)
        app.buttons["Cancel"].tap()
        XCTAssertTrue(wait(for: confirm, "exists == false"))
        app.navigationBars.buttons.element(boundBy: 0).tap()
        let row = app.staticTexts["row.agt_0000000000000001"]
        XCTAssertTrue(row.waitForExistence(timeout: 10))
        app.typeKey("1", modifierFlags: .option)
        row.tap()
        XCTAssertTrue(reject.waitForExistence(timeout: 10))
    }

    func testOptionKeysAnswerARunStep() {
        let step = launch(open: "agents/gr_0000000000000004", ["-runs", "YES", "-workspace", "prj_00000000000000f2"])
        let reject = step.buttons["Reject"]
        XCTAssertTrue(reject.waitForExistence(timeout: 10))
        XCTAssertTrue(wait(for: reject, "isEnabled == true"))
        sleep(1)
        step.typeKey("2", modifierFlags: .option)
        XCTAssertTrue(step.buttons["Always allow"].waitForExistence(timeout: 5))
        step.swipeDown(velocity: .fast)
        XCTAssertTrue(wait(for: step.buttons["Always allow"], "exists == false"))
        step.typeKey("1", modifierFlags: .option)
        XCTAssertTrue(wait(for: reject, "exists == false"))
    }

    func testRotatingKeepsTheOpenSession() {
        let app = launch(open: "agents/agt_0000000000000002")
        let title = app.navigationBars["Explain the checkout flow"]
        XCTAssertTrue(title.waitForExistence(timeout: 10))
        for orientation in [UIDeviceOrientation.landscapeLeft, .portrait] {
            XCUIDevice.shared.orientation = orientation
            XCTAssertTrue(title.waitForExistence(timeout: 5))
            XCTAssertTrue(app.textViews["composer"].exists)
        }
    }

    func testTapOnAMessageShowsWhenItWasSentAndASecondTapHidesIt() {
        let app = launch(open: "agents/agt_0000000000000001")
        let texts = app.staticTexts.matching(NSPredicate(format: "label == %@", "Refactor the cart total into its own function"))
        XCTAssertTrue(app.textViews["composer"].waitForExistence(timeout: 10))
        XCTAssertTrue(texts.firstMatch.waitForExistence(timeout: 10))
        let prompt = texts.allElementsBoundByIndex.last
        let time = app.staticTexts["sentTime"]
        XCTAssertFalse(time.exists)
        for _ in 0..<2 {
            prompt?.tap()
            XCTAssertTrue(time.waitForExistence(timeout: 5))
            XCTAssertLessThan(time.frame.maxY, prompt?.frame.maxY ?? 0)
            prompt?.tap()
            XCTAssertTrue(wait(for: time, "exists == false"))
        }
    }

    func testOpeningASessionFromTheListLeavesOnlyTheComposerMic() {
        let app = launch(open: "agents")
        let unfold = app.buttons["Show 1 subagents"]
        XCTAssertTrue(unfold.waitForExistence(timeout: 10))
        unfold.tap()
        let row = app.staticTexts["Explain the checkout flow"]
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["Talk to Clubmate"].waitForExistence(timeout: 5))
        for _ in 0..<3 {
            row.tap()
            XCTAssertTrue(app.textViews["composer"].waitForExistence(timeout: 5))
            XCTAssertTrue(app.buttons["Dictate"].waitForExistence(timeout: 5))
            XCTAssertTrue(wait(for: app.buttons["Talk to Clubmate"], "exists == false"))
            sleep(1)
            XCTAssertFalse(app.buttons["Talk to Clubmate"].exists)
            app.navigationBars.buttons.firstMatch.tap()
            XCTAssertTrue(row.waitForExistence(timeout: 5))
        }
    }

    func testLongQuestionCardShowsItAllAndKeepsSendInView() {
        let app = launch(open: "agents/agt_0000000000000004", ["-questionFixture", "YES", "-questionSingle", "YES", "-questionLong", "YES"])
        let card = app.otherElements["elicitation-card"]
        let question = card.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'reserve.go'")).firstMatch
        XCTAssertTrue(question.waitForExistence(timeout: 10))
        XCTAssertGreaterThan(question.frame.height, 160)
        let composer = app.textViews["composer"]
        composer.tap()
        XCTAssertTrue(wait(for: composer, "hasKeyboardFocus == true"))
        typeOther("Thirty minutes for card payments, but hold bank transfers for a full day", in: card)
        XCTAssertTrue(card.buttons["Send"].isHittable)
        let region = card.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.4))
        for _ in 0..<6 where question.frame.minY < card.frame.minY {
            region.press(forDuration: 0.05, thenDragTo: region.withOffset(CGVector(dx: 0, dy: 150)))
        }
        XCTAssertGreaterThan(question.frame.minY, card.frame.minY)
        XCTAssertTrue(card.buttons["Send"].isHittable)
        card.buttons["Send"].tap()
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'hold bank transfers'")).firstMatch.waitForExistence(timeout: 5))
        XCTAssertTrue(wait(for: composer, "isHittable == true"))
        XCTAssertFalse(composer.value(forKey: "hasKeyboardFocus") as? Bool ?? true)
    }

    func testQuestionCardKeepsItsPageAndPicksAfterLeavingTheSession() {
        let app = launch(open: "agents/agt_0000000000000004", ["-questionFixture", "YES"])
        let card = app.otherElements["elicitation-card"]
        let thirty = option("30 minutes", in: card)
        XCTAssertTrue(thirty.waitForExistence(timeout: 10))
        XCTAssertTrue(wait(for: thirty, "isEnabled == true"))
        thirty.tap()
        card.buttons["Next"].tap()
        XCTAssertTrue(card.staticTexts["2 of 2"].waitForExistence(timeout: 5))
        app.navigationBars.buttons.firstMatch.tap()
        let row = app.staticTexts["Add stock reservation expiry"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        row.tap()
        XCTAssertTrue(card.staticTexts["2 of 2"].waitForExistence(timeout: 5))
        let back = card.buttons["Back"]
        XCTAssertTrue(wait(for: back, "isEnabled == true"))
        back.tap()
        XCTAssertTrue(card.staticTexts["1 of 2"].waitForExistence(timeout: 5))
        XCTAssertTrue(thirty.isSelected)
        XCTAssertTrue(wait(for: card.buttons["Next"], "isEnabled == true"))
    }

    func testQuestionCardFoldsToOneLineAndStaysFoldedAfterLeavingTheSession() {
        let app = launch(open: "agents/agt_0000000000000004", ["-questionFixture", "YES"])
        let card = app.otherElements["elicitation-card"]
        let thirty = option("30 minutes", in: card)
        XCTAssertTrue(thirty.waitForExistence(timeout: 10))
        XCTAssertTrue(wait(for: thirty, "isEnabled == true"))
        thirty.tap()
        add(screenshot(app, "question-full"))
        card.buttons["question-fold"].tap()
        let bar = app.buttons["question-bar"]
        XCTAssertTrue(bar.waitForExistence(timeout: 5))
        add(screenshot(app, "question-bar"))
        XCTAssertEqual(bar.label, "Claude is asking · 1 of 2")
        XCTAssertFalse(thirty.exists)
        XCTAssertLessThan(bar.frame.height, 80)
        app.navigationBars.buttons.firstMatch.tap()
        let row = app.staticTexts["Add stock reservation expiry"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        row.tap()
        XCTAssertTrue(bar.waitForExistence(timeout: 5))
        let start = bar.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.5))
        start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: 0, dy: -120)))
        XCTAssertTrue(thirty.waitForExistence(timeout: 5))
        XCTAssertTrue(thirty.isSelected)
        let grab = card.descendants(matching: .any)["question-grab"]
        let top = grab.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.3))
        top.press(forDuration: 0.05, thenDragTo: top.withOffset(CGVector(dx: 0, dy: 120)))
        XCTAssertTrue(bar.waitForExistence(timeout: 5))
        bar.tap()
        XCTAssertTrue(thirty.waitForExistence(timeout: 5))
    }

    func testReopenedSessionStillRefreshesItsTranscript() {
        let app = launch(open: "agents/agt_0000000000000004", ["-questionFixture", "YES", "-questionSingle", "YES"])
        let card = app.otherElements["elicitation-card"]
        XCTAssertTrue(option("30 minutes", in: card).waitForExistence(timeout: 10))
        for _ in 0..<2 {
            app.navigationBars.buttons.firstMatch.tap()
            let row = app.staticTexts["Add stock reservation expiry"].firstMatch
            XCTAssertTrue(row.waitForExistence(timeout: 5))
            row.tap()
        }
        let thirty = option("30 minutes", in: card)
        XCTAssertTrue(thirty.waitForExistence(timeout: 5))
        XCTAssertTrue(wait(for: thirty, "isEnabled == true"))
        thirty.tap()
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH '30 minutes'")).firstMatch.waitForExistence(timeout: 5))
        XCTAssertFalse(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'No longer pending'")).firstMatch.exists)
    }

    func testEveryImageOfALongTranscriptLoadsWhenScrolledTo() {
        XCUIDevice.shared.appearance = .light
        let app = launch(open: "agents/agt_0000000000000004", ["-manyImages", "YES"])
        XCTAssertTrue(app.buttons["shot-60.png"].waitForExistence(timeout: 10))
        for shot in [60, 55, 1, 60] {
            let tile = app.buttons["shot-\(shot).png"]
            bringIntoView(tile, in: app)
            XCTAssertTrue(poll { self.showsImage(tile, in: app) }, "shot-\(shot) kept its spinner")
        }
    }

    private func stepBar(_ app: XCUIApplication, _ title: String) -> XCUIElement {
        let row = app.buttons["Later"].frame.midY
        return app.buttons.matching(identifier: title).allElementsBoundByIndex.first { abs($0.frame.midY - row) < 4 } ?? app.buttons[title]
    }

    private func typeOther(_ text: String, in card: XCUIElement) {
        let other = option("Other…", in: card)
        XCTAssertTrue(other.waitForExistence(timeout: 5))
        for _ in 0..<4 where !other.isHittable {
            card.swipeUp()
        }
        XCTAssertTrue(wait(for: other, "isEnabled == true"))
        other.tap()
        let field = card.textFields.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        XCTAssertTrue(wait(for: field, "hasKeyboardFocus == true"))
        field.typeText(text)
        XCTAssertTrue(wait(for: field, "isHittable == true"))
    }

    private func option(_ title: String, in card: XCUIElement) -> XCUIElement {
        card.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", title)).firstMatch
    }

    func testASentReportNoteNamesItsIDAndOpensNoSession() {
        let app = launch(open: "report")
        let text = app.descendants(matching: .any)["report.text"]
        XCTAssertTrue(text.waitForExistence(timeout: 10))
        text.tap()
        text.typeText("Lost the connection")
        app.buttons["report.send"].tap()
        let sent = app.staticTexts["Problem report sent"].firstMatch
        XCTAssertTrue(sent.waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["r-fixture"].exists)
        XCTAssertFalse(app.staticTexts["Queued"].exists)
        add(screenshot(app, "report-sent-agents"))
        sent.tap()
        let opened = XCTNSPredicateExpectation(predicate: NSPredicate(format: "exists == true"), object: app.navigationBars["Session"])
        XCTAssertEqual(XCTWaiter().wait(for: [opened], timeout: 3), .timedOut)
    }

    func testNotificationInFrontPushesWithChip() {
        let app = launch(open: "tab:backlog", ["-workspace", "prj_00000000000000f2", "-questionFixture", "YES", "-notify", "prj_00000000000000f1/agt_0000000000000004", "-notifyDelay", "3"])
        let card = app.otherElements["elicitation-card"]
        XCTAssertTrue(card.staticTexts["1 of 2"].waitForExistence(timeout: 20))
        let chip = app.buttons["back.chip"]
        XCTAssertEqual(chip.label, "clubmate")
        chip.tap()
        XCTAssertTrue(app.navigationBars["Backlog"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.tabBars.buttons["Backlog"].isSelected)
    }

    private func queue(_ text: String, in app: XCUIApplication, visible: CGRect) {
        let composer = app.textViews["composer"]
        XCTAssertTrue(composer.waitForExistence(timeout: 5))
        composer.tap()
        composer.typeText(text)
        app.buttons["Queue"].tap()
        XCTAssertTrue(poll { shown(app.staticTexts[text], in: visible) }, "sending did not scroll to \(text)")
    }

    private func visibleBand(_ app: XCUIApplication) -> CGRect {
        let top = app.navigationBars.firstMatch.frame.maxY
        let bottom = app.textViews["composer"].frame.minY
        return CGRect(x: 0, y: top, width: app.windows.firstMatch.frame.width, height: bottom - top)
    }

    private func shown(_ element: XCUIElement, in visible: CGRect) -> Bool {
        element.exists && visible.contains(element.frame)
    }

    private func launch(open target: String, _ extra: [String] = []) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-autoConfirmPairing", "YES", "-pair", Self.pairLink, "-open", target] + extra
        app.launch()
        return app
    }

    private func capsuleShows(_ app: XCUIApplication, _ workspace: String) -> Bool {
        let capsule = app.buttons["workspace.capsule"]
        return capsule.waitForExistence(timeout: 10) && wait(for: capsule, "label CONTAINS '\(workspace)'")
    }

    private func openCapsule(_ app: XCUIApplication) {
        let capsule = app.buttons["workspace.capsule"]
        XCTAssertTrue(capsule.waitForExistence(timeout: 10))
        capsule.tap()
    }

    private func switchWorkspace(_ app: XCUIApplication, _ workspace: String, on mac: String? = nil) {
        openCapsule(app)
        let capsule = app.buttons["workspace.capsule"]
        XCTAssertTrue(menuItemQuery(app, "Pair a Mac").waitForExistence(timeout: 10))
        if let mac, !menuItemQuery(app, workspace).waitForExistence(timeout: 2) {
            menuItem(app, mac).tap()
        }
        for _ in 0..<3 {
            let item = menuItem(app, workspace)
            item.tap()
            if wait(for: capsule, "label CONTAINS %@", workspace) { return }
            guard item.exists else { break }
        }
        XCTFail("the capsule did not switch to \(workspace)")
    }

    private func menuItemQuery(_ app: XCUIApplication, _ label: String) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "identifier != 'workspace.capsule' AND (label == %@ OR label BEGINSWITH %@)", label, label + ", ")).element(boundBy: 0)
    }

    private func menuItem(_ app: XCUIApplication, _ label: String) -> XCUIElement {
        let item = menuItemQuery(app, label)
        XCTAssertTrue(item.waitForExistence(timeout: 10))
        return item
    }

    private func screenshot(_ app: XCUIApplication, _ name: String) -> XCTAttachment {
        let shot = XCTAttachment(screenshot: app.screenshot())
        shot.name = name
        shot.lifetime = .keepAlways
        return shot
    }

    private func reveal(_ element: XCUIElement, in app: XCUIApplication) {
        for _ in 0..<5 where !(element.exists && element.isHittable && clearOfTabBar(element, in: app)) {
            app.swipeUp()
        }
    }

    private func clearOfBanner(_ element: XCUIElement, in app: XCUIApplication) {
        let banner = app.buttons["requestBanner"]
        XCTAssertTrue(banner.waitForExistence(timeout: 5))
        let window = app.windows.firstMatch
        for _ in 0..<4 where banner.exists && element.frame.minY < banner.frame.maxY {
            let start = window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3))
            start.press(forDuration: 0.1, thenDragTo: start.withOffset(CGVector(dx: 0, dy: 100)), withVelocity: .slow, thenHoldForDuration: 0.5)
        }
        XCTAssertFalse(banner.exists && element.frame.minY < banner.frame.maxY, "the request banner covers \(element)")
    }

    private func clearOfTabBar(_ element: XCUIElement, in app: XCUIApplication) -> Bool {
        let bar = app.tabBars.firstMatch
        return !bar.exists || element.frame.maxY <= bar.frame.minY
    }

    private func brightness(at point: CGPoint, in shot: XCUIScreenshot) -> CGFloat {
        guard let image = shot.image.cgImage else { return 0 }
        let scale = CGFloat(image.width) / shot.image.size.width
        var pixel = [UInt8](repeating: 0, count: 4)
        let context = CGContext(data: &pixel, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4, space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
        context?.draw(image, in: CGRect(x: -point.x * scale, y: point.y * scale + 1 - CGFloat(image.height), width: CGFloat(image.width), height: CGFloat(image.height)))
        return CGFloat(Int(pixel[0]) + Int(pixel[1]) + Int(pixel[2])) / (3 * 255)
    }

    private func band(_ app: XCUIApplication) -> CGRect {
        let window = app.windows.firstMatch.frame
        return CGRect(x: window.minX, y: window.minY + 200, width: window.width, height: window.height - 350)
    }

    private func scrollToTop(_ element: XCUIElement, in app: XCUIApplication) {
        for _ in 0..<30 {
            if element.exists && element.isHittable { return }
            app.swipeDown(velocity: .fast)
        }
    }

    private func bringIntoView(_ element: XCUIElement, in app: XCUIApplication) {
        for _ in 0..<60 {
            guard element.exists else {
                app.swipeDown(velocity: .fast)
                continue
            }
            let band = band(app)
            let frame = element.frame
            if band.contains(frame) { return }
            let far = abs(frame.midY - band.midY) > 2_000
            if frame.midY < band.midY {
                app.swipeDown(velocity: far ? .fast : .slow)
            } else {
                app.swipeUp(velocity: far ? .fast : .slow)
            }
        }
    }

    private func showsImage(_ tile: XCUIElement, in app: XCUIApplication) -> Bool {
        let frame = tile.frame
        return band(app).contains(frame) && brightness(at: CGPoint(x: frame.minX + 12, y: frame.minY + 12), in: app.screenshot()) < 0.4
    }

    private func poll(_ condition: () -> Bool) -> Bool {
        let deadline = Date.now.addingTimeInterval(5)
        while Date.now < deadline {
            if condition() { return true }
            RunLoop.current.run(until: .now.addingTimeInterval(0.2))
        }
        return condition()
    }

    private func stays(_ condition: () -> Bool) -> Bool {
        let deadline = Date.now.addingTimeInterval(2)
        while Date.now < deadline {
            if !condition() { return false }
            RunLoop.current.run(until: .now.addingTimeInterval(0.1))
        }
        return condition()
    }

    private func wait(for element: XCUIElement, _ predicate: String, _ arguments: CVarArg...) -> Bool {
        let expectation = XCTNSPredicateExpectation(predicate: NSPredicate(format: predicate, argumentArray: arguments), object: element)
        return XCTWaiter().wait(for: [expectation], timeout: 5) == .completed
    }
}

private extension XCUIElementSnapshot {
    func texts(where match: (XCUIElementSnapshot) -> Bool) -> [XCUIElementSnapshot] {
        (elementType == .staticText && match(self) ? [self] : []) + children.flatMap { $0.texts(where: match) }
    }
}
