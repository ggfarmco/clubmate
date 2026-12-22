import XCTest

@MainActor
final class FactoryUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()
    private static let pairLink = "clubmate://pair?v=1&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000"
    private static let entry = "fc_00000000000000c1"

    override func setUp() {
        continueAfterFailure = false
    }

    func testCardEntryInNeedsYou() {
        let app = launch("agents", ["-factory", "YES"])
        let entry = app.descendants(matching: .any)["inbox." + Self.entry]
        XCTAssertTrue(entry.waitForExistence(timeout: 30))
        XCTAssertTrue(entry.label.contains("#12 Add a login"))
        XCTAssertTrue(entry.label.contains("Product · Waits for your approval"))
        XCTAssertFalse(entry.label.contains("Answer on the Mac"))
        let asking = app.descendants(matching: .any)["inbox.agt_00000000000000c2"]
        XCTAssertTrue(asking.exists)
        XCTAssertTrue(asking.label.contains("↑ asks"))
        XCTAssertTrue(asking.frame.minY > entry.frame.maxY - 1)
        let chip = app.descendants(matching: .any)["row.agt_00000000000000c3"]
        for _ in 0..<12 where !chip.exists {
            app.swipeUp()
        }
        XCTAssertTrue(chip.exists)
        XCTAssertTrue(chip.label.contains("#12 · Develop step"))
        for _ in 0..<12 where !entry.isHittable {
            app.swipeDown()
        }
        entry.tap()
        XCTAssertTrue(app.staticTexts["Card page"].waitForExistence(timeout: 15))
    }

    func testACardNumberInAMessageOpensTheCard() {
        let app = launch("push:session/agt_00000000000000c3", ["-factory", "YES"])
        let number = app.links["#12"]
        XCTAssertTrue(number.waitForExistence(timeout: 30))
        XCTAssertTrue(app.links["#7"].exists)
        number.tap()
        XCTAssertTrue(app.staticTexts["Card page"].waitForExistence(timeout: 15))
    }

    func testFactoryPageLinkStays() {
        let app = launch("push:section/factory", ["-factory", "YES", "-factoryDrift", "YES"])
        let board = app.staticTexts["Product board"]
        XCTAssertTrue(board.waitForExistence(timeout: 30))
        board.tap()
        let column = app.buttons["sdui.board.column.needsYou"]
        XCTAssertTrue(column.waitForExistence(timeout: 15))
        column.tap()
        let card = app.buttons["sdui.board.card." + Self.entry]
        XCTAssertTrue(card.waitForExistence(timeout: 10))
        card.tap()
        let page = app.staticTexts["Card page"]
        XCTAssertTrue(page.waitForExistence(timeout: 15))
        let stray = app.staticTexts["Needs you page"]
        let end = Date.now.addingTimeInterval(4)
        while Date.now < end {
            XCTAssertFalse(stray.exists, "the pushed card shows another page")
            usleep(50_000)
        }
        XCTAssertTrue(page.exists)
        app.navigationBars.buttons.element(boundBy: 0).tap()
        XCTAssertFalse(page.exists)
        XCTAssertFalse(stray.exists)
        XCTAssertTrue(card.waitForExistence(timeout: 3) || column.waitForExistence(timeout: 12))
        let settle = Date.now.addingTimeInterval(3)
        while Date.now < settle {
            XCTAssertFalse(page.exists)
            XCTAssertFalse(stray.exists)
            usleep(50_000)
        }
    }

    func testChangingARoleComesBackToTheTeam() {
        let app = launch("push:section/factory", ["-factory", "YES"])
        let board = app.staticTexts["Product board"]
        XCTAssertTrue(board.waitForExistence(timeout: 30))
        board.tap()
        let team = app.buttons["Team"]
        XCTAssertTrue(team.waitForExistence(timeout: 15))
        team.tap()
        let change = app.buttons["Change Developer"]
        XCTAssertTrue(change.waitForExistence(timeout: 15))
        change.tap()
        let apply = app.buttons["Apply changes"]
        XCTAssertTrue(apply.waitForExistence(timeout: 15))
        apply.tap()
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Dev-2'")).firstMatch.waitForExistence(timeout: 15))
        app.buttons["Workflow"].tap()
        XCTAssertTrue(app.staticTexts["Workflow page"].waitForExistence(timeout: 15))
        app.navigationBars.buttons.element(boundBy: 0).tap()
        XCTAssertTrue(app.staticTexts["Needs you"].waitForExistence(timeout: 15))
        XCTAssertFalse(change.exists)
        XCTAssertFalse(apply.exists)
    }

    func testAStepInTheJournalPictureShowsItsVisits() {
        let app = launch("push:section/factory", ["-factory", "YES"])
        let journal = app.staticTexts["Journal"]
        XCTAssertTrue(journal.waitForExistence(timeout: 30))
        journal.tap()
        let step = app.buttons["sdui.paths.row.dev"]
        XCTAssertTrue(step.waitForExistence(timeout: 15))
        XCTAssertTrue(app.buttons["sdui.paths.period"].exists)
        for _ in 0..<4 where !step.isHittable {
            app.swipeUp(velocity: .slow)
        }
        let top = step.frame.minY
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.6, dy: 0.6)).press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.6, dy: 0.4)))
        XCTAssertLessThan(step.frame.minY, top - 50, "a drag that starts on the picture scrolls the page")
        step.tap()
        let phone = UIDevice.current.userInterfaceIdiom == .phone
        if phone {
            let cards = app.segmentedControls["sdui.paths.card"]
            for _ in 0..<4 where !cards.isHittable {
                app.swipeUp(velocity: .slow)
            }
            cards.buttons["#2"].tap()
            XCTAssertTrue(app.staticTexts["5 visits · sent back 4 times · API rates in $"].waitForExistence(timeout: 5))
        }
        let open = app.buttons["sdui.paths.open.card:card2"]
        for _ in 0..<4 where !open.isHittable {
            app.swipeDown(velocity: .slow)
        }
        open.tap()
        XCTAssertTrue(app.staticTexts["Card page"].waitForExistence(timeout: 15))
    }

    private func launch(_ target: String, _ extra: [String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-autoConfirmPairing", "YES", "-pair", Self.pairLink, "-open", target] + extra
        app.launch()
        return app
    }
}
