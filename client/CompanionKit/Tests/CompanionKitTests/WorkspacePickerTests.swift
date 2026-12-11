import Foundation
import XCTest

import ClubmateProtocol
import CompanionKit

final class WorkspacePickerTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    func testActivityDecodesWithDefaultsAndOldPayloadsHaveNone() throws {
        let list = try JSONDecoder.clubmate.decode([Workspace].self, from: Data(#"[{"id":"a","name":"shop","activity":{"needsYou":2,"lastActiveAt":"2026-11-23T08:38:00Z"}},{"id":"b","name":"old"}]"#.utf8))

        XCTAssertEqual(list[0].activity, Workspace.Activity(needsYou: 2, running: 0, failed: 0, lastActiveAt: Date.parseRFC3339("2026-11-23T08:38:00Z")))
        XCTAssertNil(list[1].activity)
    }

    func testAMacWithoutActivityFallsBackToTheSessionCount() {
        let list = [Workspace(id: "a", name: "a"), Workspace(id: "b", name: "b")]

        XCTAssertEqual(WorkspaceSummary.of(list) { $0.id == "a" ? 3 : 0 }, WorkspaceSummary(needsYou: 3))
    }
}
