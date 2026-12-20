import XCTest

import ClubmateKit
import ClubmateProtocol

final class SDUIBoardCursorTests: XCTestCase {
    private func card(_ id: String, group: String? = nil) -> SDUIBoardCard {
        SDUIBoardCard(id: id, title: id, state: "QA · working", group: group)
    }

    private var board: SDUIBoard {
        SDUIBoard(selected: "b", columns: [
            SDUIBoardColumn(id: "needs", title: "Needs you", kind: "needsYou", count: 2, cards: [card("a"), card("b")]),
            SDUIBoardColumn(id: "prog", title: "In progress", kind: "inProgress", count: 3, groups: [SDUIBoardGroup(id: "qa", title: "QA"), SDUIBoardGroup(id: "dev", title: "Developer")], cards: [card("c", group: "dev"), card("d", group: "qa"), card("e")]),
            SDUIBoardColumn(id: "empty", title: "Blocked", kind: "blocked", count: 0, rail: true),
        ])
    }

    func testStartsOnTheSelectedCard() {
        let cursor = SDUIBoardCursor(board)

        XCTAssertEqual(cursor.column, "needs")
        XCTAssertEqual(cursor.card, "b")
    }

    func testJKHLWalkTheColumnsInTheOrderTheyAreDrawn() {
        var cursor = SDUIBoardCursor(board)

        cursor.move(.up, in: board)
        XCTAssertEqual(cursor.card, "a")
        cursor.move(.up, in: board)
        XCTAssertEqual(cursor.card, "a")
        cursor.move(.right, in: board)
        XCTAssertEqual(cursor.column, "prog")
        XCTAssertEqual(cursor.card, "e")
        cursor.move(.down, in: board)
        XCTAssertEqual(cursor.card, "d")
        cursor.move(.down, in: board)
        XCTAssertEqual(cursor.card, "c")
        cursor.move(.right, in: board)
        XCTAssertEqual(cursor.column, "empty")
        XCTAssertNil(cursor.card)
        cursor.move(.right, in: board)
        XCTAssertEqual(cursor.column, "empty")
    }

    func testEnteringAColumnTakesItsFirstDrawnCardAndKeepsTheCardOfTheCurrentOne() {
        var cursor = SDUIBoardCursor(board)

        cursor.enter("needs", in: board)
        XCTAssertEqual(cursor.card, "b")
        cursor.enter("prog", in: board)
        XCTAssertEqual(cursor.column, "prog")
        XCTAssertEqual(cursor.card, "e")
        cursor.enter("empty", in: board)
        XCTAssertEqual(cursor.column, "empty")
        XCTAssertNil(cursor.card)
    }

    func testACursorOnAGoneCardFallsBackToTheColumnsFirst() {
        var cursor = SDUIBoardCursor(board)
        cursor.move(.right, in: board)
        let smaller = SDUIBoard(columns: [SDUIBoardColumn(id: "prog", title: "In progress", kind: "inProgress", count: 1, cards: [card("z")])])

        XCTAssertEqual(cursor.resolved(in: smaller).card, "z")
    }
}
