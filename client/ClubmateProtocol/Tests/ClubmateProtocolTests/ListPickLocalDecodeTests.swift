import Foundation
import XCTest

import ClubmateProtocol

final class ListPickLocalDecodeTests: XCTestCase {

    private func node(_ type: String, _ extra: String) throws -> SDUINode {
        let json = #"{"type": "\#(type)", "id": "n", "props": {"items": []\#(extra)}}"#
        return try JSONDecoder().decode(SDUINode.self, from: Data(json.utf8))
    }

    func testListAndTreeReadPickLocalAndDefaultToFalse() throws {
        XCTAssertTrue(try node("list", #", "pickLocal": true"#).pickLocal)
        XCTAssertTrue(try node("tree", #", "pickLocal": true"#).pickLocal)
        XCTAssertFalse(try node("list", "").pickLocal)
        XCTAssertFalse(try node("tree", #", "pickLocal": false"#).pickLocal)
    }
}
