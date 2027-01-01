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
            ("gate:fr_1?card=fc_1", PageRoute("factory.gate", ["request": "fr_1", "card": "fc_1"])),
            ("howto:new", PageRoute("factory.howto")),
            ("howto:fb_1", PageRoute("factory.workflow", ["board": "fb_1"]))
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

    func testPaletteHasEachWorktreeAndFolderOnce() {
        let trees = [["repo": "/a", "path": "/a", "branch": "main"], ["repo": "/a", "path": "/a/.worktrees/x", "branch": "x"]]
            .compactMap { Worktree(.object($0.mapValues(JSONValue.string))) }
        let folders = ["/a", "/b"].map { PaletteFolder(path: $0, repo: true) }
        let entries = CommandPalette.entries(commands: [], sections: [], sidebar: false, worktrees: trees, folders: folders, rows: [PaletteWorktree(path: "/a", name: "a")])
        for path in ["/a", "/a/.worktrees/x", "/b"] {
            XCTAssertEqual(entries.filter { $0.id == PaletteAction.folder(.newSession, path).entryID }.count, 1)
        }
        XCTAssertFalse(entries.contains { $0.title == "Open in editor" })
    }

    func testPaletteFindsAWorktreeAmongManyAndKeepsTheOtherCommands() {
        let trees = (0..<40).compactMap { Worktree(.object(["repo": .string("/a"), "path": .string("/w/\($0)"), "branch": .string("topic-\($0)")])) }
        let entries = CommandPalette.entries(commands: [], sections: [], sidebar: false, worktrees: trees, rows: [PaletteWorktree(path: "/w/30", name: "topic-30")], current: "/w/35") + [PaletteEntry(id: "command:x", title: "Open the terminal settings", detail: "")]
        func found(_ text: String) -> [String] {
            PaletteRank.pick([], commands: entries.map(PaletteCommand.init), query: PaletteText(text).units, recents: [:]).map { $0.id }
        }
        XCTAssertEqual(Array(found("open terminal").prefix(4)), ["folder:terminal:/w/35", "folder:terminal:/w/30", "command:x", "folder:terminal:/w/0"])
        XCTAssertEqual(found("open terminal topic-3"), ["folder:terminal:/w/3"])
    }
}
