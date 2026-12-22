import Foundation
import XCTest

import CompanionKit

final class TranscriptWindowTests: XCTestCase {
    private func rows(_ count: Int, renamed: Int? = nil) throws -> [TranscriptRow] {
        let entries = (1...count).map { #"{"kind":"agent","id":"\#($0 == renamed ? "b" : "a")\#($0)","turn":\#($0),"text":"reply \#($0)"}"# }
        return try screenRows("[" + entries.joined(separator: ",") + "]")
    }

    private func screenRows(_ json: String) throws -> [TranscriptRow] {
        let entries = try JSONDecoder.clubmate.decode([TranscriptEntry].self, from: Data(json.utf8))
        return SessionScreen(entries: entries, session: AgentSession(id: "s", status: .done)).rows
    }

    func testTheBottomCountsTheTopInset() {
        XCTAssertTrue(TranscriptWindow.atBottom(offset: 8264, insetTop: 184, container: 573, content: 9022))
        XCTAssertFalse(TranscriptWindow.atBottom(offset: 8100, insetTop: 184, container: 573, content: 9022))
        XCTAssertTrue(TranscriptWindow.atBottom(offset: -733, insetTop: 733, container: 573, content: 24))
    }

    func testShowingAnOldRowDrawsFromAboveIt() throws {
        let rows = try rows(300)
        var window = TranscriptWindow()
        window.update(count: rows.count, atBottom: true)

        window.show(rows[290].id, in: rows)
        XCTAssertLessThanOrEqual(window.drawn(rows), 290)
        XCTAssertEqual(window.skip(rows), 240)

        window.show(rows[20].id, in: rows)
        XCTAssertLessThan(window.drawn(rows), 20)
        XCTAssertGreaterThan(window.drawn(rows), 0)
        window.update(count: rows.count, atBottom: false)
        XCTAssertLessThan(window.drawn(rows), 20)
    }
}
