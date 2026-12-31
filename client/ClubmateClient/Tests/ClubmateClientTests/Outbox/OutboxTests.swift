import ClubmateProtocol
import Foundation
import XCTest

@testable import ClubmateClient

private actor Channel: CoreChannel {
    nonisolated let notifications = AsyncStream<ChannelNotification> { _ in }
    private let loses: Bool
    private(set) var calls: [ScreenAct] = []

    init(loses: Bool) {
        self.loses = loses
    }

    func call(_ method: String, _ params: JSONValue) throws -> JSONValue {
        calls.append(try params.decode(ScreenAct.self))
        if loses { throw ChannelError.lost }
        return try JSONValue.encoding(ScreenActed(ok: true))
    }

    func close() {}
}

@MainActor
final class OutboxTests: XCTestCase {
    private func storage(_ folder: URL) throws -> Storage {
        try Storage(folder: folder, fold: { screen, _ in screen })
    }

    private func folder() -> URL {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString, directoryHint: .isDirectory)
        addTeardownBlock { try? FileManager.default.removeItem(at: folder) }
        return folder
    }

    private func until(_ met: () -> Bool) async throws {
        let deadline = ContinuousClock.now + .seconds(10)
        while !met() {
            guard ContinuousClock.now < deadline else { return XCTFail("the queue did not get there") }
            try await Task.sleep(for: .milliseconds(5))
        }
    }

    func testLostReplyRepeatsTheSameRequestAfterARestart() async throws {
        try await checkReplay(ScreenAct(workspace: "w1", route: "agents.new", params: ["from": "agt_2222222222222222"], node: "start",
            action: "continue", value: .object(["session": .string("agt_3333333333333333"), "text": .string("lemon")]), requestId: "rq_2"))
        try await checkReplay(ScreenAct(workspace: "w1", route: "backlog.task", node: "done", action: "done", requestId: "r1"))
        try await checkReplay(ScreenAct(workspace: "w1", route: "agents.session", node: "sid/composer", action: "send", value: .object(["text": .string("again")]), requestId: "r1"))
    }

    private func checkReplay(_ act: ScreenAct) async throws {
        let folder = folder()
        let first = try await Outbox.open(storage(folder))
        try await first.goOffline("c1")
        try await first.enqueue(QueuedAction(act: act, computer: "c1", object: "task/48", title: "Mark #48 done", at: .now))
        let lost = Channel(loses: true)
        try await first.connectAdmitted("c1", .init(channel: lost, local: false))
        try await until { first.actions.first?.nextTry != nil }
        first.disconnect("c1")
        let attempts = await lost.calls
        XCTAssertEqual(attempts, [act])
        do {
            try await first.cancel(act.requestId)
            XCTFail("an action that was sent was undone")
        } catch {
            XCTAssertEqual(error as? OutboxError, .alreadySent)
        }

        let second = try await Outbox.open(storage(folder))
        let channel = Channel(loses: false)
        try await second.connectAdmitted("c1", .init(channel: channel, local: false))
        try await until { second.actions.isEmpty }
        let calls = await channel.calls
        XCTAssertEqual(calls, [act])
    }

    /// The line and a new pairing can both end the same actions while the first write goes on.
    func testAnEndedActionIsNotSentAfterARestart() async throws {
        typealias End = @MainActor (Outbox) -> Task<Void, any Error>
        let revoked: End = { $0.revoked("c1") }, unsure: End = { $0.unsure("c1") }
        for (ends, state) in [([revoked], QueuedAction.State.refused), ([revoked, revoked], .refused), ([revoked, unsure], .refused), ([unsure, revoked], .refused), ([unsure], .asks)] {
            let folder = folder(), first = try await Outbox.open(storage(folder))
            let act = ScreenAct(workspace: "w1", route: "backlog.task", node: "done", action: "done", requestId: "r1")
            try await first.enqueue(QueuedAction(act: act, computer: "c1", object: "task/48", title: "Mark #48 done", at: .now))
            for write in ends.map({ $0(first) }) { try await write.value }
            XCTAssertEqual(first.actions.map(\.state), [state])

            let second = try await Outbox.open(storage(folder)), channel = Channel(loses: false)
            XCTAssertEqual(second.actions.map(\.state), [state])
            try await second.connectAdmitted("c1", .init(channel: channel, local: false))
            try await Task.sleep(for: .milliseconds(50))
            let calls = await channel.calls
            XCTAssertEqual(calls, [])
        }
    }

    func testQuickEntryLeavesAnIndependentNewSessionDraftAlone() async throws {
        let storage = try storage(folder())
        let outbox = try await Outbox.open(storage)
        let page = ScreenRef(workspace: WorkspaceRef(computer: "c1", workspace: "w1"), route: "agents.new")
        let current: JSONValue = .object(["fields": .object(["start": .string("Other task")])])
        storage.type(page, current)
        try await storage.flush()
        let act = ScreenAct(workspace: "w1", route: page.route, node: "start", action: "start", requestId: "r1")
        let draft = ActionDraft(ref: page, value: .object(["fields": .object(["start": .string("Quick")])]))
        try await outbox.enqueueFromQuickEntry(QueuedAction(act: act, computer: "c1", object: "session", title: "Start", at: .now, draft: draft))
        let after = try await storage.draft(page)
        XCTAssertEqual(after, current)
        do {
            try await outbox.cancel("r1")
            XCTFail("An existing draft must not be overwritten")
        } catch OutboxError.newerDraft(let ref) { XCTAssertEqual(ref, page) }
        XCTAssertEqual(outbox.actions.first?.id, "r1")
    }

    func testTextTypedAfterThePressStaysWholeWithUndo() async throws {
        let storage = try storage(folder())
        let outbox = try await Outbox.open(storage)
        let page = ScreenRef(workspace: WorkspaceRef(computer: "c1", workspace: "w1"), route: "backlog.new")
        let sent = JSONValue.object(["title": .string("A"), "note": .string("of A")]), newer = JSONValue.object(["title": .string("B")])
        storage.type(page, sent)
        let act = ScreenAct(workspace: "w1", route: "backlog.new", node: "form", action: "add", requestId: "r1")
        let press = Task { try await outbox.enqueue(QueuedAction(act: act, computer: "c1", object: "add/1", title: "Add A", at: .now, draft: ActionDraft(ref: page, value: sent))) }
        try await until { !outbox.actions.isEmpty }
        storage.type(page, newer)
        try await press.value
        do {
            try await outbox.cancel("r1")
            XCTFail("Undo went over newer text")
        } catch {
            XCTAssertEqual(error as? OutboxError, .newerDraft(page))
        }
        let draft = try await storage.draft(page)
        XCTAssertEqual(draft, newer)
        XCTAssertEqual(outbox.actions.map(\.id), ["r1"])
    }

    func testASaveThatFailsLeavesTheTextOrTheEntryNeverBoth() async throws {
        for heals in [true, false] {
            let folder = folder(), storage = try storage(folder), outbox = try await Outbox.open(storage)
            let page = ScreenRef(workspace: WorkspaceRef(computer: "c1", workspace: "w1"), route: "backlog.new")
            let text = JSONValue.object(["title": .string("A")])
            storage.type(page, text)
            try await storage.flush()
            let other = try Database(folder.appending(path: KeptStore.name), version: 1, schema: "", synchronous: "FULL")
            try other.run("CREATE TRIGGER full BEFORE INSERT ON queue \(heals ? "WHEN NOT EXISTS(SELECT 1 FROM meta WHERE key='tried')" : "") BEGIN SELECT RAISE(FAIL, 'full'); END")
            let channel = Channel(loses: true)
            try await outbox.connect("c1", client: queueClient("c1", TestQueueChannel(inner: channel, hostKey: nil), local: true)) { .local }
            let act = ScreenAct(workspace: "w1", route: "backlog.new", node: "form", action: "add", requestId: "r1")
            let press = Task { try await outbox.enqueue(QueuedAction(act: act, computer: "c1", object: "add/1", title: "Add A", at: .now, draft: ActionDraft(ref: page, value: text))) }
            try await until { outbox.actions.first?.unanswered == true }
            if heals { try other.run("INSERT INTO meta(key, value) VALUES('tried', '1')") }
            outbox.disconnect("c1")
            let failed = await press.result.isFailure
            let queued = try await storage.queued().map(\.id), draft = try await storage.draft(page)
            XCTAssertEqual(outbox.actions.map(\.id), queued)
            XCTAssertEqual(queued.isEmpty, draft == text)
            XCTAssertEqual(queued.isEmpty, failed)
            XCTAssertEqual(failed, !heals)
        }
    }

    func testOldQueueMovesEveryAction() async throws {
        let storage = try storage(folder())
        func item(_ id: String, _ command: String, _ target: String, sent: Bool) -> JSONValue {
            .object([
                "id": .string(id), "computer": .string("c1"), "workspace": .string("w1"), "session": .string(""), "kind": .string("command"),
                "title": .string(id), "at": .string("2026-12-20T10:00:00Z"), "attempted": .bool(sent), "name": .string(command), "place": .string(target),
            ])
        }
        let items = [false, true].flatMap { sent in
            [
                item("add-\(sent)", "backlog.add", "add/x", sent: sent), item("edit-\(sent)", "backlog.update", "task/48", sent: sent),
                item("detach-\(sent)", "factory.detach", "task/48", sent: sent), item("doc-\(sent)", "docs.open", "doc", sent: sent),
                item("capture-\(sent)", "backlog.add", "capture/x", sent: sent), item("agent-\(sent)", "agents.prompt", "session/agt_1", sent: sent),
            ]
        }

        for _ in 0..<2 { try await LegacyImport(storage: storage).run(items.filter(LegacyImport.moves), drafts: nil) }

        XCTAssertEqual(items.filter { !LegacyImport.moves($0) }.compactMap { $0["id"]?.stringValue }, [])
        let old = try await BeforeUpdate.open(storage)
        XCTAssertEqual(old.entries.map(\.id), ["add-false", "edit-false", "detach-false", "doc-false", "capture-false", "agent-false", "add-true", "edit-true", "detach-true", "doc-true", "capture-true", "agent-true"])
        XCTAssertEqual(old.entries.filter(\.sent).count, 6)
    }
}

private extension Result {
    var isFailure: Bool { if case .failure = self { true } else { false } }
}

extension OutboxTests {
    func testUpgradeCollectsHeldTextAnswersAndReportsOnce() async throws {
        let storage = try storage(folder())
        let suite = UUID().uuidString
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        var draft = CaptureDraft()
        draft.text = "Unfinished"
        draft.queue = [CaptureThought(id: "thought", text: "Idea", kind: .card)]
        draft.held = [CaptureHeld(id: "held", text: "Held"), CaptureHeld(id: "prompt", text: "Question")]
        CaptureDraftStore(defaults: defaults, workspace: "m|w").save(draft)
        let items: [JSONValue] = ["connect", "archive", "report", "prompt"].map { kind in
            .object(["computer": .string("m"), "workspace": .string("w"), "kind": .string(kind == "prompt" ? "command" : kind),
                     "text": .string(kind == "prompt" ? "Question" : kind), "id": .string(kind)])
        }
        let importer = LegacyImport(storage: storage)
        try await importer.run(items, drafts: defaults)
        XCTAssertNil(defaults.data(forKey: "captureDraft.m|w"))
        try await importer.run(items, drafts: defaults)
        let page = try await BeforeUpdate.open(storage)
        XCTAssertTrue(page.opensByItself)
        XCTAssertEqual(page.entries.count, 7)
        XCTAssertEqual(page.entries.filter { $0.text == "Question" }.count, 1)
        try await page.shown()
        try await page.dismiss("held")
        let again = try await BeforeUpdate.open(storage)
        XCTAssertFalse(again.opensByItself)
        XCTAssertEqual(again.entries.count, 6)
        let outbox = try await Outbox.open(storage)
        XCTAssertTrue(outbox.actions.isEmpty)
    }
}

extension OutboxTests {
    func testSessionAfterRelaunchWithAndWithoutRevocation() async throws {
        for revoked in [false, true] {
            let folder = folder()
            let first = try await Outbox.open(storage(folder))
            let act = ScreenAct(workspace: "w1", route: "agents.new", node: "start", action: "start",
                value: .object(["session": .string("agt_0123456789abcdef"), "text": .string("First")]), requestId: "rq_1")
            try await first.goOffline("c1")
            try await first.enqueue(QueuedAction(act: act, computer: "c1", object: "agents.new/start", title: "New Session", at: .now))
            if revoked { try await first.revoked("c1").value }
            let second = try await Outbox.open(storage(folder))
            let channel = Channel(loses: false)
            try await second.connectAdmitted("c1", .init(channel: channel, local: false))
            if revoked {
                XCTAssertEqual(second.actions.map(\.state), [.refused])
                try await Task.sleep(for: .milliseconds(50))
            } else {
                try await until { second.actions.isEmpty }
            }
            let calls = await channel.calls
            XCTAssertEqual(calls, revoked ? [] : [act])
        }
    }
}

extension OutboxTests {
    func testOldGraphDecisionIsCopyable() throws {
        for decision in ["once", "reject"] {
            let item: JSONValue = .object(["id": .string("q"), "kind": .string("command"), "computer": .string("mac"),
                "name": .string("agents.graph-approve"), "args": .object(["id": .string("run_22"), "node": .string("build"), "decision": .string(decision)])])
            let text = try XCTUnwrap(LegacyRules.entry(item)?.text)
            for word in [decision, "run_22", "build"] { XCTAssertTrue(text.contains(word)) }
        }
    }
}

extension OutboxTests {
    func testDisconnectBeforeScheduledLocalSendLeavesActionUntouched() async throws {
        let queue = try await Outbox.open(storage(folder()))
        let act = ScreenAct(workspace: "w1", route: "backlog.task", node: "done", action: "done", requestId: "r1")
        try await queue.enqueue(.init(act: act, computer: "c1", object: "task", title: "Done", at: .now))
        let channel = Channel(loses: false)
        try await queue.connect("c1", client: queueClient("c1", TestQueueChannel(inner: channel, hostKey: nil), local: true)) { .local }
        queue.disconnect("c1")
        try await Task.sleep(for: .milliseconds(50))
        XCTAssertNil(queue.actions.first?.nextTry)
        let calls = await channel.calls
        XCTAssertEqual(calls, [])
    }
}
