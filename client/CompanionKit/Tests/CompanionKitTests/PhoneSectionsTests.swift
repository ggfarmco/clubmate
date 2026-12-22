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

    func testMoreListsAPhoneSection() throws {
        let raw = #"[{"id":"cron","title":"Cron","icon":"clock","order":35,"scope":"workspace","plugin":"cron"},{"id":"secrets.audit","title":"Secrets audit","icon":"key","order":39,"scope":"workspace","plugin":"secrets","rail":false,"phone":true},{"id":"agents.gates","title":"Gates","icon":"checkmark.shield","order":38,"scope":"workspace","plugin":"agents","rail":false}]"#

        XCTAssertEqual(PhoneSections.more(try JSONDecoder().decode([SectionInfo].self, from: Data(raw.utf8))).map(\.id), ["cron", "secrets.audit"])
    }
}

final class PushedPageTests: XCTestCase {
    private func sidebar(_ tree: SDUINode) -> SlotView {
        SlotView(workspaceId: "w", slot: "factory.sidebar", owner: "factory", rev: 1, tree: tree)
    }

    private func list(selected: String?) -> SlotView {
        sidebar(SDUINode(type: "tree", id: "pages", props: selected.map { ["selected": .string($0)] } ?? [:]))
    }

    func testAPushedPageShowsOnlyWhileTheSidebarSelectsIt() {
        XCTAssertTrue(PhoneSections.pageReady("card:fc_1", sidebar: list(selected: "card:fc_1")))
        XCTAssertFalse(PhoneSections.pageReady("card:fc_1", sidebar: list(selected: "board:fb_1")))
        XCTAssertFalse(PhoneSections.pageReady("card:fc_1", sidebar: list(selected: nil)))
        XCTAssertFalse(PhoneSections.pageReady("card:fc_1", sidebar: nil))
        XCTAssertTrue(PhoneSections.pageReady("card:fc_1", sidebar: sidebar(SDUINode(type: "empty"))))
    }
}
