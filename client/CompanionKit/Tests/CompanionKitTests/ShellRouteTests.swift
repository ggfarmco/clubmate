import Foundation
import XCTest
import CompanionKit

final class ShellRouteTests: XCTestCase {
    func testOfflineDocumentLinksKeepScope() {
        let path = "/repo/Date.md"
        let source = ["path": "/repo/Plum.md", "grant": "plum"]
        XCTAssertNil(DocLink.saved(path, source: source, grants: nil))
        XCTAssertNil(DocLink.saved(path, source: source, grants: ["/other/Date.md": .string("other")]))
        XCTAssertEqual(DocLink.saved(path + "#part", source: source, grants: [path: .string("date")]),
                       .screen(route: ScreenRoute.doc, params: ["path": path, "grant": "date", "anchor": "part"]))
        XCTAssertEqual(DocLink.saved("/repo/Plum.md#intro", source: source, grants: nil),
                       .screen(route: ScreenRoute.doc, params: source.merging(["anchor": "intro"]) { $1 }))
        XCTAssertEqual(DocLink.saved(path, source: ["path": "/repo/Plum.md"], grants: nil),
                       .doc(path: path, anchor: nil))
    }

    func testFactoryGateFromWaitingRow() {
        XCTAssertEqual(PhoneSections.page("factory", "gate:fr_1?card=fc_1").place,
                       ScreenPlace(route: "factory.gate", params: ["request": "fr_1", "card": "fc_1"]))
    }

    func testDecisionOpensPhoneDocument() {
        XCTAssertEqual(Destination.decide.place, ScreenPlace(route: "agents.decide", params: ["client": "phone"]))
        XCTAssertEqual(Destination.askDoc(session: "s", request: "ask-1").place,
                       ScreenPlace(route: "agents.askdoc", params: ["session": "s", "doc": "ask-1"]))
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

    func testReadingIgnoresBounceAndHeaderResize() {
        func position(_ y: Double, _ top: Double = 60) -> ReadingScroll {
            ReadingScroll(y: y, top: top, bottom: 0, content: 1000, width: 360, height: 600)
        }
        XCTAssertEqual(position(-100).delta(from: position(-60)), 0)
        XCTAssertEqual(position(500).delta(from: position(400)), 0)
        XCTAssertNil(position(200, 0).delta(from: position(200)))
        var mode = ReadingMode()
        mode.handle(.scrolled(offset: 200, delta: 60))
        XCTAssertTrue(mode.active)
        mode.handle(.scrolled(offset: 175, delta: -25))
        XCTAssertFalse(mode.active)
    }

    func testPairNeverReplaysTheCodeOnAnotherEndpoint() async {
        let transport = FakeTransport()
        let link = PairingLink(code: "ABCDEF", hosts: ["100.64.0.1"], port: 47621, computerID: "mac", computerName: "Studio", expiresAt: .distantFuture)
        do {
            _ = try await RemoteClient.pair(link, device: DeviceIdentity(id: "d", name: "Phone", model: "iPhone"), transport: transport)
            XCTFail("No endpoint accepted the code")
        } catch {
            XCTAssertEqual(transport.requests.map { $0.url?.path() }, ["/v2/pair"])
        }
    }
}

extension ShellRouteTests {
    @MainActor
    func testShellCanStartWithoutTheNativeStreamAndASecondListRemovesRows() throws {
        let signedIn = try JSONDecoder().decode(ClientSignedIn.self, from: Data("""
        {"computer":{"id":"mac","name":"Studio"},"core":{"version":"1","protocol":1,"minProtocol":1},
         "subject":{"person":"owner","device":"phone","local":false,"kind":"client","rights":["work.see"]},"plugins":[],"caps":[]}
        """.utf8))
        let transport = FakeTransport()
        let connection = ComputerConnection(computer: Computer(id: "mac", name: "Studio", hosts: [], port: 47621), token: "sample", transport: transport)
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
        XCTAssertTrue(transport.requests.isEmpty)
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
