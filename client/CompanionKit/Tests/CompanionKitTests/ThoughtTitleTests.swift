import Foundation
import XCTest

import CompanionKit

final class ThoughtTitleTests: XCTestCase {
    func testAThoughtThatArrivesWholeCountsFromItsSince() throws {
        let json = "[" + [
            #"{"kind":"thought","id":"th","turn":1,"text":"hmm","since":"2026-12-22T10:00:00Z","at":"2026-12-22T10:00:08Z"}"#,
            #"{"kind":"agent","id":"a1","turn":1,"text":"Done.","at":"2026-12-22T10:00:08Z"}"#,
        ].joined(separator: ",") + "]"
        let entries = try JSONDecoder.clubmate.decode([TranscriptEntry].self, from: Data(json.utf8))
        let rows = SessionScreen(entries: entries, session: AgentSession(id: "s", status: .done)).rows
        let titles = rows.compactMap { row -> String? in
            if case .thought(_, _, let title, _) = row { title } else { nil }
        }
        XCTAssertEqual(titles, ["Thought for 8 s"])
    }
}
