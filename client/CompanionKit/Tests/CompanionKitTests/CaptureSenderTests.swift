import Foundation
import Synchronization
import XCTest

import ClubmateProtocol

@testable import CompanionKit

@MainActor
final class CaptureSenderTests: XCTestCase {
    private static let workspace = "prj_00000000000000f1"
    private nonisolated static let hello = #"{"computer":{"id":"mac1","name":"Studio"},"version":"1","requests":true,"commands":["agents.sessions","agents.new","backlog.add","factory.idea","capture.look","capture.propose"],"topics":[]}"#

    private final class Mac: Sendable {
        let sent = Recorder<String>()
        let answers = Mutex<[String: Data]>([:])
        let spaces = Mutex(workspacesJSON)
        let greeting = Mutex(CaptureSenderTests.hello)

        var transport: FakeTransport {
            FakeTransport(reply: { [self] request in
                let body = (try? JSONDecoder().decode(JSONValue.self, from: request.httpBody ?? Data())) ?? .null
                let command = FakeTransport.rpc(request)
                switch command {
                case "workspaces": return (FakeTransport.result(spaces.withLock { $0 }), 200)
                case "agents.new", "backlog.add", "factory.idea":
                    let args = body["params"]?["args"]
                    sent.add(args?["prompt"]?.stringValue ?? args?["title"]?.stringValue ?? args?["text"]?.stringValue ?? "")
                    return (answers.withLock { $0[command] } ?? FakeTransport.result(#"{"id":7,"session":"agt_00000000000000aa"}"#), 200)
                case "agents.sessions": return (FakeTransport.result("[]"), 200)
                case CaptureAsk.look, CaptureAsk.propose: return (FakeTransport.result("{}"), 200)
                default: return (FakeTransport.result(greeting.withLock { $0 }), 200)
                }
            }, stream: { _ in (200, AsyncThrowingStream { $0.yield(Data(": connected\n\n".utf8)) }) })
        }
    }

    private let mac = Mac()
    private var defaults: UserDefaults!

    override func setUp() async throws {
        defaults = UserDefaults(suiteName: UUID().uuidString)
    }

    private func phone(sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }, now: @escaping @MainActor () -> Date = { Date.now }) throws -> (CompanionModel, CaptureSender) {
        let store = ComputerStore(file: nil, vault: MemoryTokenVault())
        try store.save(Computer(id: "mac1", name: "Studio", hosts: ["100.64.0.1"], port: 47621), token: "t")
        let model = CompanionModel(store: store, transport: mac.transport, device: DeviceIdentity(id: "d", name: "Phone", model: "iPhone"), cursors: defaults, sleep: sleep, now: now)
        return (model, try XCTUnwrap(model.capture(computer: "mac1", workspace: Self.workspace)))
    }

    private func send(_ text: String, as kind: CaptureKind, _ sender: CaptureSender) {
        sender.model.text = text
        sender.model.pick(kind)
        sender.submit()
    }

    func testThoughtsOfAnOfflinePhoneGoOutInOrderAndMoveNothing() async throws {
        let (model, sender) = try phone()
        let agents = try XCTUnwrap(model.agents(computer: "mac1", workspace: Self.workspace))
        sender.opened()
        send("Fix the label", as: .task, sender)
        send("Look at the queue", as: .session, sender)
        XCTAssertEqual(sender.lines.map(Self.state), ["sending Fix the label", "sending Look at the queue"])
        XCTAssertEqual(mac.sent.values, [])

        model.start()

        try await waitUntil { model.queue.items.isEmpty }
        XCTAssertEqual(mac.sent.values, ["Fix the label", "Look at the queue"])
        XCTAssertEqual(sender.lines.map(Self.state), ["sent Fix the label", "sent Look at the queue"])
        XCTAssertNil(agents.arrived)
        model.disconnectAll()
    }

    func testUndoInTheQueueGivesTheTextBackToTheField() throws {
        let (model, sender) = try phone()
        sender.opened()
        send("Fix the label", as: .task, sender)
        sender.model.closed()

        model.queue.cancel(try XCTUnwrap(model.queue.items.first))

        XCTAssertEqual(sender.model.text, "Fix the label")
        XCTAssertEqual(sender.model.kind, .task)
        XCTAssertNil(sender.model.draft.trouble)
        XCTAssertEqual(model.queue.items, [])
    }

    func testAnUnknownOutcomeHasOneOwnerAndIsNeverSentAgain() async throws {
        mac.answers.withLock { $0["backlog.add"] = Data(#"{"error":{"code":"unknown","message":"the plugin stopped"}}"#.utf8) }
        let (model, sender) = try phone()
        sender.opened()
        send("Fix the label", as: .task, sender)
        sender.model.text = "Another thought"
        model.start()
        try await waitUntil { sender.lines.map(Self.state) == ["held Fix the label: Studio stopped answering"] }
        XCTAssertEqual(model.queue.items.count, 1)

        sender.putBack(try XCTUnwrap(sender.lines.first?.id))

        XCTAssertEqual(sender.model.text, "Fix the label")
        XCTAssertEqual(sender.model.draft.trouble?.text, "Studio stopped answering. It may have gone through: check before you send it again.")
        XCTAssertEqual(sender.lines.map(Self.state), ["held Another thought: "])
        XCTAssertEqual(model.queue.items, [])
        XCTAssertEqual(mac.sent.values, ["Fix the label"])
        model.disconnectAll()
    }

    func testARefusalComesBackIntoTheEmptyOpenField() async throws {
        mac.answers.withLock { $0["factory.idea"] = Data(#"{"error":{"code":"refused","message":"the board is off"}}"#.utf8) }
        let (model, sender) = try phone()
        model.start()
        try await waitUntil { model.connection("mac1")?.state == .online }
        sender.opened()
        sender.model.text = "A wish"
        let thought = CaptureThought(text: "A wish", kind: .card, board: "fb_1")
        sender.model.text = ""
        model.queue.enqueue(CaptureSender.item(thought, computer: "mac1", workspace: Self.workspace))
        model.flushQueue(try XCTUnwrap(model.connection("mac1")))

        try await waitUntil { sender.model.text == "A wish" }
        XCTAssertEqual(sender.model.draft.trouble?.text, "Not sent: the board is off")
        XCTAssertEqual(sender.model.draft.board, "fb_1")
        XCTAssertEqual(model.queue.items, [])
        model.disconnectAll()
    }

    func testADraftIsKeptUntilItsWorkspaceIsGone() async throws {
        let (_, first) = try phone()
        first.model.text = "Half a thought"
        let (model, second) = try phone()
        XCTAssertEqual(second.model.text, "Half a thought")

        mac.spaces.withLock { $0 = #"[{"id":"prj_00000000000000f2","name":"other","folders":[]}]"# }
        model.start()
        try await waitUntil { model.connection("mac1")?.state == .online && model.captures.isEmpty }

        XCTAssertEqual(try phone().1.model.text, "")
        model.disconnectAll()
    }

    func testAThoughtForAPluginThatIsOffComesBackWithTheReason() async throws {
        var clock = Date(timeIntervalSince1970: 1000)
        let queue = ActionQueue(file: nil, now: { clock })
        var refused: [String?] = []
        queue.onFailed = { refused.append($0.failure) }
        queue.enqueue(CaptureSender.item(CaptureThought(text: "Fix the label", kind: .task), computer: "mac1", workspace: Self.workspace))
        let runner = OutboxRunner()
        let off: (String) -> Bool = { $0 != BacklogCommand.add }

        _ = await queue.flush(computer: "mac1", runner: runner, supports: off)
        XCTAssertEqual(queue.nextWait(computer: "mac1"), ActionQueue.pluginGrace)
        clock += ActionQueue.pluginGrace
        _ = await queue.flush(computer: "mac1", runner: runner, supports: off, online: false)
        queue.reconnected(computer: "mac1")
        _ = await queue.flush(computer: "mac1", runner: runner, supports: off)
        XCTAssertEqual(refused, [], "a Mac that has just come back may still be starting its plugins")
        clock += ActionQueue.pluginGrace
        _ = await queue.flush(computer: "mac1", runner: runner, supports: off)

        XCTAssertEqual(refused, ["Backlog is off or not running"])
        XCTAssertEqual(queue.notes, [])
        XCTAssertEqual(runner.sent.count, 0)
    }

    func testAPluginThatComesBackInTimeGetsTheThoughtAtOnce() async throws {
        let queue = ActionQueue(file: nil)
        queue.enqueue(CaptureSender.item(CaptureThought(text: "Fix the label", kind: .task), computer: "mac1", workspace: Self.workspace))
        let runner = OutboxRunner()

        _ = await queue.flush(computer: "mac1", runner: runner, supports: { _ in false })
        _ = await queue.flush(computer: "mac1", runner: runner, supports: { _ in true })

        XCTAssertEqual(runner.sent.map(\.id), [BacklogCommand.add])
        XCTAssertEqual(queue.items, [])
    }

    func testAMacWithoutThePluginGivesTheTextBackToTheOpenSheet() async throws {
        mac.greeting.withLock { $0 = Self.hello.replacingOccurrences(of: #""backlog.add","#, with: "") }
        let (model, sender) = try phone(sleep: { try await Task.sleep(for: min($0, .milliseconds(20))) }, now: { Date(timeIntervalSinceReferenceDate: Date.now.timeIntervalSinceReferenceDate * 1000) })
        model.start()
        try await waitUntil { model.connection("mac1")?.state == .online }
        sender.opened()
        send("Fix the label", as: .task, sender)

        try await waitUntil { sender.model.text == "Fix the label" }
        XCTAssertEqual(sender.model.draft.trouble?.text, "Not sent: Backlog is off or not running")
        XCTAssertEqual(mac.sent.values, [])
        model.disconnectAll()
    }

    private static func state(_ line: CaptureLine) -> String {
        switch line {
        case .held(let held): "held \(held.text): \(held.trouble?.short ?? "")"
        case .sending(let thought): "sending \(thought.text)"
        case .sent(let sent): "sent \(sent.title)"
        }
    }
}
