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

    func testAnUnknownToneIsNeutralAndABadCardIsSkipped() throws {
        let json = """
        {"type": "board", "id": "b", "props": {"selected": "a"}, "children": [
          {"type": "boardColumn", "id": "c", "props": {"title": "Needs you", "kind": "needsYou", "count": 2, "more": 1,
            "groups": [{"id": "g", "title": "QA", "count": 3, "queued": 2}],
            "cards": [
              {"id": "a", "number": 7, "title": "Fix it", "state": "QA · working", "tone": "purple", "dots": ["done", "bogus", "here"], "marks": ["draft"], "activity": "factory:page/a", "note": "runs on Studio"},
              {"title": "no id", "state": "x"}
            ]}}
        ]}
        """
        let node = try JSONDecoder().decode(SDUINode.self, from: Data(json.utf8))

        let column = try XCTUnwrap(node.board()?.columns.first)

        XCTAssertEqual(column.cards.map(\.id), ["a"])
        XCTAssertEqual(column.cards[0].tone, .neutral)
        XCTAssertEqual(column.cards[0].dots, [.done, .here])
        XCTAssertEqual(column.cards[0].activity, "factory:page/a")
        XCTAssertEqual(column.groups, [SDUIBoardGroup(id: "g", title: "QA", count: 3, queued: 2)])
        XCTAssertEqual(column.more, 1)
        XCTAssertFalse(column.rail)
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
