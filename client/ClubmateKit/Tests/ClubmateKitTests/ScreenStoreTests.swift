import Foundation
import XCTest

@testable import ClubmateKit
import ClubmateProtocol

@MainActor
final class ScreenStoreTests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    func testRestartBringsTheFrontAndThePicks() async throws {
        let (client, first) = try await startStore()
        first.showTerminal("t1")
        first.pickRow("r1", in: "echo")
        let left = first.screens
        await first.stop()

        let second = WorkspaceUIStore(client: client, workspaceID: first.workspaceID)
        try await second.start()

        XCTAssertEqual(second.screens, left)
        XCTAssertEqual(second.front, "echo")
        await second.stop()
        await client.close()
    }

    func testMigratesOnceAndKeepsTheTabs() async throws {
        let core = try await TestCore.start()
        self.core = core
        let client = try await CoreClient.connect(paths: core.paths)
        let workspace = try await client.createWorkspace(name: "demo")
        let tabs: JSONValue = .object(["tabs": .array([.object(["id": .string("t2"), "layout": .object([
            "root": .object(["part": .object(["id": .string("p1"), "activity": .string(ActivityID.terminal("t1"))])]), "keys": .string("p1"),
        ])])]), "front": .number(0)])
        try await client.uiStatePatch(workspaceID: workspace.id, key: "container", value: tabs)

        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        XCTAssertEqual(store.activity, ActivityID.terminal("t1"))
        store.pickRow("r1", in: "echo")
        await store.stop()
        let again = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await again.start()

        XCTAssertEqual(again.front, "echo")
        let state = try await client.uiStateGet(workspaceID: workspace.id)?.objectValue ?? [:]
        XCTAssertEqual(state["container"], tabs)
        await again.stop()
        await client.close()
    }

    func testFocusFollowsThePlaceOfItsScreen() async throws {
        let (client, store) = try await startStore()
        store.showTerminal("t1")
        store.rememberFocus("terminals.sidebar.field")
        XCTAssertEqual(store.place, .sidebar)
        store.pickRow("r1", in: "echo")
        store.rememberFocus("echo.main")
        XCTAssertEqual(store.place, .main)

        store.rememberFocus("terminals.sidebar")
        XCTAssertEqual(store.place, .main)
        XCTAssertNil(store.place(of: "docs.popup"))

        store.pick("terminals")
        XCTAssertEqual(store.place, .sidebar)
        XCTAssertEqual(store.focusRequest?.slot, "terminals.sidebar")
        store.rememberFocus("screen/" + ActivityID.terminal("t1"))
        XCTAssertEqual(store.place, .main)
        await store.stop()
        await client.close()
    }

    func testOnlyTheUserBringsAnotherScreen() async throws {
        let (client, store) = try await startStore()
        store.showTerminal("t1")
        let before = store.focusRequest?.serial ?? 0

        guard let paths = core?.paths else { throw TestFailure(description: "no core") }
        let caller = try await CoreClient.connect(paths: paths)
        for section in ["echo", "terminals"] {
            _ = try await caller.uiEvent(UIEvent(workspaceId: store.workspaceID, slot: "echo.main", nodeId: "n", action: "focus", value: .string(section)))
        }
        try await waitUntil { (store.focusRequest?.serial ?? 0) > before }
        XCTAssertEqual(store.front, "terminals")

        _ = try await caller.call(method: "ui.focus", params: .object([
            "workspaceId": .string(store.workspaceID), "section": .string("echo"), "slot": .string("echo.main"),
        ]))

        try await waitUntil { store.focusRequest?.slot == "echo.main" }
        XCTAssertEqual(store.front, "echo")
        await caller.close()
        await store.stop()
        await client.close()
    }

    func testAThingThatIsGoneLeavesItsScreen() async throws {
        let (client, store) = try await startStore()
        let terminal = Activity(id: ActivityID.terminal("t1"), kind: .terminal, title: "zsh")
        store.adopt(Activities(workspace: store.workspaceID, plugin: "terminals", list: [terminal]))
        store.showTerminal("t1")

        store.adopt(Activities(workspace: store.workspaceID, plugin: "terminals", list: []))

        XCTAssertNil(store.activity)
        XCTAssertEqual(store.front, "terminals")
        XCTAssertEqual(store.place, .sidebar)
        XCTAssertEqual(store.focusRequest?.slot, "terminals.sidebar")
        await store.stop()
        await client.close()
    }

    private func startStore() async throws -> (CoreClient, WorkspaceUIStore) {
        let core = try await TestCore.start()
        self.core = core
        let client = try await CoreClient.connect(paths: core.paths)
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        return (client, store)
    }
}
