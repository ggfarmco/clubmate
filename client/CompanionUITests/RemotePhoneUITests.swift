import XCTest

/// An invitation, the approvals of commands, and the pages of a card on the computer that they came from.
@MainActor
final class RemotePhoneUITests: XCTestCase {
    private static let client = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
    private static let workspace = "prj_00000000000000f1"
    private let app = XCUIApplication()
    private let log = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)

    override func setUp() { continueAfterFailure = false }

    private func launch(_ extra: [String], paired: Bool = true) {
        app.launchArguments = ["-fixtures", Self.client.appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path(), "-callLog", log.path()]
            + (paired ? ["-autoConfirmPairing", "YES", "-pair", "mac-mock"] : []) + extra
        app.launch()
    }

    private func calls() -> [String] {
        ((try? String(contentsOf: log, encoding: .utf8)) ?? "").split(separator: "\n").map(String.init)
    }

    private func see(_ element: XCUIElement, _ timeout: TimeInterval = 15, line: UInt = #line) {
        XCTAssertTrue(element.waitForExistence(timeout: timeout), line: line)
    }

    private func any(_ id: String) -> XCUIElement { app.descendants(matching: .any)[id].firstMatch }

    private func keep(_ name: String) {
        let shot = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        (shot.name, shot.lifetime) = (name, .keepAlways)
        add(shot)
    }

    func testAnInvitationGoesOnlyAfterConnectAndSaysWhatWentWrong() {
        launch(["-scan", "mac-mock", "-pairFail", "offline,used"], paired: false)
        app.buttons["Scan code"].tap()
        let connect = app.buttons["pair.connect"]
        see(connect)
        XCTAssertTrue(any("pair.computer").label.contains("Mac Studio"))
        keep("invitation")
        connect.tap()
        see(any("pair.trouble"))
        XCTAssertTrue(any("pair.trouble").label.contains("No network"))
        keep("no network")
        // The computer did not get it, so the same invitation goes again.
        connect.tap()
        see(app.buttons["pair.scan"])
        XCTAssertTrue(any("pair.trouble").label.contains("Invitation already used"))
        keep("used")
        app.buttons["pair.scan"].tap()
        see(connect)
        connect.tap()
        see(app.buttons["workspace.capsule"])
        XCTAssertFalse(connect.exists)
    }

    func testACommandWaitsForAnAnswerAboveAnyScreen() {
        let request = #"{"id":"c1","title":"Remove worktree","workspaceName":"shop","command":"git.worktree-remove","args":{"path":"/Users/me/src/shop/.worktrees/old"},"from":{"id":"agt_1","title":"Landing","workspaceName":"shop"},"timeoutMs":60000}"#
        for (end, words) in [("approval.allow", "confirm allowed"), ("approval.deny", "confirm denied"), ("", "confirm no answer")] {
            launch(["-confirm", request, "-open", "connection"])
            see(any("approval.question"), 30)
            XCTAssertEqual(any("approval.question").label, "Allow agent to remove worktree?")
            XCTAssertTrue(any("approval.path").label.contains("/Users/me/src/shop/.worktrees/old"))
            XCTAssertTrue(any("approval.Command").label.contains("git.worktree-remove"))
            keep("approval")
            if end.isEmpty { XCUIDevice.shared.press(.home) } else { app.buttons[end].tap() }
            let said = XCTNSPredicateExpectation(predicate: NSPredicate { [self] _, _ in calls().contains(words) }, object: nil)
            XCTAssertEqual(XCTWaiter.wait(for: [said], timeout: 10), .completed, "\(calls())")
            if !end.isEmpty { XCTAssertTrue(any("approval.question").waitForNonExistence(timeout: 5)) }
            app.terminate()
        }
    }

    private func open(_ place: String, _ extra: [String] = []) {
        launch(["-factory", "YES", "-factoryChanges", Self.client.appending(path: "CompanionUITests/Fixtures/factory-changes.json").path(),
                "-notify", Self.workspace, "-notifyPlace", place] + extra)
    }

    private func back() { app.buttons.matching(NSPredicate(format: "identifier IN {'back.chip', 'BackButton'}")).firstMatch.tap() }

    func testTheGatesOpenChangesAndDocumentsOfTheirCard() {
        let review = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Review changes'")).firstMatch
        let one = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'one'")).firstMatch
        let two = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'two'")).firstMatch
        open("factory.gate?card=fc_00000000000000d1&request=first", ["-factoryTruncated", "YES"])
        see(review, 30)
        keep("gate")
        review.tap()
        see(app.staticTexts["2 files · +0 −0"])
        see(app.staticTexts["Only the beginning of the diff is shown"])
        keep("changes")
        back()
        for (row, text) in [(one, "Text of one.md"), (two, "Text of two.md")] {
            see(row)
            row.tap()
            see(app.staticTexts[text])
            back()
        }
        see(review)
        XCTAssertEqual(calls().filter { $0.hasPrefix("document") }, ["document 0", "document 1"])
        XCTAssertFalse(calls().contains { $0.hasPrefix("run editor") })

        app.terminate()
        open("factory.gate?card=fc_00000000000000d1&request=final", ["-factoryStale", "YES"])
        see(review, 30)
        two.tap()
        see(app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'The documents changed'")).firstMatch)
        XCTAssertFalse(app.staticTexts["Text of two.md"].exists)
        review.tap()
        see(app.staticTexts["2 files · +0 −0"])
        XCTAssertFalse(app.staticTexts["Only the beginning of the diff is shown"].exists)
    }

    func testAPageStaysOnItsComputerWhenTwoUseOneWorkspaceID() {
        open("factory.card?card=fc_00000000000000d1", ["-macs", "2", "-sameWorkspace", "YES", "-notifyDelay", "2"])
        let capsule = app.buttons["workspace.capsule"].firstMatch
        let thread = app.buttons["Open to approve"].firstMatch
        see(thread, 30)
        keep("card")
        app.buttons["More Actions"].firstMatch.tap()
        app.buttons["Review changes"].firstMatch.tap()
        let changes = app.staticTexts["2 files · +0 −0"]
        see(changes)
        back()
        see(thread)
        // An iPad has the capsule beside the card.
        if !capsule.exists { back() }
        see(capsule)
        XCTAssertTrue(capsule.label.contains("shop"))
        capsule.tap()
        app.buttons.matching(NSPredicate(format: "label CONTAINS 'infra'")).firstMatch.tap()
        see(app.buttons.matching(NSPredicate(format: "identifier == 'workspace.capsule' AND label CONTAINS 'infra'")).firstMatch)
        XCTAssertFalse(changes.exists)
        XCTAssertFalse(thread.exists)
        keep("neighbour")
    }
}
