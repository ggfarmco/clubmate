import Darwin
import Foundation
import Observation
import Synchronization
import XCTest

import ClubmateKit

@MainActor
final class StoresTests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    func testOnScreenIsSentLive() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()

        store.openNvim("/r")
        store.showSession("b")
        await store.screenSent()

        let screen = try await client.uiStateScreen(workspaceID: workspace.id)
        XCTAssertEqual(screen.objectValue?["onScreen"], .array([.string("session:b")]))
        XCTAssertEqual(screen.objectValue?["behind"], .array([.string("nvim:/r")]))
        XCTAssertEqual(screen.objectValue?["keys"], .string("session:b"))
        XCTAssertEqual(screen.objectValue?["viewsKeys"], .string(ActivityID.session("b")))
        let state = try await client.uiStateGet(workspaceID: workspace.id)
        XCTAssertNil(state?.objectValue?["onScreen"])
        await store.stop()
        await client.close()
    }

    func testConcurrentStoresKeepEachOthersKeys() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let first = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        let second = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await first.start()
        try await second.start()
        for width in 1...20 {
            first.sidebarWidth = Double(width)
            second.hiddenSidebars = width.isMultiple(of: 2) ? ["echo": true] : [:]
        }
        await first.stop()
        await second.stop()
        let state = try await client.uiStateGet(workspaceID: workspace.id)?.objectValue
        XCTAssertEqual(state?["sidebarWidth"], .number(20))
        XCTAssertEqual(state?["sidebarHidden"], .object(["echo": .bool(true)]))
        await client.close()
    }

    func testFactoryCardWidthSurvivesARestart() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let first = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await first.start()
        first.factoryCardWidth = 460
        await first.stop()
        let second = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await second.start()
        XCTAssertEqual(second.factoryCardWidth, 460)
        await second.stop()
        await client.close()
    }

    func testShownSectionWinsOverSaved() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        try await client.uiStateSet(workspaceID: workspace.id, state: .object(["section": .string("echo")]))
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        store.show(section: "terminals")
        try await store.start()
        XCTAssertEqual(store.selectedSection, "terminals")
        await store.stop()
        await client.close()
    }

    func testRecentsSkipHomeAndOrderByLastOpened() throws {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        let workspaces = try decoder.decode([Workspace].self, from: Data(#"""
        [{"id":"a","name":"never","folders":[],"createdAt":"2026-01-03T00:00:00Z"},
         {"id":"b","name":"old","folders":[],"createdAt":"2026-01-01T00:00:00Z","home":false,"lastOpenedAt":"2026-02-01T00:00:00Z"},
         {"id":"c","name":"~","folders":[],"createdAt":"2026-01-01T00:00:00Z","home":true,"lastOpenedAt":"2026-03-01T00:00:00Z"},
         {"id":"d","name":"new","folders":[],"createdAt":"2026-01-02T00:00:00Z","home":false,"lastOpenedAt":"2026-02-02T00:00:00Z"}]
        """#.utf8))

        XCTAssertEqual(Workspace.recents(workspaces).map(\.id), ["d", "b", "a"])
        XCTAssertEqual(Workspace.recents(workspaces, hiddenBefore: try Date("2026-02-01T12:00:00Z", strategy: .iso8601)).map(\.id), ["d"])
        XCTAssertEqual(Workspace.home(in: workspaces)?.id, "c")
        XCTAssertNil(Workspace.home(in: Array(workspaces.filter { !$0.home })))
    }

    func testSidebarHiddenPersists() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let first = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await first.start()
        first.selectedSection = "terminals"
        try await waitUntil { first.togglesSidebar }
        first.toggleSidebar()
        await first.stop()
        let state = try await client.uiStateGet(workspaceID: workspace.id)
        XCTAssertEqual(state?.objectValue?["sidebarHidden"], .object(["terminals": .bool(true)]))

        let second = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await second.start()
        XCTAssertEqual(second.hiddenSidebars, ["terminals": true])
        await second.stop()

        try await client.uiStatePatch(workspaceID: workspace.id, key: "sidebarHidden", value: .bool(true))
        let migrated = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await migrated.start()
        XCTAssertEqual(migrated.selectedSection, "terminals")
        XCTAssertEqual(migrated.hiddenSidebars, ["terminals": true])
        await migrated.stop()
        await client.close()
    }

    func testARowPickLeavesTheKeysInTheTree() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        store.pick("echo")

        store.pickRow("r1", in: "echo")

        XCTAssertEqual(store.activity, ActivityID.main("echo"))
        XCTAssertEqual(store.place, .sidebar)
        await store.stop()
        await client.close()
    }

    func testARowPickInTheDrawerClosesItAndTakesTheKeys() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        store.narrow = true
        store.pick("terminals")
        XCTAssertFalse(store.drawerOpen)
        XCTAssertEqual(store.place, .main)

        store.toggleSidebar()
        store.pickDock("echo")
        XCTAssertTrue(store.drawerOpen)
        XCTAssertEqual(store.sidebarSlot, "echo.sidebar")
        store.pickRow("r2", in: "echo")
        XCTAssertFalse(store.drawerOpen)
        XCTAssertEqual(store.place, .main)
        XCTAssertEqual(store.focusRequest?.slot, "echo.main")
        store.walk(-1)
        XCTAssertEqual(store.place, .sidebar)
        XCTAssertTrue(store.drawerOpen)
        await store.stop()
        await client.close()
    }

    func testToggleChatSendsOpen() async throws {
        let client = try await startCore(chat: true)
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        store.pickRow("r1", in: "echo")
        try await waitUntil { store.chatSlot != nil }
        XCTAssertNil(chatColumn(store))

        await store.toggleChat()?.value
        XCTAssertEqual(chatColumn(store), "echo.chat")
        let afterShow = try await echoOpens(store)
        XCTAssertEqual(afterShow, 1)

        XCTAssertNil(store.toggleChat())
        XCTAssertNil(chatColumn(store))
        let afterHide = try await echoOpens(store)
        XCTAssertEqual(afterHide, 1)
        await store.stop()
        await client.close()
    }

    func testRestoreDoesNotSendOpen() async throws {
        let client = try await startCore(chat: true)
        let workspace = try await client.createWorkspace(name: "demo")
        let first = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await first.start()
        first.pickRow("r1", in: "echo")
        try await waitUntil { first.chatSlot != nil }
        await first.toggleChat()?.value
        await first.stop()

        let second = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await second.start()
        try await waitUntil { chatColumn(second) == "echo.chat" }
        let opens = try await echoOpens(second)
        XCTAssertEqual(opens, 1)
        await second.stop()
        await client.close()
    }

    func testCtrlCmdSTogglesSidebarOnly() async throws {
        let client = try await startCore(chat: true)
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        store.selectedSection = "terminals"
        try await waitUntil { store.togglesSidebar }
        XCTAssertNil(store.chatSlot)
        store.toggleSidebar()
        XCTAssertTrue(store.sidebarHidden)
        XCTAssertNil(store.sidebarSlot)
        XCTAssertEqual(store.chatHidden, [:])

        store.pickRow("r1", in: "echo")
        try await waitUntil { store.chatSlot != nil }
        await store.toggleChat()?.value
        store.toggleSidebar()
        XCTAssertNotNil(chatColumn(store))
        XCTAssertEqual(store.chatHidden, ["echo": false])
        await store.stop()
        await client.close()
    }

    func testFocusToAChatSlotShowsTheChatBeforeTheSlotIsRendered() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        store.pickRow("r1", in: "echo")
        guard let paths = core?.paths else { throw TestFailure(description: "no core") }
        let caller = try await CoreClient.connect(paths: paths)
        _ = try await caller.call(method: "ui.focus", params: .object([
            "workspaceId": .string(workspace.id), "section": .string("echo"), "slot": .string("echo.chat"),
        ]))
        try await waitUntil { store.focusRequest?.slot == "echo.chat" }
        XCTAssertFalse(store.hasSlot("echo.chat"))
        XCTAssertEqual(store.chatHidden, ["echo": false])
        await caller.close()
        await store.stop()
        await client.close()
    }

    func testFocusRequestCarriesField() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        guard let paths = core?.paths else { throw TestFailure(description: "no core") }
        let caller = try await CoreClient.connect(paths: paths)
        _ = try await caller.call(method: "ui.focus", params: .object([
            "workspaceId": .string(workspace.id), "section": .string("terminals"), "slot": .string("terminals.sidebar"), "field": .bool(true),
        ]))
        try await waitUntil { store.focusRequest?.field == true }
        XCTAssertEqual(store.focusRequest?.slot, "terminals.sidebar")
        await caller.close()
        await store.stop()
        await client.close()
    }

    func testReturningToAScreenRefocusesItsLastFocusedField() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        store.pick("terminals")
        store.rememberFocus("terminals.sidebar.field")
        store.pick("echo")
        XCTAssertEqual(store.focusRequest?.slot, "echo.sidebar")

        store.pick("terminals")
        XCTAssertEqual(store.focusRequest?.slot, "terminals.sidebar.field")

        store.toggleSidebar()
        store.pick("echo")
        XCTAssertEqual(store.focusRequest?.slot, "echo.sidebar")
        store.pick("terminals")
        XCTAssertEqual(store.focusRequest?.slot, "screen/terminals")
        XCTAssertNil(store.sidebarSlot)

        store.focusSidebar()
        XCTAssertEqual(store.sidebarSlot, "terminals.sidebar")
        store.pickDock("echo")
        XCTAssertFalse(store.drawerOpen)
        store.pickDock("terminals")
        XCTAssertNil(store.sidebarSlot)
        await store.stop()
        await client.close()
    }

    func testPluginCrashEmptiesThenRerenders() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        try await waitUntil { store.slot("terminals.main")?.tree.string("text") == "Create a terminal" }

        let pid = try await waitFor { try await terminalsPID(client) }
        XCTAssertEqual(kill(pid, SIGKILL), 0)
        try await waitUntil { mainText(store) == "" }
        try await waitUntil(within: .seconds(10)) { mainText(store).map { !$0.isEmpty } ?? false }
        await store.stop()
        await client.close()
    }

    func testReconnectRefetches() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        try await waitUntil { store.slot("terminals.main") != nil }
        await client.close()
        try await waitUntil { !store.connected }

        guard let paths = core?.paths else { throw TestFailure(description: "no core") }
        let fresh = try await CoreClient.connect(paths: paths)
        try await store.reconnect(using: fresh)
        XCTAssertTrue(store.connected)
        let button = try XCTUnwrap(store.slot("terminals.sidebar")?.tree.find(id: "new"))
        _ = try await store.send(UIAction.event(for: button, trigger: .click, slot: "terminals.sidebar", workspaceID: workspace.id)).get()
        try await waitUntil { store.slot("terminals.main")?.tree.type == "surface" }
        await store.stop()
        await fresh.close()
    }

    func testStopDuringStartLeavesNoSubscription() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        let starting = Task { try await store.start() }
        await Task.yield()
        await store.stop()
        try await starting.value
        XCTAssertFalse(store.connected)

        _ = try await waitFor { try await terminalsPID(client) }
        let stream = client.subscribeNotifications()
        _ = try await client.commandRun(id: "terminals.new", workspaceID: workspace.id)
        let update = await firstUIUpdate(stream, within: .milliseconds(500))
        XCTAssertNil(update)
        await client.close()
    }

    func testRestartUnderTrafficKeepsReceivingUpdates() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        weak var released: WorkspaceUIStore?
        do {
            let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
            released = store
            let select = UIEvent(workspaceId: workspace.id, slot: "terminals.sidebar", nodeId: "terminals", action: "select", value: .string("x"))
            try await store.start()
            try await waitUntil { store.slot("terminals.main") != nil }
            _ = try await client.uiSubscribe(workspaceID: workspace.id)
            let traffic = Task {
                while !Task.isCancelled { _ = try? await client.uiEvent(select) }
            }
            for _ in 0..<50 {
                await store.stop()
                let first = Task { try await store.start() }
                await Task.yield()
                await store.stop()
                try await store.start()
                try await first.value
            }
            traffic.cancel()
            await traffic.value
            let rev = try XCTUnwrap(store.slot("terminals.main")?.rev)
            _ = try await client.uiEvent(select)
            try await waitUntil { (store.slot("terminals.main")?.rev ?? 0) > rev }
            await store.stop()
        }
        try await waitUntil { released == nil }
        await client.close()
    }

    func testWorkspacePresenceReportsDeletionAfterSeen() {
        var presence = WorkspacePresence()
        XCTAssertFalse(presence.observe(false))
        XCTAssertFalse(presence.observe(true))
        XCTAssertTrue(presence.observe(false))
    }

    func testFormCollectsOnlyItsOwnFields() {
        let form = SDUINode(type: "form", id: "f", children: [
            SDUINode(type: "textField", id: "name"),
            SDUINode(type: "form", id: "inner", children: [SDUINode(type: "textField", id: "nested")]),
        ])
        let values: [String: JSONValue] = [
            "name": .string("demo"),
            "nested": .string("x"),
            "gone": .string("x"),
        ]
        XCTAssertEqual(UIForm.collect(values, in: form), .object(["name": .string("demo")]))
    }

    func testChoiceAndItsOtherFieldInForm() {
        let other: [String: JSONValue] = ["id": .string("c/other"), "label": .string("Other…")]
        let form = SDUINode(type: "form", id: "f", children: [
            SDUINode(type: "choice", id: "c", props: ["style": .string("check"), "options": .array([]), "other": .object(other)]),
        ])
        let values: [String: JSONValue] = ["c": .array([.string("a")]), "c/other": .string("note"), "gone": .string("x")]
        XCTAssertEqual(UIForm.collect(values, in: form), .object(["c": .array([.string("a")]), "c/other": .string("note")]))
    }

    func testHeaderTitleFieldInForm() {
        let form = SDUINode(type: "form", id: "f", children: [
            SDUINode(type: "header", props: ["title": .string("Fix login"), "field": .string("title")]),
        ])
        XCTAssertEqual(UIForm.collect(["title": .string("Fix sign-in")], in: form), .object(["title": .string("Fix sign-in")]))
    }

    func testFormSaveStaysSavingUntilTheLastSubmitIsAnswered() {
        var save = UIFormSave()
        save.edited()
        XCTAssertTrue(save.saving)
        save.sent()
        save.edited()
        save.sent()
        save.answered()
        XCTAssertTrue(save.saving)
        save.answered()
        XCTAssertFalse(save.saving)
    }

    func testSectionCommandInvocations() throws {
        let commands = try JSONDecoder().decode([Command].self, from: Data(#"""
        [{"id":"terminals.new","title":"New","plugin":"terminals","hidden":false},
         {"id":"terminals.close","title":"Close","plugin":"terminals","hidden":false},
         {"id":"echo.say","title":"Say","plugin":"echo","hidden":false}]
        """#.utf8))
        let main = SDUINode(type: "stack", children: [SDUINode(type: "surface", props: ["sessionId": .string("ses_1")])])

        XCTAssertEqual(CommandInvocation.new(section: "terminals", commands: commands), CommandInvocation(id: "terminals.new"))
        XCTAssertNil(CommandInvocation.new(section: "echo", commands: commands))
        XCTAssertEqual(
            CommandInvocation.close(section: "terminals", main: main, commands: commands),
            CommandInvocation(id: "terminals.close", args: .object(["sessionId": .string("ses_1")]))
        )
        XCTAssertNil(CommandInvocation.close(section: "terminals", main: SDUINode(type: "empty"), commands: commands))
        XCTAssertNil(CommandInvocation.close(section: "echo", main: main, commands: commands))
    }

    func testNewStartsASessionUnlessAPluginTreeAsked() throws {
        let commands = try JSONDecoder().decode([Command].self, from: Data(#"""
        [{"id":"agents.new","title":"New","plugin":"agents","hidden":true},
         {"id":"backlog.new","title":"New","plugin":"backlog","hidden":false}]
        """#.utf8))

        XCTAssertEqual(CommandInvocation.new(.session, commands: commands), CommandInvocation(id: "agents.new"))
        XCTAssertEqual(CommandInvocation.new(.plugin("backlog"), commands: commands), CommandInvocation(id: "backlog.new"))
    }

    func testTerminalClose() throws {
        let commands = try JSONDecoder().decode([Command].self, from: Data(#"""
        [{"id":"terminals.close","title":"Close","plugin":"terminals","hidden":false}]
        """#.utf8))
        let sidebar = SDUINode(type: "stack", children: [SDUINode(type: "list", id: "terminals", props: ["selected": .string("ses_1")])])
        let close = CommandInvocation(id: "terminals.close", args: .object(["sessionId": .string("ses_1")]))

        XCTAssertEqual(TerminalsSection.close(sidebar: sidebar, commands: commands), close)
        XCTAssertNil(TerminalsSection.close(sidebar: SDUINode(type: "list", id: "terminals"), commands: commands))
    }

    func testAgentClose() throws {
        let commands = try JSONDecoder().decode([Command].self, from: Data(#"""
        [{"id":"agents.close","title":"Close","plugin":"agents","hidden":true}]
        """#.utf8))
        let tree = { (id: String, selected: String) in SDUINode(type: "stack", children: [SDUINode(type: "tree", id: id, props: ["selected": .string(selected)])]) }
        let close = CommandInvocation(id: "agents.close", args: .object(["session": .string("agt_1")]))

        XCTAssertEqual(AgentsSection.close(sidebar: tree("sessions", "agt_1"), commands: commands), close)
        XCTAssertEqual(AgentsSection.close(sidebar: tree("searchResults", "agt_1"), commands: commands), close)
        XCTAssertNil(AgentsSection.close(sidebar: tree("sessions", ""), commands: commands))

        let aside = SDUINode(type: "stack", children: [SDUINode(type: "composer", id: "agt_2/composer/0")])
        let closeAside = CommandInvocation(id: "agents.close", args: .object(["session": .string("agt_2")]))
        XCTAssertEqual(AgentsSection.close(sidebar: tree("sessions", "agt_1"), aside: aside, focused: "agt_2/composer/0", commands: commands), closeAside)
        XCTAssertEqual(AgentsSection.close(sidebar: tree("sessions", "agt_1"), aside: aside, focused: "agt_1/composer/0", commands: commands), close)

        let header = SDUINode(type: "header", props: ["title": .string("Aside"), "status": .string("done")], children: [SDUINode(type: "button", id: "agt_3/asideClose", props: ["label": .string("Close aside"), "corner": .bool(true)])])
        let headerOnly = SDUINode(type: "stack", children: [header])
        XCTAssertEqual(AgentsSection.close(sidebar: tree("sessions", "agt_1"), aside: headerOnly, inAside: true, commands: commands), CommandInvocation(id: "agents.close", args: .object(["session": .string("agt_3")])))
        XCTAssertEqual(AgentsSection.close(sidebar: tree("sessions", "agt_1"), aside: headerOnly, commands: commands), close)
        XCTAssertEqual(AgentsSection.close(sidebar: tree("sessions", "agt_1"), aside: SDUINode(type: "empty"), inAside: true, commands: commands), close)
    }

    func testFocusTargetTakesOnlyItsNode() {
        XCTAssertTrue(FocusRequest.matches("agt_1/composer/3", target: "agt_1/composer"))
        XCTAssertFalse(FocusRequest.matches("agt_0/composer/3", target: "agt_1/composer"))
        XCTAssertFalse(FocusRequest.matches(nil, target: "agt_1/composer"))
        XCTAssertTrue(FocusRequest.matches(nil, target: nil))
    }

    func testTerminalBusyMessage() {
        XCTAssertEqual(TerminalsSection.busyMessage(.object(["busy": .bool(true), "process": .string("sleep")])), "“sleep” is running. Close the terminal?")
        XCTAssertNil(TerminalsSection.busyMessage(.object(["busy": .bool(false), "process": .string("")])))
    }

    private let exited = SDUINode(type: "stack", children: [SDUINode(type: "text", props: ["text": .string("Terminal exited (code 0)")]), SDUINode(type: "button", id: "restart")])

    private func chatColumn(_ store: WorkspaceUIStore) -> String? {
        store.columnSlot
    }

    private func startCore(chat: Bool = false) async throws -> CoreClient {
        let core = try await TestCore.start(env: chat ? ["ECHO_CHAT": "1"] : [:])
        self.core = core
        return try await CoreClient.connect(paths: core.paths)
    }

    private func echoOpens(_ store: WorkspaceUIStore) async throws -> Int? {
        let result = await store.send(UIEvent(workspaceId: store.workspaceID, slot: "echo.main", nodeId: "n", action: "opens"))
        return try result.get().objectValue?["opens"]?.numberValue.map { Int($0) }
    }
}

private func node(_ type: String, _ id: String, action: String? = nil) -> SDUINode {
    SDUINode(type: type, id: id, props: action.map { ["action": .string($0)] } ?? [:])
}

private func firstUIUpdate(_ stream: AsyncStream<RPCNotification>, within timeout: Duration) async -> RPCNotification? {
    await withTaskGroup(of: RPCNotification?.self) { group in
        group.addTask {
            for await notification in stream where notification.method == "ui.updated" { return notification }
            return nil
        }
        group.addTask {
            try? await Task.sleep(for: timeout)
            return nil
        }
        let result = await group.next() ?? nil
        group.cancelAll()
        return result
    }
}

private final class ObservedFlag: Sendable {
    private let state = Mutex(false)

    var fired: Bool { state.withLock { $0 } }

    func fire() { state.withLock { $0 = true } }
}

@MainActor
private func mainText(_ store: WorkspaceUIStore) -> String? {
    guard let tree = store.slot("terminals.main")?.tree, tree.type == "empty" else { return nil }
    return tree.string("text")
}

@MainActor
private func terminalsPID(_ client: CoreClient) async throws -> pid_t? {
    guard case .array(let plugins) = try await client.call(method: "plugin.list") else { return nil }
    for case .object(let plugin) in plugins where plugin["id"] == .string("terminals") {
        if plugin["state"] == .string("running"), case .number(let pid)? = plugin["pid"], pid > 0 {
            return pid_t(pid)
        }
    }
    return nil
}

extension SDUINode {
    func find(id: String) -> SDUINode? {
        if self.id == id { return self }
        for child in children {
            if let found = child.find(id: id) { return found }
        }
        return nil
    }
}

@MainActor
func waitUntil(within timeout: Duration = .seconds(5), _ condition: () async throws -> Bool) async throws {
    _ = try await waitFor(within: timeout) { try await condition() ? true : nil }
}

@MainActor
func waitFor<T>(within timeout: Duration = .seconds(5), _ value: () async throws -> T?) async throws -> T {
    let deadline = ContinuousClock.now + timeout
    while true {
        if let result = try await value() { return result }
        guard ContinuousClock.now < deadline else { throw TestFailure(description: "condition not met within \(timeout)") }
        try await Task.sleep(for: .milliseconds(20))
    }
}

func first<Element: Sendable>(_ stream: AsyncStream<Element>, within timeout: Duration) async -> Element? {
    await withTaskGroup(of: Element?.self) { group in
        group.addTask {
            for await element in stream { return element }
            return nil
        }
        group.addTask {
            try? await Task.sleep(for: timeout)
            return nil
        }
        let result = await group.next() ?? nil
        group.cancelAll()
        return result
    }
}
