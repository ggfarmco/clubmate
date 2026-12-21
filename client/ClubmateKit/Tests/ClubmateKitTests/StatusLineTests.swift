import XCTest

import ClubmateKit

final class StatusLineTests: XCTestCase {
    func testPartsGiveWayInOrder() {
        XCTAssertEqual(StatusRoom.allCases, [.full, .usageShort, .pairIcon, .awakeIcon, .noUsage, .noPair, .keysShort, .nameCut, .needsIcon, .noName])
        XCTAssertEqual(StatusRoom.allCases.map { StatusLine.needs(2, room: $0) }, Array(repeating: "2 need you", count: 8) + ["2", "2"])
    }

    func testNameKeeps96BeforeItGoes() {
        XCTAssertEqual(StatusLine.name(400, room: .keysShort), 320...320)
        XCTAssertEqual(StatusLine.name(400, room: .nameCut), 96...320)
        XCTAssertEqual(StatusLine.name(60, room: .needsIcon), 60...60)
        XCTAssertNil(StatusLine.name(60, room: .noName))
    }

    func testOneNeedsYou() {
        XCTAssertEqual(StatusLine.needsLabel(1), "1 needs you")
    }
}
