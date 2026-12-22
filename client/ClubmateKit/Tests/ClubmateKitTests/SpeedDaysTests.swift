import Foundation
import os
import XCTest

@testable import ClubmateKit

final class SpeedDaysTests: XCTestCase {
    private var folder: URL!
    private let clock = OSAllocatedUnfairLock(initialState: SpeedDaysTests.day("2026-12-20", hour: 12))

    static let repo = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()

    override func setUp() {
        folder = FileManager.default.temporaryDirectory.appending(path: "speed-\(UUID().uuidString)")
    }

    override func tearDown() {
        try? FileManager.default.removeItem(at: folder)
    }

    private static func day(_ name: String, hour: Int) -> Date {
        try! Date("\(name)T\(String(format: "%02d", hour)):00:00Z", strategy: .iso8601)
    }

    private func days(failed: @escaping @Sendable (String) -> Void = { _ in }) -> SpeedDays {
        let clock = clock
        return SpeedDays(folder: folder, version: "1.0.0", now: { clock.withLock { $0 } }, failed: failed)
    }

    private func file(_ day: String) -> URL { folder.appending(path: day + ".json") }

    private func rows(_ day: String) throws -> [String: Int] {
        let saved = try JSONDecoder().decode(SpeedDay.self, from: Data(contentsOf: file(day)))
        return Dictionary(uniqueKeysWithValues: saved.rows.map { ($0.action, $0.count ?? $0.buckets?.values.reduce(0, +) ?? 0) })
    }

    func testANewRunGoesOnInTheSameFile() throws {
        for _ in 0..<2 {
            let days = days()
            days.add([.time("input", 100), .count("screen.wiki.left")], level: 1)
            try days.write()
        }
        XCTAssertEqual(try rows("2026-12-20"), ["input": 2, "screen.wiki.left": 2])
        let mode = try FileManager.default.attributesOfItem(atPath: file("2026-12-20").path(percentEncoded: false))[.posixPermissions] as? Int
        XCTAssertEqual(mode, 0o600)
    }

    func testSamplesGoToTheUTCDayOfTheirDrainAlsoWhenTheClockGoesBack() throws {
        let days = days()
        for day in ["2026-12-20", "2026-12-21", "2026-12-20"] {
            clock.withLock { $0 = Self.day(day, hour: 1) }
            days.add([.time("input", 100)], level: 0)
            try days.write()
        }
        XCTAssertEqual(try rows("2026-12-20"), ["input": 2])
        XCTAssertEqual(try rows("2026-12-21"), ["input": 1])
    }

    func testADamagedFileOfTodayIsReplacedAndReported() throws {
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        try Data("{\"v\":1".utf8).write(to: file("2026-12-20"))
        let reported = OSAllocatedUnfairLock(initialState: 0)
        let days = days { _ in reported.withLock { $0 += 1 } }
        days.add([.time("input", 100)], level: 0)
        try days.write()
        XCTAssertEqual(try rows("2026-12-20"), ["input": 1])
        XCTAssertEqual(reported.withLock { $0 }, 1)
    }

    func testFilesLiveNinetyDays() throws {
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        for day in ["2026-09-20", "2026-09-21"] { try Data("{}".utf8).write(to: file(day)) }
        _ = days()
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: folder.path(percentEncoded: false)), ["2026-09-21.json"])
    }

    func testTheFirstStartOfAVersionIsKnownFromTheFiles() throws {
        let days = days()
        days.add([.time("start.window.first", 900)], level: 0)
        try days.write()
        clock.withLock { $0 = Self.day("2026-12-25", hour: 1) }
        let later = self.days()
        XCTAssertTrue(later.hasStart(of: "1.0.0"))
        XCTAssertFalse(later.hasStart(of: "1.0.1"))
    }

    func testTheSharedFixtureRoundTrips() throws {
        let day = try JSONDecoder().decode(SpeedDay.self, from: Data(contentsOf: Self.repo.appending(path: "pkg/metrics/testdata/day.json")))
        XCTAssertEqual(day.rows.last?.buckets, [52: 14, 53: 9])
        XCTAssertEqual(try JSONDecoder().decode(SpeedDay.self, from: JSONEncoder().encode(day)), day)
    }
}

@MainActor
final class SpeedRecorderTests: XCTestCase {
    func testQuitWritesWhatTheMainThreadHolds() throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: "speed-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: folder) }
        let recorder = SpeedRecorder(folder: folder, version: "1.0.0")
        recorder.add([.time("input", 100)])
        recorder.quit()
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: folder.path(percentEncoded: false)).count, 1)
    }

    func testLevels() {
        for (load, want) in [(6.9, 0), (7, 1), (29, 1), (30, 2)] {
            XCTAssertEqual(SpeedRecorder.level(load: load, cores: 10, thermal: .nominal, lowPower: false), want)
        }
        XCTAssertEqual(SpeedRecorder.level(load: 0, cores: 10, thermal: .serious, lowPower: false), 3)
        XCTAssertEqual(SpeedRecorder.level(load: 0, cores: 10, thermal: .nominal, lowPower: true), 3)
    }

    func testTheNamesAreThoseOfTheSharedList() throws {
        let shared = try JSONDecoder().decode([String].self, from: Data(contentsOf: SpeedDaysTests.repo.appending(path: "pkg/metrics/actions.json")))
        XCTAssertEqual(SpeedAction.all.sorted(), shared.sorted())
    }

    func testProcessStart() throws {
        let start = try XCTUnwrap(ProcessStart.date())
        XCTAssertLessThan(start, Date())
        XCTAssertNil(ProcessStart.elapsed(since: Date(timeIntervalSince1970: 100), to: Date(timeIntervalSince1970: 99)))
        XCTAssertNil(ProcessStart.elapsed(since: Date(timeIntervalSince1970: 100), to: Date(timeIntervalSince1970: 701)))
    }
}
