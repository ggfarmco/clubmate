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

    private static func state(_ line: CaptureLine) -> String {
        switch line {
        case .held(let held): "held \(held.text): \(held.trouble?.short ?? "")"
        case .sending(let thought): "sending \(thought.text)"
        case .sent(let sent): "sent \(sent.title)"
        }
    }
}
