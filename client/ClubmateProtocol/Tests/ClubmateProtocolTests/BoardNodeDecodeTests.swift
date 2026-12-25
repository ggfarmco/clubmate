import Foundation
import XCTest

import ClubmateProtocol

final class BoardNodeDecodeTests: XCTestCase {
    func testDecodesTheGalleryFixture() throws {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Clubmate/SDUI/GalleryFixture.json")
        let root = try JSONDecoder().decode(SDUINode.self, from: Data(contentsOf: url))
        let node = try XCTUnwrap(root.firstNode { $0.type == "board" })

        let board = try XCTUnwrap(node.board())

        XCTAssertEqual(board.columns.map(\.kind), ["needsYou", "backlog", "inProgress", "blocked", "done"])
        let needs = board.columns[0]
        XCTAssertEqual(needs.id, "gallery-board/needs")
        XCTAssertEqual(needs.count, needs.cards.count + needs.more)
        XCTAssertEqual(needs.cards.first?.tone, .warning)
        XCTAssertEqual(needs.cards.last?.tone, .neutral)
        XCTAssertNotNil(needs.cards.first?.fallback)
        XCTAssertTrue(board.columns.contains { $0.rail })
        XCTAssertFalse(board.columns.flatMap(\.groups).isEmpty)
        XCTAssertEqual(board.selected, needs.cards.first?.id)
        XCTAssertEqual(board.focusColumn, needs.id)
    }

    func testANewClientReadsThePartsOfAQuestion() throws {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("StoreContract/Fixtures/sdui-ask.json")
        let root = try JSONDecoder().decode(SDUINode.self, from: Data(contentsOf: url))

        XCTAssertEqual(root.keyEntries().map(\.keys), [["t"], ["j", "k"]])
        XCTAssertEqual(root.bool("quiet"), true)
        let form = try XCTUnwrap(root.firstNode { $0.newest.type == "ask" }?.newest.askForm)
        XCTAssertEqual(form.id, "page/answer/q1")
        XCTAssertEqual(form.string("action"), "answerSend")
        XCTAssertEqual(form.children.map(\.type), ["text", "choice", "button"])
        let words = try XCTUnwrap(root.firstNode { $0.menuWords != nil }?.menuWords)
        XCTAssertEqual([words.label, words.detail, words.group], ["Cards from automation", "4 of 20 today", "board"])
        XCTAssertEqual(words.checked, true)
        let cards = try XCTUnwrap(root.firstNode { $0.type == "board" }?.board()?.columns.first?.cards)
        XCTAssertEqual([cards[0].ask, cards[0].by, cards[0].rule, cards[0].act, cards[0].stuck], ["When does the box go out?", "Dev-1", "you decide", "Answer", nil])
        XCTAssertEqual(cards[1].stuck, "checks failed twice")
    }
}

private extension SDUINode {
    func firstNode(where match: (SDUINode) -> Bool) -> SDUINode? {
        if match(self) { return self }
        for child in children {
            if let found = child.firstNode(where: match) { return found }
        }
        return nil
    }
}
