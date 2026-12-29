import ClubmateProtocol
import Foundation
import XCTest

@testable import ClubmateClient

private actor ControlledChannel: QueueChannel {
    nonisolated let hostKey: Data?
    nonisolated let notifications: AsyncStream<ChannelNotification>
    let events: AsyncStream<ChannelNotification>.Continuation
    var list: JSONValue?
    let hold: Bool
    var reading: CheckedContinuation<JSONValue, any Error>?
    var sent: CheckedContinuation<JSONValue, any Error>?
    var calls: [ScreenAct] = []

    init(key: Data? = Data([1]), list: JSONValue? = .array([.object(["id": .string("w")])]), hold: Bool = false) {
        hostKey = key
        self.list = list
        self.hold = hold
        (notifications, events) = AsyncStream.makeStream()
    }

    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        switch method {
        case "workspace.list":
            if let list { return list }
            return try await withCheckedThrowingContinuation { reading = $0 }
        case "ui.act":
            calls.append(try params.decode(ScreenAct.self))
            if hold { return try await withCheckedThrowingContinuation { sent = $0 } }
            return try JSONValue.encoding(ScreenActed(ok: true))
        default: return .null
        }
    }

    func releaseList(_ value: JSONValue? = nil) {
        if let value { reading?.resume(returning: value) }
        else { reading?.resume(throwing: ChannelError.lost) }
        reading = nil
    }

    func releaseSend() throws {
        sent?.resume(returning: try JSONValue.encoding(ScreenActed(ok: true)))
        sent = nil
    }

    func close() { events.finish() }
}

@MainActor
final class AdmissionQueueTests: XCTestCase {
    let ref = WorkspaceRef(computer: "B", workspace: "w")
    let visible = JSONValue.array([.object(["id": .string("w")])])

    private func store() throws -> Storage {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        addTeardownBlock { try? FileManager.default.removeItem(at: folder) }
        return try Storage(folder: folder, fold: { screen, _ in screen })
    }

    private func item(_ id: String = "r", at: Date = .now) -> QueuedAction {
        let act = ScreenAct(workspace: "w", route: "backlog.task", node: "title", action: "edit",
                            value: .object(["seen": .string("v1")]), seen: "v1", requestId: id)
        return QueuedAction(act: act, computer: "B", object: "task", title: "Edit", at: at, text: "  hello\nworld  ")
    }

    private func wait(_ ready: () async -> Bool) async throws {
        for _ in 0..<200 {
            if await ready() { return }
            try await Task.sleep(for: .milliseconds(5))
        }
        throw ChannelError.lost
    }

    private func silent(_ channel: ControlledChannel) async throws {
        try await Task.sleep(for: .milliseconds(30))
        let calls = await channel.calls
        XCTAssertEqual(calls, [])
    }

    func testListCannotOutliveDisconnectEventFailureOrNextJoin() async throws {
        let queue = try await Outbox.open(store())
        try await queue.goOffline("B")
        try await queue.enqueue(item())
        for reason in ["disconnect", "event", "failure", "replace"] {
            let channel = ControlledChannel(list: nil)
            let client = try queueClient("B", channel)
            let join = Task { try await queue.connect("B", client: client) { queueTrust() } }
            try await wait { await channel.reading != nil }
            queue.retry("B")
            try await silent(channel)
            switch reason {
            case "disconnect": queue.disconnect("B")
            case "event":
                let event = BusEvent(seq: 1, topic: "workspace.deleted", workspace: "w")
                channel.events.yield(.init(method: "bus.event", params: .object(["event": try .encoding(event)])))
                try await wait { client.access == nil }
            case "replace":
                let next = ControlledChannel(list: .array([]))
                try await queue.connect("B", client: queueClient("B", next)) { queueTrust() }
            default: break
            }
            await channel.releaseList(reason == "failure" ? nil : visible)
            do { _ = try await join.value; XCTFail(reason) } catch {}
            queue.retry("B")
            try await silent(channel)
        }
        XCTAssertEqual(queue.actions, [item(at: try XCTUnwrap(queue.actions.first?.at))])
    }

    func testDeniedProofAndHiddenWorkspaceNeverSendAcrossRestart() async throws {
        let storage = try store()
        let first = try await Outbox.open(storage)
        try await first.goOffline("B")
        try await first.enqueue(item())
        for reason in ["person", "device", "rights", "machine", "generation", "key", "pending", "hidden", "duplicate", "computer"] {
            let queue = try await Outbox.open(storage)
            var list = visible
            if reason == "hidden" { list = .array([.object(["id": .string("w"), "hidden": .bool(true)])]) }
            if reason == "duplicate" { list = .array(Array(repeating: .object(["id": .string("w")]), count: 2)) }
            let channel = ControlledChannel(key: Data([reason == "key" ? 2 : 1]), list: list)
            var sign = try queueClient("B", ControlledChannel()).signedIn
            switch reason {
            case "person": sign.subject.person = "other"
            case "device": sign.subject.device = "other"
            case "rights": sign.subject.rights.removeAll { $0 == "agent.prompt" }
            case "computer": sign.computer.id = "A"
            default: break
            }
            let client = ClientLine(channel: channel, signedIn: sign)
            do {
                try await queue.connect("B", client: client) {
                    .remote(hostKey: Data([1]), device: "phone", machineGeneration: reason == "machine" ? "x" : "m",
                            deviceGeneration: reason == "generation" ? "x" : "d", replacementPending: reason == "pending")
                }
                XCTAssertEqual(reason, "hidden")
            } catch { XCTAssertNotEqual(reason, "hidden") }
            XCTAssertThrowsError(try client.admission(for: ref))
            queue.retry("B")
            try await queue.confirm("r")
            try await silent(channel)
            XCTAssertEqual(queue.actions.first?.tries, 0)
        }
    }

    func testExpiredManualSendNeedsLiveProofAndPreservesSeenAndRequest() async throws {
        let queue = try await Outbox.open(store())
        let old = item(at: Date.now.addingTimeInterval(-OutboxRules.life))
        try await queue.goOffline("B")
        try await queue.enqueue(old)
        do { try await queue.enqueue(old); XCTFail("duplicate") } catch { XCTAssertEqual(error as? OutboxError, .sameRequest) }
        let channel = ControlledChannel()
        let client = try queueClient("B", channel)
        final class Bundle { var trusted = true }
        let bundle = Bundle()
        try await queue.connect("B", client: client) { bundle.trusted ? queueTrust() : nil }
        XCTAssertEqual(queue.actions.first?.state, .asks)
        bundle.trusted = false
        try await queue.confirm("r")
        queue.retry("B")
        try await silent(channel)
        XCTAssertEqual(queue.actions.first?.state, .asks)
        try await queue.connect("B", client: client) { queueTrust() }
        try await queue.confirm("r")
        try await wait { queue.actions.isEmpty }
        let acts = await channel.calls
        XCTAssertEqual(acts, [old.act])
    }

    func testNewGenerationStopsUnansweredActionAndLateSuccess() async throws {
        let storage = try store(), queue = try await Outbox.open(storage)
        let old = ControlledChannel(hold: true)
        try await queue.connect("B", client: queueClient("B", old)) { queueTrust() }
        try await queue.enqueue(item())
        try await wait { await old.sent != nil }
        queue.disconnect("B")
        let restarted = try await Outbox.open(storage)
        let next = ControlledChannel()
        try await restarted.connect("B", client: queueClient("B", next, generation: "new")) { queueTrust("new") }
        try await old.releaseSend()
        restarted.retry("B")
        try await silent(next)
        let again = try await Outbox.open(storage)
        XCTAssertEqual(again.actions.first?.state, .mayHaveRun)
        XCTAssertEqual(again.actions.first?.text, item().text)
    }

    func testRetiredIDReturnsAfterRestartOnlyNewTextCanSend() async throws {
        let storage = try store(), queue = try await Outbox.open(storage)
        let first = try await queue.switchLocal(from: storage.localHistory(), to: "B", pending: false)
        let old = ControlledChannel(key: nil, hold: true)
        try await queue.connect("B", client: queueClient("B", old, local: true)) { .local }
        try await queue.enqueue(item())
        try await wait { await old.sent != nil }
        queue.freeze("B")
        let page = ScreenRef(workspace: ref, route: "agents.new")
        let draft = String(repeating: "draft\n", count: 500)
        storage.type(page, .object(["fields": .object(["start": .string(draft)])]))
        let waiting = try await queue.switchLocal(from: first, to: "A", pending: true)
        XCTAssertEqual(waiting.retiredRequests, ["r"])
        XCTAssertTrue(queue.actions.isEmpty)
        try await old.releaseSend()
        for id in ["A", "B"] {
            if id == "B" {
                _ = try await queue.switchLocal(from: waiting, to: id, pending: false)
            }
            let next = ControlledChannel(key: nil)
            let restarted = try await Outbox.open(storage)
            try await restarted.connect(id, client: queueClient(id, next, local: true)) { .local }
            restarted.retry(id)
            try await restarted.answer(.sendNow, to: item())
            do { try await restarted.enqueue(item()); XCTFail("replayed") } catch { XCTAssertEqual(error as? OutboxError, .sameRequest) }
            try await silent(next)
            let entries = try await restarted.recovery(for: .init(retired: ["B", "B"]))
            XCTAssertEqual(entries.map(\.workspace), [ref, ref])
            XCTAssertEqual(entries.map(\.text), [draft, item().text!])
            let previous = try await storage.draft(page)
            XCTAssertNil(previous)
            if id == "B" {
                try await restarted.enqueue(item("fresh"))
                try await wait { restarted.actions.isEmpty }
                let calls = await next.calls
                XCTAssertEqual(calls.map(\.requestId), ["fresh"])
            }
        }
    }

    func testExplicitForgetDropsOnlySelectedComputer() async throws {
        let storage = try store(), queue = try await Outbox.open(storage)
        try await queue.enqueue(item())
        var other = item("other")
        other.computer = "A"
        try await queue.enqueue(other)
        try await queue.forget("B")
        let restarted = try await Outbox.open(storage)
        XCTAssertEqual(restarted.actions.map(\.id), ["other"])
        let removed = try await storage.unsent(of: "B")
        XCTAssertTrue(removed.isEmpty)
    }
}

extension AdmissionQueueTests {
    func testRecoveryKeepsWhitespaceAndPlainDocumentText() async throws {
        let storage = try store(), queue = try await Outbox.open(storage)
        let page = ScreenRef(workspace: ref, route: "agents.askdoc")
        let json = #"{"op":"comment","b":"b1","text":"  remember  ","previous":""}"#
        let key = try XCTUnwrap(DocumentEdit("doc", json)?.key)
        storage.type(page, .object(["fields": .object([key: .string(json), "input": .string(" \n ")])]))
        let first = try await queue.switchLocal(from: storage.localHistory(), to: "B", pending: false)
        _ = try await queue.switchLocal(from: first, to: "waiting", pending: true)
        let entries = try await queue.recovery(for: .init(retired: ["B"]))
        XCTAssertEqual(entries.map(\.text), ["  remember  ", " \n "])
    }

    func testInvalidStoredRequestOrConflictingSeenNeverGoesOut() async throws {
        let storage = try store()
        var wrong = item("valid")
        wrong.act.seen = "other"
        var change = StorageChange()
        change.queued = [wrong, item("invalid id")]
        try await storage.apply(change)
        let queue = try await Outbox.open(storage), channel = ControlledChannel()
        try await queue.connect("B", client: queueClient("B", channel)) { queueTrust() }
        queue.retry("B")
        try await silent(channel)
    }
}

extension AdmissionQueueTests {
    func testFailedRetirementKeepsQueueFrozenUntilRetry() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        let queue = try await Outbox.open(storage)
        try await queue.enqueue(item())
        let db = try Database(folder.appending(path: KeptStore.name), version: 1, schema: "", synchronous: "FULL")
        let first = try await queue.switchLocal(from: storage.localHistory(), to: "B", pending: false)
        try db.run("CREATE TRIGGER reject_archive BEFORE INSERT ON meta BEGIN SELECT RAISE(FAIL, 'full'); END")
        do { _ = try await queue.switchLocal(from: first, to: "waiting", pending: true); XCTFail("failed write") } catch {}
        let kept = try await storage.queued()
        XCTAssertEqual(kept.map(\.id), ["r"])
        let channel = ControlledChannel(key: nil)
        let client = try queueClient("B", channel, local: true)
        do {
            try await queue.connect("B", client: client) { .local }
            XCTFail("retirement is still pending")
        } catch { XCTAssertEqual(error as? AdmissionProblem, .pending) }
        try db.run("DROP TRIGGER reject_archive")
        let waiting = try await queue.switchLocal(from: first, to: "waiting", pending: true)
        _ = try await queue.switchLocal(from: first, to: "waiting", pending: true)
        _ = try await queue.switchLocal(from: waiting, to: "B", pending: false)
        let reopened = try await Outbox.open(Storage(folder: folder, fold: ScreenFold.fold))
        try await reopened.connect("B", client: client) { .local }
        let recovered = try await reopened.recovery(for: .init(retired: ["B"]))
        XCTAssertEqual(recovered.map(\.text), [item().text!])
        try await silent(channel)
    }

    func testLocalHostAdapterAndEventAfterList() async throws {
        let queue = try await Outbox.open(store())
        let channel = ControlledChannel(key: nil)
        let client = try queueClient("B", channel, local: true)
        queue.connect("B", .init(channel: channel, local: true))
        try await wait { (try? client.admission(for: self.ref)) != nil }
        let before = try client.admission(for: ref)
        let event = BusEvent(seq: 1, topic: "workspace.updated", workspace: "w")
        channel.events.yield(.init(method: "bus.event", params: .object(["event": try .encoding(event)])))
        try await wait {
            guard let current = try? client.admission(for: self.ref) else { return false }
            return current.line != before.line
        }
        try await queue.enqueue(item())
        try await wait { queue.actions.isEmpty }
        let sent = await channel.calls
        XCTAssertEqual(sent, [item().act])
        client.end()
        try await queue.enqueue(item("next"))
        queue.retry("B")
        try await Task.sleep(for: .milliseconds(30))
        let after = await channel.calls
        XCTAssertEqual(after, sent)
    }
}

extension AdmissionQueueTests {
    func testReviewLocalSwitch() async throws {
        for useQueue in [false, true] {
            let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
            defer { try? FileManager.default.removeItem(at: folder) }
            let storage = try Storage(folder: folder, fold: ScreenFold.fold)
            let first = try await storage.switchLocal(from: storage.localHistory(), to: "B", pending: false)
            let queue = try await Outbox.open(storage)
            try await queue.enqueue(item())
            let page = ScreenRef(workspace: ref, route: "agents.new")
            storage.type(page, .object(["fields": .object(["start": .string("draft")])]))
            queue.freeze("B")
            let back: LocalHistory
            if useQueue {
                let pending = try await queue.switchLocal(from: first, to: "waiting", pending: true)
                back = try await queue.switchLocal(from: pending, to: "B", pending: false)
                XCTAssertTrue(queue.actions.isEmpty)
                do { try await queue.enqueue(item()); XCTFail("replayed in memory") } catch OutboxError.sameRequest {}
            } else {
                // Storage committed before the old Outbox could see the result.
                let pending = try await storage.switchLocal(from: first, to: "waiting", pending: true)
                back = try await storage.switchLocal(from: pending, to: "B", pending: false)
            }
            XCTAssertEqual(back.retiredRequests, ["r"])
            let reopened = try Storage(folder: folder, fold: ScreenFold.fold)
            let next = try await Outbox.open(reopened)
            let channel = ControlledChannel(key: nil)
            try await next.connect("B", client: queueClient("B", channel, local: true)) { .local }
            next.retry("B")
            try await next.confirm("r")
            do { try await next.enqueue(item()); XCTFail("replayed from disk") } catch OutboxError.sameRequest {}
            try await silent(channel)
            reopened.type(page, .string("fresh draft"))
            try await next.enqueue(item("fresh"))
            try await wait { next.actions.isEmpty }
            let calls = await channel.calls
            XCTAssertEqual(calls.map(\.requestId), ["fresh"])
            let recovered = try await next.recovery(for: back.references)
            XCTAssertEqual(recovered.map(\.text), ["draft", item().text!])
            let retired = try await reopened.retiredUnsent(of: "B")
            XCTAssertEqual(retired.actions.map(\.id), ["r"])
            XCTAssertEqual(retired.drafts.map(\.ref), [page])
        }
    }

    func testReviewRealPair() async throws {
        for mode in ["automatic", "manual", "rotation", "unrelated key", "new machine", "no origin"] {
            let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
            defer { try? FileManager.default.removeItem(at: folder) }
            let storage = try Storage(folder: folder, fold: ScreenFold.fold)
            let vault = MemoryTokenVault(), file = folder.appending(path: "computers")
            func pair(_ number: Int) throws {
                let store = ComputerStore(file: file, vault: vault)
                var row = Computer(id: "B", name: "Mac", hosts: [], port: 47621)
                let key = Data(repeating: UInt8(mode == "new machine" ? 1 : number), count: 32)
                row.key = Tunnel.encodeKey(key)
                let attempt = try store.beginPairing(row)
                let machine = mode == "unrelated key" ? 1 : number
                let wire = #"{"machineGeneration":"m\#(machine)","deviceGeneration":"d\#(number)","operation":"\#(attempt.operation.uuidString)"}"#
                let proof = try JSONDecoder().decode(LineAdmission.self, from: Data(wire.utf8))
                try store.commit(attempt, proof: proof, hostKey: key, token: "token")
            }
            func join(_ queue: Outbox) async throws -> ControlledChannel {
                let store = ComputerStore(file: file, vault: vault)
                let row = try XCTUnwrap(store.trust(for: "B"))
                let key = try XCTUnwrap(row.currentKey)
                try store.verify("B", key: key)
                let channel = ControlledChannel(key: key)
                var sign = try queueClient("B", ControlledChannel(), generation: row.generation).signedIn
                let machine = try XCTUnwrap(row.machineGeneration)
                let operation = try XCTUnwrap(row.operation)
                let wire = #"{"machineGeneration":"\#(machine)","deviceGeneration":"\#(row.generation)","operation":"\#(operation.uuidString)"}"#
                sign.admission = try JSONDecoder().decode(LineAdmission.self, from: Data(wire.utf8))
                try await queue.connect("B", client: ClientLine(channel: channel, signedIn: sign)) {
                    .verified("B", device: "phone", in: store)
                }
                return channel
            }
            try pair(1)
            let first = try await Outbox.open(storage)
            if mode != "no origin" { _ = try await join(first) }
            first.disconnect("B")
            try await first.enqueue(item())
            if mode == "manual" { try await first.unsure("B").value }
            if mode == "rotation" {
                let store = ComputerStore(file: file, vault: vault)
                let operation = try XCTUnwrap(store.trust(for: "B")?.operation)
                let wire = #"{"machineGeneration":"m2","deviceGeneration":"d1","operation":"\#(operation.uuidString)"}"#
                try store.acceptSignIn(JSONDecoder().decode(LineAdmission.self, from: Data(wire.utf8)), for: "B",
                                       authenticatedBy: Data(repeating: 1, count: 32), current: Data(repeating: 2, count: 32))
            } else {
                try pair(2)
            }
            let second = try await Outbox.open(Storage(folder: folder, fold: ScreenFold.fold))
            let channel = try await join(second)
            if mode == "rotation" {
                try await wait { second.actions.isEmpty }
                let sent = await channel.calls
                XCTAssertEqual(sent, [item().act])
                continue
            }
            try await second.confirm("r")
            second.retry("B")
            try await silent(channel)
            XCTAssertEqual(second.actions.first?.typed, item().text)
            XCTAssertEqual(second.actions.first?.state, .refused)
            second.disconnect("B")
            let again = try await Outbox.open(Storage(folder: folder, fold: ScreenFold.fold))
            let current = try await join(again)
            try await again.answer(.sendNow, to: item())
            try await again.enqueue(item("fresh"))
            try await wait { again.actions.map(\.id) == ["r"] }
            let sent = await current.calls
            XCTAssertEqual(sent.map(\.requestId), ["fresh"], mode)
        }
    }
}

extension AdmissionQueueTests {
    func testMatchingGenerationStringsDoNotProveRotation() async throws {
        let storage = try store()
        let first = try await Outbox.open(storage)
        try await first.goOffline("B")
        try await first.enqueue(item())
        let second = try await Outbox.open(storage)
        let channel = ControlledChannel(key: Data([2]))
        try await second.connect("B", client: queueClient("B", channel)) {
            .remote(hostKey: Data([2]), device: "phone", machineGeneration: "m", deviceGeneration: "d", replacementPending: false)
        }
        try await second.confirm("r")
        second.retry("B")
        try await silent(channel)
        XCTAssertEqual(second.actions.first?.typed, item().text)
        XCTAssertFalse(try XCTUnwrap(second.actions.first).canUndo)
    }
}
