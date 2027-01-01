import Foundation
import XCTest
import CompanionKit

final class ShellRouteTests: XCTestCase {
    func testFactoryGateFromWaitingRow() {
        XCTAssertEqual(PhoneSections.page("factory", "gate:fr_1?card=fc_1").place,
                       ScreenPlace(route: "factory.gate", params: ["request": "fr_1", "card": "fc_1"]))
    }

    func testSendBackFormKeepsTheGatePage() {
        let gate = PhoneSections.page("factory", "gate:fr_1?card=fc_1")
        XCTAssertTrue(gate.isSamePage(as: Destination(route: "factory.gate", params: ["request": "fr_1", "card": "fc_1", "form": "back"])))
        XCTAssertFalse(gate.isSamePage(as: Destination(route: "factory.gate", params: ["request": "fr_2", "card": "fc_1"])))
    }

    func testDecisionOpensPhoneDocument() {
        XCTAssertEqual(Destination.decide.place, ScreenPlace(route: "agents.decide", params: ["client": "phone"]))
        XCTAssertEqual(Destination.askDoc(session: "s", request: "ask-1").place,
                       ScreenPlace(route: "agents.askdoc", params: ["session": "s", "doc": "ask-1"]))
    }

    func testInboxClosedOverASectionGivesTheSectionAndItsItemBack() {
        let list = StackEntry(.screen(route: "cron.list", params: [:])), job = StackEntry(.screen(route: "cron.job", params: ["id": "cj_1"]))
        let open = ColumnPath([list, job, StackEntry(.inbox), StackEntry(.session("s"))], tab: .more, inbox: true)
        XCTAssertEqual(open.decks.map(\.destination), [list.destination, .inbox])
        XCTAssertEqual(open.detail.map(\.destination), [.session("s")])
        XCTAssertEqual(open.row, "cj_1")
        XCTAssertEqual(open.closing(1), [list, job])
        XCTAssertEqual(open.closing(0), [])
    }

    func testPushAndRestoredPageKeepFiltersAndWorkspace() throws {
        for (route, params) in [
            ("factory.journal", ["board": "b", "period": "today", "agent": "a"]),
            ("factory.card", ["card": "c", "session": "s", "view": "parts"]),
            ("agents.session", ["session": "s", "anchor": "message"]),
            ("agents.inbox", ["filter": "waiting"]),
        ] {
            let tap = try XCTUnwrap(NoticeTap(computer: "mac", workspace: "old", session: "stale", place: ["route": route, "workspace": "new", "params": params]))
            XCTAssertEqual(tap.workspace, "new")
            let entry = StackEntry(tap.destination, workspace: WorkspaceKey(computer: tap.computer, workspace: "new"))
            let restored = try JSONDecoder().decode(StackEntry.self, from: JSONEncoder().encode(entry))
            XCTAssertEqual(restored.workspace, entry.workspace)
            XCTAssertEqual(restored.destination.place, ScreenPlace(route: route, params: params))
        }
    }

    func testRestoredDraftOnlyProtectsTheVisiblePage() throws {
        let home = WorkspaceKey(computer: "mac", workspace: "home")
        let away = WorkspaceKey(computer: "other", workspace: "work")
        let page = try XCTUnwrap(LaunchRule.restoredPage(StackEntry(.session("Beta"), workspace: away), in: home))
        XCTAssertEqual(page.workspace, WorkspaceRef(computer: "other", workspace: "work"))
        XCTAssertEqual(page.route, "agents.session")
        XCTAssertEqual(page.params, ["session": "Beta"])
        let drafts: [ScreenRef: JSONValue] = [page: .object(["fields": .object(["composer": .string("Red kite")])])]
        for destination in [Destination.session("Alpha"), .session("Beta")] {
            let other = try XCTUnwrap(LaunchRule.restoredPage(StackEntry(destination), in: home))
            XCTAssertFalse(LaunchRule.hasInput(drafts[other]))
        }
        XCTAssertTrue(LaunchRule.hasInput(drafts[page]))
        XCTAssertTrue(LaunchRule.hasInput(.object(["fields": .object(["workers": .string("5")])])))
        XCTAssertFalse(LaunchRule.hasInput(.object(["fields": .object(["composer": .string(" "), "composer/draftFiles": .array([]), "composer/draftStart": .object(["agent": .string("a")])])])))
        XCTAssertNil(LaunchRule.restoredPage(nil, in: home))
    }
}

extension ShellRouteTests {
    @MainActor
    func testShellCanStartWithoutTheNativeStreamAndASecondListRemovesRows() throws {
        let signedIn = try JSONDecoder().decode(ClientSignedIn.self, from: Data("""
        {"computer":{"id":"mac","name":"Studio"},"core":{"version":"1","protocol":1,"minProtocol":1},
         "subject":{"person":"owner","device":"phone","local":false,"kind":"client","rights":["work.see"]},"plugins":[],"caps":[]}
        """.utf8))
        let connection = ComputerConnection(computer: Computer(id: "mac", name: "Studio", hosts: [], port: 47621))
        let ui = connection.workspaceUI("one")
        let wiki = try JSONDecoder().decode(SectionInfo.self, from: Data("""
        {"id":"wiki","title":"Wiki","icon":"book","order":1,"scope":"workspace","plugin":"wiki"}
        """.utf8))
        connection.received(signedIn, commands: ["remote.device-name"], sections: [wiki], workspaces: [Workspace(id: "one", name: "First"), Workspace(id: "two", name: "Second")])
        XCTAssertTrue(connection.renames)
        XCTAssertTrue(ui.sectionsLoaded)
        XCTAssertEqual(ui.sections, [wiki])
        XCTAssertEqual(connection.workspaceUI("two").sections, [wiki])
        connection.answered("request")
        connection.received(signedIn, commands: [], sections: [], workspaces: [Workspace(id: "one", name: "Changed")])
        XCTAssertNotNil(connection.answers["request"])
        XCTAssertFalse(connection.renames)
        XCTAssertEqual(ui.sections, [])
        XCTAssertEqual(connection.workspaces.map(\.name), ["Changed"])
    }
}

extension ShellRouteTests {
    func testTabsAndHiddenSidebarSurviveRestart() throws {
        let suite = "ShellRouteTests." + UUID().uuidString
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        var tabs = TabStacks()
        tabs.select(computer: "mac", workspace: "work")
        tabs.push(.session("s"))
        tabs.tab = .factory
        tabs.toggleColumns(for: .factory)
        let journal = Destination(route: "factory.journal", params: ["board": "b", "period": "today"])
        tabs.push(journal)
        tabs.push(.wiki("shop/README.md"), in: WorkspaceKey(computer: "mac", workspace: "shop"))
        tabs.save(to: defaults)
        var again = TabStacks.restore(from: defaults)
        XCTAssertEqual(again, tabs)
        again.pop()
        XCTAssertEqual(again.path.last?.destination, journal)
        again.tab = .agents
        XCTAssertEqual(again.path.last?.destination, .session("s"))
    }
}

extension ShellRouteTests {
    func testFactoryAppearsWithFirstBoardAndLeavesWithLast() throws {
        let factory = try JSONDecoder().decode(SectionInfo.self, from: Data("""
        {"id":"factory","title":"Factory","icon":"square","order":1,"scope":"workspace","plugin":"factory"}
        """.utf8))
        func group(_ id: String, _ hasBoard: Bool) -> SDUINode {
            var rows: [JSONValue] = [.object(["id": .string("heading"), "label": .string("Boards"), "section": .bool(true)])]
            if hasBoard { rows.append(.object(["id": .string("fb_1"), "label": .string("Product")])) }
            return SDUINode(type: "list", id: id, props: ["items": .array(rows)])
        }
        let unavailable = CompanionTab.boardCount(group("newBoard", true))
        XCTAssertNil(unavailable)
        XCTAssertTrue(CompanionTab.shown(sections: [factory], boards: unavailable, known: [.factory]).contains(.factory))
        var tabs: [CompanionTab]?
        for (local, remote) in [(false, false), (true, false), (true, true), (false, true), (false, false)] {
            let home = SDUINode(type: "scroll", children: [
                group("newBoard", true), group("boards", local), group("boards/touch", local), group("server/Team/touch", remote)
            ])
            let count = CompanionTab.boardCount(home)
            XCTAssertEqual(count, [local, remote].filter { $0 }.count)
            tabs = CompanionTab.shown(sections: [factory], boards: count, known: tabs)
            XCTAssertEqual(tabs?.contains(.factory), local || remote)
        }
    }
}
