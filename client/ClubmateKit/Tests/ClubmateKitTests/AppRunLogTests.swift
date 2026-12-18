import Foundation
import XCTest

import ClubmateKit

final class AppRunLogTests: XCTestCase {
    func testNextLaunchKeepsThePreviousLogAndNamesAnUncleanEnd() throws {
        let dir = FileManager.default.temporaryDirectory.appending(path: "run-log-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }
        let started = Date(timeIntervalSince1970: 1_800_000_000)
        let crashed = AppRunLog(dir: dir, alive: { _ in false })
        crashed.write("ghostty", "config: before launch")
        XCTAssertNil(crashed.start(pid: 100, version: "0.0.166", now: started))
        crashed.voice(true, now: started.addingTimeInterval(5))
        crashed.writeNow("voice-capture", "capture start: system default microphone")

        let next = AppRunLog(dir: dir, alive: { _ in false })
        let unclean = try XCTUnwrap(next.start(pid: 200, version: "0.0.167", now: started.addingTimeInterval(60)))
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
