import XCTest

@testable import ClubmateKit
import ClubmateProtocol

@MainActor
final class WindowShellTests: XCTestCase {
    func testAPageSlotKeepsTheWholePageIDAndASessionSlotDropsItsTail() {
        XCTAssertEqual(WindowShell.activity(ofSlot: "agents.view/page/ask:agt_1/ask-2"), "agents:page/ask:agt_1/ask-2")
        XCTAssertEqual(WindowShell.activity(ofSlot: "agents.view/session/agt_1/composer"), "agents:session/agt_1")
    }

    func testFactoryFormsAndWorkflowAddresses() {
        let board = "factory:page/board:fb_1"
        XCTAssertEqual(PageAddress.route(of: FactorySection.newCard(on: board)), PageRoute("factory.idea", ["board": "fb_1"]))
        XCTAssertEqual(PageAddress.route(of: FactorySection.newCard(on: "factory:page/needs")), PageRoute("factory.idea"))
        for (local, page) in [
            ("needs", PageRoute("factory.needs")),
            ("link", PageRoute("factory.link")),
            ("gate:fr_1?card=fc_1", PageRoute("factory.gate", ["request": "fr_1", "card": "fc_1"])),
            ("howto:new", PageRoute("factory.howto")),
            ("howto:fb_1", PageRoute("factory.workflow", ["board": "fb_1"])),
            ("move:new", PageRoute("factory.server")),
            ("server:fb_1", PageRoute("factory.server", ["board": "fb_1"]))
        ] {
            XCTAssertEqual(PageAddress.route(of: "factory:page/" + local), page)
        }
    }
}

extension WindowShellTests {
    func testSessionKeysUseClientOrder() {
        let ids = ["agt_b", "agt_c", "agt_a"]
        XCTAssertEqual(AgentsKeys.cycle(ids, from: "agt_a", by: 1), "agt_b")
        XCTAssertEqual(AgentsKeys.cycle(ids, from: "agt_b", by: -1), "agt_a")
        XCTAssertEqual(AgentsKeys.cycle(ids, from: "closed", by: -1), "agt_a")
        XCTAssertEqual(AgentsKeys.cycle(ids, from: nil, by: 1), "agt_b")
        XCTAssertNil(AgentsKeys.cycle([], from: nil, by: 1))
    }

    func testPaletteIncludesFoldersWithNoSessionOnce() {
        let folders = ["/a", "/b"].map { PaletteFolder(path: $0, repo: true) }
        let entries = CommandPalette.entries(commands: [], sections: [], sidebar: false, folders: folders, rows: [PaletteWorktree(path: "/b", name: "b")])
        for folder in folders {
            XCTAssertEqual(entries.filter { $0.id == PaletteAction.folder(.newSession, folder.path).entryID }.count, 1)
        }
    }
}
