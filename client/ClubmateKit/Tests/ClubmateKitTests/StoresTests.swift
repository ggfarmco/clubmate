import Darwin
import Foundation
import Observation
import Synchronization
import XCTest

import ClubmateKit
import ClubmateProtocol

@MainActor
final class StoresTests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    func testRestartKeepsTheNvimItAskedAboutWhenTheSelectionMoves() async {
        var selected = "/w/a"
        var ran: [JSONValue] = []
        let outcome = await NvimRestart.run(root: selected, name: "a") { command in
            ran.append(command.args)
            return ran.count == 1 ? .failure(.rpc(code: 1, message: "unsaved buffers: x.go")) : .success(.null)
        } confirm: { _ in
            selected = "/w/b"
            return true
        }
        XCTAssertEqual(selected, "/w/b")
        XCTAssertEqual(outcome, .restarted)
        XCTAssertEqual(ran, [.object(["root": .string("/w/a")]), .object(["root": .string("/w/a"), "force": .bool(true)])])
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

    private let exited = SDUINode(type: "stack", children: [SDUINode(type: "text", props: ["text": .string("Terminal exited (code 0)")]), SDUINode(type: "button", id: "restart")])

    private func startCore(chat: Bool = false) async throws -> CoreClient {
        let core = try await TestCore.start(env: chat ? ["ECHO_CHAT": "1"] : [:])
        self.core = core
        return try await CoreClient.connect(paths: core.paths)
    }

}

private final class ObservedFlag: Sendable {
    private let state = Mutex(false)

    var fired: Bool { state.withLock { $0 } }

    func fire() { state.withLock { $0 = true } }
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
