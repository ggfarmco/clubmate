import ClubmateProtocol
import Foundation
import XCTest

@testable import ClubmateClient

/// The text that a person did not send stays: in the queue, or back in its page.
@MainActor
final class OutboxTransitionTests: XCTestCase {
    private let page = ScreenRef(workspace: WorkspaceRef(computer: "c1", workspace: "w1"), route: "backlog.task")
    private let now = Date(timeIntervalSinceReferenceDate: 820_000_000)

    private func folder() -> URL {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString, directoryHint: .isDirectory)
        addTeardownBlock { try? FileManager.default.removeItem(at: folder) }
        return folder
    }

    private func item(_ id: String, _ text: String, at: Date = .now) -> QueuedAction {
        let act = ScreenAct(workspace: "w1", route: page.route, node: "note", action: "save", value: .object(["seen": .string("v1"), "note": .string(text)]), seen: "v1", requestId: id)
        return QueuedAction(act: act, computer: "c1", object: "task/48", title: "Save", at: at, text: text, draft: ActionDraft(ref: page, value: .string(text)))
    }

    private func run(_ entry: OutboxEntry, _ events: OutboxEvent...) -> (entry: OutboxEntry, effects: [OutboxEffect]) {
        events.reduce((entry, [])) { OutboxRules.next($0.0, $1) }
    }

    func testTransitionsKeepTheText() throws {
        let action = item("r1", "hello", at: now), resting = OutboxEntry(action: action)
        let calling = run(resting, .pick(attempt: 1), .begin(attempt: 1)).entry

        // A restart during a call: the same request goes out again, and nobody can undo it.
        let restarted = run(OutboxEntry(action: calling.action), .pick(attempt: 1), .begin(attempt: 1))
        XCTAssertEqual(restarted.effects, [.write])
        XCTAssertTrue(restarted.entry.action.unanswered)
        XCTAssertEqual(run(calling, .undo).effects, [])

        // The disk is full before the call: it did not go out, so it can still be undone.
        let unsent = run(calling, .notSaved, .notWritten(now)).entry
        XCTAssertEqual(unsent.disk, .behind)
        XCTAssertEqual(run(unsent, .undo).effects, [.giveBack])
        // The disk is full at the end: the end is not shown, and the request is asked for again.
        let unended = run(calling, .answered(.refused(.refusal("refused", "No")), now), .notSaved, .notRecorded(now)).entry
        XCTAssertEqual(unended.action.state, .retrying)

        // Undo finds newer text in the page: the entry stays as it was.
        XCTAssertEqual(run(resting, .undo, .notReturned).entry, resting)

        // Access is revoked in each step: the text stays, nothing goes out, and a late answer changes nothing.
        let steps = [resting, run(resting, .pick(attempt: 1)).entry, calling, run(resting, .undo).entry, run(resting, .replace(by: "r2")).entry]
        for entry in steps {
            let ended = OutboxRules.cutOff(entry.action)
            let doubted = run(entry, .end(ended), .end(OutboxRules.unsure(entry.action))).entry
            XCTAssertEqual(doubted.end, ended)
            XCTAssertEqual(run(doubted, .answered(.landed(ScreenActed(ok: true)), now)).effects, [])
            let shown = run(doubted, .saved(ended), .callOver(attempt: 1), .notReturned, .restore).entry
            XCTAssertEqual(shown, OutboxEntry(action: ended))
            XCTAssertEqual(shown.action.text, "hello")
        }

        // Only an answer of the core or the person takes it off the disk.
        XCTAssertEqual(run(calling, .answered(.landed(ScreenActed(ok: true)), now)).effects.last, .remove)
        for outcome in [OutboxRules.Outcome.notSent, .lost, .unsupported, .refused(.refusal("stale", "")), .rejected(.refusal("gone", "")), .passing(.refusal("busy", ""))] {
            XCTAssertFalse(run(calling, .answered(outcome, now)).effects.contains(.remove))
        }
    }

    func testAFileOfAnOlderBuildAndAStateOfANewerOneKeepEveryText() async throws {
        let folder = folder(), file = folder.appending(path: KeptStore.name)
        _ = try Storage(folder: folder, fold: { screen, _ in screen })
        let db = try Database(file, version: 1, schema: "", synchronous: "FULL")
        let source = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent().appending(path: "Fixtures/queue-before-68.json")
        var bodies = try JSONDecoder().decode([JSONValue].self, from: Data(contentsOf: source))
        let newer = try JSONValue.encoding(item("rq_newer", "text newer"))
        guard case .object(var fields) = newer else { return XCTFail("not an object") }
        fields["state"] = .string("parked")
        bodies.append(.object(fields))
        for body in bodies {
            let id = try XCTUnwrap(body["act"]?["requestId"]?.stringValue)
            try db.run("INSERT INTO queue(id, computer, body) VALUES(?, 'c1', ?)", .text(id), .blob(StorageCoding.data(body)))
        }

        let queue = try await Outbox.open(Storage(folder: folder, fold: { screen, _ in screen }))
        XCTAssertEqual(queue.actions.map(\.text), bodies.map { $0["text"]?.stringValue })
        let kept = try XCTUnwrap(queue.actions.last)
        XCTAssertEqual(OutboxWords.row(kept, computer: "Mac", online: true, now: .now).buttons.map(\.answer), [.copy, .dismiss])
        try await queue.revoked("c1").value
        let states = try db.rows("SELECT body FROM queue ORDER BY seq") { try StorageCoding.value($0.blob(0)) as JSONValue }.map { $0["state"]?.stringValue }
        XCTAssertEqual(states.last, "parked")
        try await queue.dismiss("rq_newer")
        let left = try db.rows("SELECT id FROM queue") { $0.text(0) }
        XCTAssertEqual(left.count, bodies.count - 1)
    }

    func testAnEditThatIsNotSavedGivesTheOneBeforeItBack() async throws {
        let folder = folder(), storage = try Storage(folder: folder, fold: { screen, _ in screen }), queue = try await Outbox.open(storage)
        try await queue.enqueue(item("r1", "first"))
        let db = try Database(folder.appending(path: KeptStore.name), version: 1, schema: "", synchronous: "FULL")
        try db.run("CREATE TRIGGER full BEFORE INSERT ON queue BEGIN SELECT RAISE(FAIL, 'full'); END")
        do {
            try await queue.enqueue(item("r2", "second"))
            XCTFail("The disk is full")
        } catch { XCTAssertEqual(error as? OutboxError, .notKept(mayHaveRun: false)) }
        XCTAssertEqual(queue.actions.map(\.text), ["first"])
        try db.run("DROP TRIGGER full")
        try await queue.enqueue(item("r3", "third"))
        XCTAssertEqual(queue.actions.map(\.text), ["third"])
        let kept = try await storage.queued()
        XCTAssertEqual(kept.map(\.id), ["r3"])
    }
}
