import XCTest

import ClubmateProtocol

final class MessageTimeTests: XCTestCase {
    func testLabelNamesTheDayOnlyWhenItIsNotToday() throws {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = try XCTUnwrap(TimeZone(identifier: "Europe/Warsaw"))
        let locale = Locale(identifier: "en_GB")
        let now = try XCTUnwrap(MessageTime.parse("2026-12-14T10:41:00Z"))
        let label = { (at: String) in MessageTime.label(try XCTUnwrap(MessageTime.parse(at)), now: now, calendar: calendar, locale: locale) }

        XCTAssertEqual(try label("2026-12-14T07:05:00Z"), "8:05")
        XCTAssertEqual(try label("2026-12-13T22:30:00Z"), "Yesterday, 23:30")
        XCTAssertEqual(try label("2026-12-02T09:00:00Z"), "2 Dec, 10:00")
        XCTAssertEqual(try label("2025-12-02T09:00:00Z"), "2 Dec 2025, 10:00")
        XCTAssertNil(MessageTime.parse("soon"))
    }
}
