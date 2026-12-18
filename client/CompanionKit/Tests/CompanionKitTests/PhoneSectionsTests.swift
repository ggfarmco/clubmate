import XCTest

import CompanionKit

final class PhoneSectionsTests: XCTestCase {

    func testMoreHidesPhoneFalse() throws {
        func section(_ id: String, _ extra: String = "") throws -> SectionInfo {
            let json = #"{"id":"\#(id)","title":"\#(id)","icon":"bolt","order":30,"scope":"workspace","plugin":"\#(id)"\#(extra)}"#
            return try JSONDecoder().decode(SectionInfo.self, from: Data(json.utf8))
        }
        let sections = [try section("cron"), try section("hooks", #","phone":false"#), try section("triggers", #","phone":true"#)]

        XCTAssertEqual(PhoneSections.more(sections).map(\.id), ["cron", "triggers"])
    }
}
