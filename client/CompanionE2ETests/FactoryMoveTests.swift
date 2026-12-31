import XCTest

final class FactoryMoveTests: E2ETestCase {
    func testWhyStaysAboveKeyboardWhenConnectionChanges() throws {
        try mac.setRemote(true)
        addTeardownBlock { [mac] in try mac?.setRemote(true) }
        let repo = try XCTUnwrap(mac.folders().first)
        let board = try XCTUnwrap(mac.run("factory.board-new", ["template": "development", "title": "Product", "repo": repo]) as? [String: Any])
        let boardID = try XCTUnwrap(board["id"] as? String)
        let card = try XCTUnwrap(mac.run("factory.card-add", ["board": boardID, "title": "North sky", "text": "North sky"]) as? [String: Any])
        let cardID = try XCTUnwrap(card["id"] as? String)
        _ = try mac.run("factory.move", ["card": cardID, "step": "dev"])
        let app = try launch(open: "push:section/factory")
        func tap(_ button: String) {
            let item = app.buttons[button]
            XCTAssertTrue(item.waitForExistence(timeout: 20))
            item.tap()
        }
        tap("factory.row." + boardID)
        tap("sdui.board.card." + cardID)
        tap("More Actions")
        tap("Move")
        let why = app.textFields.matching(NSPredicate(format: "placeholderValue == 'Why (optional)'")).firstMatch
        XCTAssertTrue(why.waitForExistence(timeout: 10))
        why.tap()
        app.typeText("Blue")
        let keyboard = app.keyboards.firstMatch
        XCTAssertTrue(keyboard.waitForExistence(timeout: 10))
        let assistant = app.otherElements["SystemInputAssistantView"].firstMatch
        let move = app.buttons["Move"]
        for online in [false, true, false, true] {
            try mac.setRemote(online)
            eventually("Move availability and focused field", timeout: 40) {
                guard move.exists, move.isEnabled == online, keyboard.exists else { return false }
                let top = assistant.exists ? min(assistant.frame.minY, keyboard.frame.minY) : keyboard.frame.minY
                return why.frame.minY > 0 && why.frame.maxY <= top + 0.5
            }
            XCTAssertTrue(wait(for: why, "hasKeyboardFocus == true"))
            XCTAssertEqual(why.value as? String, "Blue")
        }
    }
}
