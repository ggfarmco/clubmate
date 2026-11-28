import XCTest

import ClubmateKit

final class TreeSelectionTests: XCTestCase {
    func testTheRowYouCameFromHoldsTheSelectionElseTheHomeRow() {
        let rows = [
            TreeSelection.Row(id: "mirror:a", target: "a", mirror: true),
            TreeSelection.Row(id: "b", target: "b", mirror: false),
            TreeSelection.Row(id: "a", target: "a", mirror: false),
        ]
        XCTAssertEqual(TreeSelection.primary(rows, selected: "a", origin: "mirror:a"), "mirror:a")
        XCTAssertEqual(TreeSelection.primary(rows, selected: "a", origin: "b"), "a")
        XCTAssertEqual(TreeSelection.primary(rows, selected: "a", origin: nil), "a")
        XCTAssertNil(TreeSelection.primary(rows, selected: nil, origin: "a"))
    }
}
