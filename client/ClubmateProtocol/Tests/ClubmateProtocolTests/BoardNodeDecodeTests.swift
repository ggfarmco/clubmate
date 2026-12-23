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
