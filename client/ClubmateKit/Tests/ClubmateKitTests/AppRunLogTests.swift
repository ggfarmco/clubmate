import Foundation
import XCTest

import ClubmateKit

final class AppRunLogTests: XCTestCase {
    func testNextLaunchKeepsThePreviousLogAndNamesAnUncleanEnd() throws {
        let dir = FileManager.default.temporaryDirectory.appending(path: "run-log-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }
        let started = Date(timeIntervalSince1970: 1_800_000_000)
        let first = AppRunLog(dir: dir, alive: { _ in false })
        first.write("ghostty", "config: before launch")
        XCTAssertNil(first.start(pid: 100, version: "0.0.166", now: started))
        first.voice(true, now: started.addingTimeInterval(5))
        first.writeNow("voice-capture", "capture start: system default microphone")

        let next = AppRunLog(dir: dir, alive: { _ in false })
        let crashed = try XCTUnwrap(next.start(pid: 200, version: "0.0.167", now: started.addingTimeInterval(60)))
        XCTAssertEqual(crashed.pid, 100)
        let unclean = AppRunLog.uncleanLine(crashed)
        XCTAssertTrue(unclean.contains("pid 100, 0.0.166"), unclean)
        XCTAssertTrue(unclean.contains("voice capture on"), unclean)
        let previous = try String(contentsOf: dir.appending(path: AppRunLog.previousName), encoding: .utf8)
        XCTAssertTrue(previous.contains("[voice-capture] capture start"), previous)
        XCTAssertTrue(previous.contains("[ghostty] config: before launch"), previous)
        XCTAssertTrue(previous.hasSuffix("ended without a clean quit; last main-thread heartbeat 2027-01-15T08:00:05.000Z, last background heartbeat 2027-01-15T08:00:00.000Z, voice capture on\n"), previous)

        next.end()
        XCTAssertFalse(FileManager.default.fileExists(atPath: dir.appending(path: AppRunLog.markerName).path(percentEncoded: false)))
        XCTAssertNil(AppRunLog(dir: dir, alive: { _ in false }).start(pid: 300, version: "0.0.167"))
        let clean = try String(contentsOf: dir.appending(path: AppRunLog.previousName), encoding: .utf8)
        XCTAssertTrue(clean.hasSuffix("[run] quit\n"), clean)
    }
}

final class CrashNoticeTextTests: XCTestCase {
    func testMessageNamesTheDayOnlyWhenItWasNotTodayAndVoiceCapture() {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        let heartbeat = Date(timeIntervalSince1970: 1_800_000_000)
        let marker = AppRunLog.Marker(pid: 1, version: "0.0.166", started: heartbeat, heartbeat: heartbeat, alive: nil, voice: true)
        let today = CrashNoticeText.message(marker, now: heartbeat.addingTimeInterval(60), calendar: calendar)
        let later = CrashNoticeText.message(marker, now: heartbeat.addingTimeInterval(3 * 86_400), calendar: calendar)
        XCTAssertTrue(today.hasSuffix(", with voice capture on."), today)
        XCTAssertGreaterThan(later.count, today.count)
    }
}
