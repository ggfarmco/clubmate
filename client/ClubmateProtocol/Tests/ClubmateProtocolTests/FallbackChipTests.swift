import Foundation
import XCTest

import ClubmateProtocol

final class FallbackChipTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    func testADeadlineAheadCountsMinutes() {
        let fallback = SDUIBoardFallback(who: "Fable (model)", deadline: now.addingTimeInterval(42 * 60))

        XCTAssertEqual(fallback.chip(now: now), "42 min → Fable (model)")
    }

    func testAPausedTimerShowsWhatIsLeft() {
        let fallback = SDUIBoardFallback(who: "Fable (model)", deadline: now.addingTimeInterval(5), paused: true, left: 2520)

        XCTAssertEqual(fallback.chip(now: now), "42 min left, paused")
    }

    func testAPastDeadlineReadsNow() {
        let fallback = SDUIBoardFallback(who: "the Analyst", deadline: now.addingTimeInterval(-90))

        XCTAssertEqual(fallback.chip(now: now), "now → the Analyst")
    }

    func testAnHourAndAMinuteRoundUp() {
        XCTAssertEqual(SDUIBoardFallback(who: "x", deadline: now.addingTimeInterval(80 * 60 + 10)).chip(now: now), "1 h 21 min → x")
        XCTAssertEqual(SDUIBoardFallback(who: "x", deadline: now.addingTimeInterval(3 * 3600)).chip(now: now), "3 h → x")
    }

    func testTheUsageLimitHoldsTheTimer() {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        let from = Date(timeIntervalSince1970: 1_800_000_000 + 3600)
        let fallback = SDUIBoardFallback(who: "Fable (model)", deadline: now.addingTimeInterval(60), waitsForLimit: from)

        XCTAssertEqual(fallback.chip(now: now, calendar: calendar), "fallback waits for the limit · from 09:00")
    }

    func testNoTimerShowsWhoAsSent() {
        XCTAssertEqual(SDUIBoardFallback(who: "no fallback").chip(now: now), "no fallback")
    }
}
