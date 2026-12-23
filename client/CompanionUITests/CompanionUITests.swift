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

    private func option(_ title: String, in card: XCUIElement) -> XCUIElement {
        card.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", title)).firstMatch
    }

    private func launch(open target: String, _ extra: [String] = []) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-autoConfirmPairing", "YES", "-pair", Self.pairLink, "-open", target] + extra
        app.launch()
        return app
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

    private func clearOfTabBar(_ element: XCUIElement, in app: XCUIApplication) -> Bool {
        let bar = app.tabBars.firstMatch
        return !bar.exists || element.frame.maxY <= bar.frame.minY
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
