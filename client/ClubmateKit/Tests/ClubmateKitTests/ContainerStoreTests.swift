import Foundation
import XCTest

import ClubmateKit
import ClubmateProtocol

@MainActor
final class ContainerStoreTests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    private let session = ActivityID.session("agt_1")
    private let nvim = ActivityID.nvim(root: "/r")
    private let wiki = "wiki:page/x"
    private let terminal = ActivityID.terminal("t1")

    private func tab(_ activities: String...) -> Container {
        var container = Container()
        for (index, activity) in activities.enumerated() {
            if index > 0 { container = ContainerRules.split(container, .right).0 }
            container = ContainerRules.fill(container, activity: activity, in: container.active.keys!).0
        }
        return container
    }

    func testScreenReportFromContainer() {
        var container = tab(session, nvim, wiki)
        container = ContainerRules.newTab(container).0
        container = ContainerRules.fill(container, activity: terminal, in: container.active.keys!).0
        container = ContainerRules.goToTab(container, 0).0

        let report = ShellScreenReport(workspaceId: "w", container: container, place: .part(container.active.keys!), picked: "agents")
        let sidebar = ShellScreenReport(workspaceId: "w", container: container, place: .sidebar, picked: "agents")

        XCTAssertEqual(report.onScreen, ["session:agt_1", "nvim:/r", "page:wiki"])
        XCTAssertEqual(report.behind, ["terminal:t1"])
        XCTAssertEqual(report.views, [session, nvim, wiki])
        XCTAssertEqual(report.viewsBehind, [terminal])
        XCTAssertEqual(report.viewsKeys, wiki)
        XCTAssertEqual(report.keys, "page:wiki")
        XCTAssertEqual(sidebar.keys, "sidebar:agents")
        XCTAssertNil(report.split)
        XCTAssertNil(report.scratchSession)
    }

    func testScratchRootFallsBackToLastNvim() {
        func root(keys activity: String, lastNvim: String? = nil) -> String? {
            var container = tab(session, nvim, wiki)
            let part = container.active.holder(of: activity)!.id
            container = ContainerRules.focus(container, part: part).0
            container.lastNvim = lastNvim
            return ShellScreenReport(workspaceId: "w", container: container, place: .part(part), rootOf: { _ in "/session-root" }).scratchRoot
        }

        XCTAssertEqual(root(keys: nvim, lastNvim: "/old"), "/r")
        XCTAssertEqual(root(keys: session, lastNvim: "/old"), "/session-root")
        XCTAssertEqual(root(keys: wiki, lastNvim: "/old"), "/old")
    }

    func testMigratesOldShellState() throws {
        let old: [String: JSONValue] = [
            "section": .string("agents"),
            "screen": .string("scratch"),
            "scratchRoot": .string("/r"),
            "split": .object(["kind": .string("terminal"), "id": .string("t1")]),
            "scratch//r": .object(["column": .string("chat")]),
            "chatHidden": .object([CodeSection.id: .bool(false)]),
            "sidebarWidth": .number(240),
        ]

        let (container, deleted) = ContainerMigration.from(old: old, selected: "agt_1")

        XCTAssertEqual(container.tabs.count, 1)
        XCTAssertEqual(container.active.parts.map(\.activity), [session, terminal])
        XCTAssertEqual(container.active.keys, container.active.parts[0].id)
        XCTAssertNil(container.pad.root)
        XCTAssertFalse(container.padShown)
        XCTAssertEqual(container.lastNvim, "/r")
        XCTAssertEqual(deleted, ["screen", "split", "scratchRoot", "scratch//r"])
    }

    func testSavedContainerRestores() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let first = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await first.start()
        var container = ContainerRules.split(first.container, .down).0
        container = ContainerRules.fill(container, activity: wiki, in: container.active.keys!).0
        container = ContainerRules.togglePad(container).0
        first.container = container
        await first.stop()

        let second = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await second.start()

        XCTAssertEqual(second.container, container)
        XCTAssertEqual(second.place, .part(container.active.keys!))
        await second.stop()
        await client.close()
    }

    func testOldShellKeysAreRetired() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        try await client.uiStatePatch(workspaceID: workspace.id, key: "screen", value: .string("main"))
        try await client.uiStatePatch(workspaceID: workspace.id, key: "scratchRoot", value: .string("/r"))
        try await client.uiStatePatch(workspaceID: workspace.id, key: "sidebarWidth", value: .number(240))

        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        await store.stop()

        let state = try await client.uiStateGet(workspaceID: workspace.id)?.objectValue ?? [:]
        XCTAssertNil(state["screen"])
        XCTAssertNil(state["scratchRoot"])
        XCTAssertEqual(state["sidebarWidth"], .number(240))
        XCTAssertEqual(try state["container"]?.decode(Container.self).lastNvim, "/r")
        await client.close()
    }

    func testRememberFocusMovesTheKeysToThePart() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        store.container = ContainerRules.split(store.container, .right).0
        let left = store.container.active.parts[0].id

        store.rememberFocus("part.\(left)")

        XCTAssertEqual(store.container.active.keys, left)
        XCTAssertEqual(store.place, .part(left))
        store.rememberFocus("agents.sidebar")
        XCTAssertEqual(store.place, .sidebar)
        await store.stop()
        await client.close()
    }

    private func startCore() async throws -> CoreClient {
        let core = try await TestCore.start()
        self.core = core
        return try await CoreClient.connect(paths: core.paths)
    }
}
