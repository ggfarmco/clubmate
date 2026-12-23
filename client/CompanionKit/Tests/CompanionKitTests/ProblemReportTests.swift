import Foundation
import XCTest

@testable import CompanionKit

@MainActor
final class ProblemReportTests: XCTestCase {
    private var dir: URL!

    override func setUp() {
        dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
    }

    override func tearDown() {
        try? FileManager.default.removeItem(at: dir)
    }

    private func queue() -> ActionQueue {
        ActionQueue(file: dir.appending(path: "queue.json"), reports: dir.appending(path: "reports"))
    }

    private func folder(_ id: String) -> URL {
        dir.appending(path: "reports").appending(path: id)
    }

    private let files = [
        ReportFile(name: "phone/events.log", data: Data("state online".utf8), checked: true),
        ReportFile(name: "phone/outbox.json", data: Data("[]".utf8), checked: false, note: "contains what you typed"),
    ]

    func testQueuedReportSurvivesARelaunchAndSendsItsFiles() async throws {
        let item = try queue().enqueueReport(computer: "m", text: "Can't connect", files: files, mac: true)
        XCTAssertTrue(FileManager.default.fileExists(atPath: folder(item.id).path))

        let relaunched = queue()
        let runner = ReportRunner()
        _ = await relaunched.flush(computer: "m", runner: runner, supports: { _ in false })

        XCTAssertEqual(runner.sent.count, 1)
        XCTAssertEqual(runner.sent.first?.text, "Can't connect")
        XCTAssertEqual(runner.sent.first?.mac, true)
        XCTAssertEqual(runner.sent.first?.requestId, item.id)
        XCTAssertEqual(runner.sent.first?.files.map(\.name), ["phone/events.log"])
        XCTAssertEqual(runner.sent.first?.files.map(\.data), [Data("state online".utf8)])
        XCTAssertTrue(relaunched.items.isEmpty)
        XCTAssertEqual(relaunched.notes.map(\.text), ["Problem report sent"])
        XCTAssertEqual(relaunched.notes.map(\.detail), ["r-1"])
        XCTAssertFalse(FileManager.default.fileExists(atPath: folder(item.id).path))
    }

}

final class ReportRunner: CommandRunner {
    var failures: [any Error]
    let reports: Bool
    private(set) var sent: [(text: String, mac: Bool, files: [(name: String, data: Data)], requestId: String)] = []

    init(failures: [any Error] = [], reports: Bool = true) {
        self.failures = failures
        self.reports = reports
    }

    var dedupes: Bool { true }
    var macName: String { "Mac Studio" }

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        .object([:])
    }

    func report(text: String, mac: Bool, files: [(name: String, data: Data)], requestId: String) async throws -> String {
        sent.append((text, mac, files, requestId))
        if !failures.isEmpty { throw failures.removeFirst() }
        return "r-\(sent.count)"
    }
}
