import Foundation
import SQLite3
import XCTest
import ClubmateClient
import ClubmateProtocol
@testable import CompanionKit

@MainActor
final class ProblemReportTests: XCTestCase {
    func testImportNeverConsumesANewDraft() async throws {
        let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        let folder = dir.appending(path: "reports/old/phone")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let file = dir.appending(path: "queue.json")
        let old = #"{"items":[{"kind":"report","computer":"m","id":"old","workspace":"","session":"","title":"Problem report","text":"Earlier","reportFiles":["phone/screenshot.jpg"],"reportMac":true}],"notes":[]}"#
        try Data(old.utf8).write(to: file)
        let jpeg = Data([255, 216, 255, 217])
        try jpeg.write(to: folder.appending(path: "screenshot.jpg"))
        let draft = ReportDraft(text: "New", files: [ReportFile(name: ProblemReport.screenshotName, data: Data("new image".utf8))], mac: false)
        let drafts = dir.appending(path: "report-drafts")
        try ReportDrafts(folder: drafts).save(draft, for: "m")
        let queue = PreviousQueue(file: file, reports: dir.appending(path: "reports"))
        XCTAssertEqual(queue.old.map { $0["text"]?.stringValue }, ["Earlier"])
        let storage = try Storage(folder: dir.appending(path: "screens"), fold: ScreenFold.fold)
        let db = dir.appending(path: "screens/kept.db")
        func reject(_ statement: String) throws {
            var handle: OpaquePointer?
            guard sqlite3_open_v2(db.path, &handle, SQLITE_OPEN_READWRITE, nil) == SQLITE_OK else { throw NotSaved() }
            defer { sqlite3_close(handle) }
            let sql = statement.isEmpty ? "DROP TRIGGER refuse" :
                "CREATE TRIGGER refuse BEFORE \(statement) ON legacy BEGIN SELECT RAISE(ABORT, 'refused'); END"
            XCTAssertEqual(sqlite3_exec(handle, sql, nil, nil, nil), SQLITE_OK)
        }
        try reject("INSERT")
        do {
            try await LegacyImport(storage: storage).run(queue.old, drafts: nil)
            XCTFail("Import succeeded despite a refused write")
        } catch {}
        XCTAssertEqual(PreviousQueue(file: file, reports: nil).old.count, 1)
        XCTAssertEqual(try Data(contentsOf: folder.appending(path: "screenshot.jpg")), jpeg)
        try reject("")
        for _ in 0..<2 { try await LegacyImport(storage: storage).run(queue.old, drafts: nil) }
        let kept = try await storage.unsent(of: "m")
        XCTAssertTrue(kept.actions.isEmpty)
        XCTAssertEqual(kept.older.map(\.text), ["Earlier"])
        try queue.imported(queue.old)
        XCTAssertTrue(PreviousQueue(file: file, reports: nil).old.isEmpty)
        let reopened = try Storage(folder: dir.appending(path: "screens"), fold: ScreenFold.fold)
        let previous = PreviousQueue(file: file, reports: dir.appending(path: "reports"))
        try await previous.cleanDismissed(in: reopened)
        let before = try await BeforeUpdate.open(reopened)
        XCTAssertEqual(before.entries.count, 1)
        let entry = try XCTUnwrap(before.entries.first)
        let name = ProblemReport.screenshotName
        XCTAssertEqual(entry.reportFiles, [name])
        let url = try XCTUnwrap(previous.attachment(name, of: entry))
        XCTAssertEqual(try Data(contentsOf: url), jpeg)
        var invalid = entry
        invalid.reportFiles = ["../queue.json", "phone/other"]
        try FileManager.default.createSymbolicLink(at: folder.appending(path: "other"), withDestinationURL: file)
        XCTAssertNil(previous.attachment("../queue.json", of: invalid))
        XCTAssertNil(previous.attachment("phone/other", of: invalid))
        try reject("UPDATE")
        do {
            try await previous.dismiss(entry, from: before)
            XCTFail("Dismiss succeeded despite a refused write")
        } catch {}
        XCTAssertEqual(before.entries, [entry])
        XCTAssertEqual(try Data(contentsOf: url), jpeg)
        try reject("")
        try await previous.dismiss(entry, from: before)
        XCTAssertFalse(FileManager.default.fileExists(atPath: folder.path))
        try await LegacyImport(storage: reopened).run(kept.older.compactMap(\.args), drafts: nil)
        let after = try await reopened.unsent(of: "m")
        XCTAssertTrue(after.isEmpty)
        // A stop after committing Delete can leave the old directory behind.
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        try jpeg.write(to: url)
        let other = dir.appending(path: "reports/other")
        try FileManager.default.createDirectory(at: other, withIntermediateDirectories: true)
        let next = try Storage(folder: dir.appending(path: "screens"), fold: ScreenFold.fold)
        try await previous.cleanDismissed(in: next)
        XCTAssertFalse(FileManager.default.fileExists(atPath: folder.path))
        XCTAssertTrue(FileManager.default.fileExists(atPath: other.path))
        let restarted = ReportDrafts(folder: drafts)
        XCTAssertEqual(try restarted.load("m"), draft)
        let again = try restarted.save(ReportDraft(text: draft.text, files: draft.files, mac: false), for: "m")
        XCTAssertEqual(again.id, draft.id)
        try restarted.clear("m", matching: "earlier")
        XCTAssertEqual(try restarted.load("m"), draft)
    }
}
