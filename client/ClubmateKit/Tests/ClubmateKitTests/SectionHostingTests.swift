import Foundation
import XCTest

import ClubmateKit

final class SectionHostingTests: XCTestCase {
    private func sections(_ json: String) throws -> [SectionInfo] {
        try JSONDecoder().decode([SectionInfo].self, from: Data(json.utf8))
    }

    func testRailKeysFollowTheRailAndSkipHostedSections() throws {
        let all = try sections(#"""
        [{"id":"files","title":"Files","icon":"","order":10,"scope":"workspace","plugin":"files"},
         {"id":"alpha","title":"Alpha","icon":"","order":15,"scope":"workspace","plugin":"alpha","host":"files"},
         {"id":"agents","title":"Agents","icon":"","order":20,"scope":"workspace","plugin":"agents"}]
        """#)

        XCTAssertEqual(SectionHosting.railKeys(all), ["files": "⌘1", "agents": "⌘2"])
    }
}
