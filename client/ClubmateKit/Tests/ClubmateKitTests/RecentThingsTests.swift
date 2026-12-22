import Foundation
import XCTest

@testable import ClubmateKit
import ClubmateProtocol

@MainActor
final class RecentThingsTests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    func testWhatTheUserOpensGoesFirstAndSurvivesARestart() async throws {
        let core = try await TestCore.start()
        self.core = core
        let client = try await CoreClient.connect(paths: core.paths)
        let workspace = try await client.createWorkspace(name: "demo"), other = try await client.createWorkspace(name: "other")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        let a = ActivityID.session("a"), b = "backlog:task/2", c = ActivityID.session("c"), d = ActivityID.session("d"), card = "factory:page/card:fc_1"
        let shown = JSONValue.object(["workspace": .string(workspace.id), "path": .string("/w/x.md")])
        let steps: [(String, (WorkspaceUIStore) -> Void, [String])] = [
            ("a click", { $0.pickRow("a", in: "agents", activity: a) }, [a]),
            ("a task", { $0.show(b) }, [b, a]),
            ("only the place moves", { $0.focus(.main) }, [b, a]),
            ("a dock key", { $0.pick("echo") }, [b, a]),
            ("a dock key back to a thing", { $0.pick("agents") }, [a, b]),
            ("j in a list", { $0.pickRow("c", in: "agents", activity: c, step: true) }, [a, b]),
            ("j again", { $0.pickRow("d", in: "agents", activity: d, step: true) }, [a, b]),
            ("the row where j rested is left", { $0.pick("echo") }, [d, a, b]),
            ("a gate page is its card", { $0.show("factory:page/gate:fb_1:arch?card=fc_1") }, [card, d, a, b]),
            ("the card of the gate", { $0.showCard("fc_1") }, [card, d, a, b]),
            ("an ask doc is no thing", { $0.show("agents:page/ask:a/1") }, [card, d, a, b]),
            ("a new session that fails", { $0.openNewSession().done(false) }, [card, d, a, b]),
            ("a doc that no user opened", { $0.docShown(shown) }, [card, d, a, b]),
            ("a doc", { store in
                store.markUser()
                store.docShown(shown)
            }, ["docs:file//w/x.md", card, d, a, b]),
        ]
        for (what, act, expected) in steps {
            act(store)
            XCTAssertEqual(store.recents.items.map(\.activity), expected, what)
        }
        store.recordCommand("open-doc")
        store.recordCommand("new-worktree")
        await store.stop()

        let again = WorkspaceUIStore(client: client, workspaceID: workspace.id), elsewhere = WorkspaceUIStore(client: client, workspaceID: other.id)
        try await again.start()
        try await elsewhere.start()

        XCTAssertEqual(again.recents.items.map(\.activity), store.recents.items.map(\.activity))
        XCTAssertEqual(again.recentCommands, ["new-worktree", "open-doc"])
        XCTAssertEqual(elsewhere.recents, RecentThings())
        await again.stop()
        await elsewhere.stop()
        await client.close()
    }

    func testAHandoffKeepsThePlaceAndTheListIsBounded() {
        var recents = RecentThings()
        for index in 0...RecentThings.limit { recents.stamp(RecentThing(activity: "backlog:task/\(index)", title: "T\(index)", at: Date())) }
        XCTAssertEqual(recents.items.count, RecentThings.limit)
        XCTAssertEqual(recents.items.last?.activity, "backlog:task/1")

        recents.replace("backlog:task/28", with: "backlog:task/30")
        XCTAssertEqual(recents.items.prefix(3).map(\.activity), ["backlog:task/29", "backlog:task/30", "backlog:task/27"])
        recents.rename([PaletteThing(id: "backlog:task/29", kind: .task, number: 29, title: "New name")])
        recents.stamp(RecentThing(activity: "backlog:task/29", title: "", at: Date()))
        XCTAssertEqual(recents.items.first?.title, "New name")
        XCTAssertEqual(recents.items.first?.number, 29)
    }
}
