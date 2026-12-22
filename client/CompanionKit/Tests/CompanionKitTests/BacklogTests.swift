import Foundation
import XCTest

import CompanionKit

@MainActor
final class BacklogTests: XCTestCase {

    func testACancelledRefreshIsNotAnError() async {
        let runner = CancelledRunner()
        let store = BacklogStore(workspace: "w", runner: runner)
        await store.refresh()
        XCTAssertNil(store.error)
        XCTAssertFalse(store.fetched)
    }

    func testAWriteReplysCursorNeverBecomesSince() async throws {
        let runner = SyncRunner([
            BacklogCommand.list: [#"{"tasks":[{"id":7,"title":"Old","status":"todo"}],"removed":[],"order":[7],"cursor":"e.3","delta":false}"#, #"{"tasks":[],"removed":[],"cursor":"e.9","delta":true}"#],
            BacklogCommand.update: [#"{"id":7,"title":"Mine","status":"todo","cursor":"e.9"}"#],
        ])
        let store = BacklogStore(workspace: "w", runner: runner)
        await store.refresh()
        try await store.update(7, ["title": .string("Mine")])
        XCTAssertEqual(runner.args(BacklogCommand.update).first?["seen"], .string("e.3"))
        XCTAssertEqual(runner.args(BacklogCommand.list).map { $0["since"] }, [.string(""), .string("e.3")])
    }

    func testStaleRefusalPullsDeltaAndKeepsDraft() async throws {
        let runner = SyncRunner([
            BacklogCommand.list: [#"{"tasks":[{"id":7,"title":"Old","status":"todo"}],"removed":[],"order":[7],"cursor":"e.3","delta":false}"#, #"{"tasks":[{"id":7,"title":"Theirs","status":"todo"}],"removed":[],"cursor":"e.5","delta":true}"#],
            BacklogCommand.update: ["stale"],
        ])
        let store = BacklogStore(workspace: "w", runner: runner)
        await store.refresh()
        try await store.update(7, ["title": .string("Mine")])
        XCTAssertEqual(store.task(7)?.title, "Theirs")
        XCTAssertEqual(store.queued(7).map(\.failure), [QueuedAction.changedOnMac])
        XCTAssertEqual(store.queued(7).map(\.text), ["Mine"])
    }

    func testSendAgainWaitsForAPullAfterTheRefusalAndSendsOnce() async throws {
        let seven = #"{"tasks":[{"id":7,"title":"Theirs again","status":"todo"}],"removed":[],"cursor":"e.7","delta":true}"#
        let runner = SyncRunner([
            BacklogCommand.list: [#"{"tasks":[{"id":7,"title":"Old","status":"todo"}],"removed":[],"order":[7],"cursor":"e.3","delta":false}"#, #"{"tasks":[{"id":7,"title":"Theirs","status":"todo"}],"removed":[],"cursor":"e.5","delta":true}"#, seven, seven, seven],
            BacklogCommand.update: ["stale", #"{"id":7,"title":"Mine","status":"todo","cursor":"e.8"}"#],
        ])
        let store = BacklogStore(workspace: "w", runner: runner)
        await store.refresh()
        let result = try await store.update(7, ["title": .string("Mine")])
        let refused = try XCTUnwrap(result)
        runner.holdList = true
        let pull = Task { await store.refresh() }
        try await waitUntil { runner.holding }
        let first = Task { try await store.sendAgain(refused) }
        let second = Task { try await store.sendAgain(refused) }
        await Task.yield()
        XCTAssertEqual(runner.args(BacklogCommand.update).count, 1)
        runner.release()
        await pull.value
        try await first.value
        try await second.value
        XCTAssertEqual(runner.args(BacklogCommand.update).map { $0["seen"] }, [.string("e.3"), .string("e.7")])
        XCTAssertEqual(runner.requestIds(BacklogCommand.update).first, refused.requestId)
        XCTAssertNotEqual(runner.requestIds(BacklogCommand.update).last, refused.requestId)
        XCTAssertEqual(store.queued(7), [])
    }

    func testSendAgainPutsTheLineBackWhenItFailsAndSkipsADismissedOne() async throws {
        let runner = SyncRunner([
            BacklogCommand.list: [#"{"tasks":[{"id":7,"title":"Old","status":"todo"}],"removed":[],"order":[7],"cursor":"e.3","delta":false}"#] + Array(repeating: #"{"tasks":[],"removed":[],"cursor":"e.3","delta":true}"#, count: 3),
            BacklogCommand.update: ["stale", "failed"],
        ])
        let store = BacklogStore(workspace: "w", runner: runner)
        await store.refresh()
        let result = try await store.update(7, ["title": .string("Mine")])
        let refused = try XCTUnwrap(result)
        do {
            try await store.sendAgain(refused)
            XCTFail("expected the send to fail")
        } catch {}
        XCTAssertEqual(store.queued(7).map(\.id), [refused.id])
        store.queue.cancel(refused)
        try await store.sendAgain(refused)
        XCTAssertEqual(runner.args(BacklogCommand.update).count, 2)
    }

    func testRebaseKeepsMyEditsTakesTheMacsOthersAndNamesConflicts() {
        let base = BacklogTask(id: 7, title: "Old", description: "d", status: .todo, priority: .normal)
        let mac = BacklogTask(id: 7, title: "Theirs", description: "d2", status: .todo, priority: .normal)
        var mine = BacklogDraft(base)
        mine.title = "Mine"
        mine.priority = .high
        let rebased = mine.rebased(from: base, onto: mac)
        XCTAssertEqual(rebased.draft, BacklogDraft(title: "Mine", description: "d2", priority: .high, status: .todo))
        XCTAssertEqual(rebased.conflicts, [BacklogConflict(field: "Title", mac: "Theirs")])
    }

    func testRebaseNeverSendsAStatusOverAClaimTheEditorNoLongerShows() {
        let base = BacklogTask(id: 7, title: "Old", status: .todo)
        var mine = BacklogDraft(base)
        mine.status = .notNow
        let rebased = mine.rebased(from: base, onto: BacklogTask(id: 7, title: "Old", status: .inProgress))
        XCTAssertEqual(rebased.draft.changes(from: BacklogTask(id: 7, title: "Old", status: .inProgress)), [:])
        XCTAssertEqual(rebased.conflicts, [BacklogConflict(field: "Status", mac: "In progress")])
    }

    func testDecodesPrimaryLinksAndAttachmentsFromGet() throws {
        let json = #"{"id": 3, "title": "t", "status": "in_progress", "links": [{"kind": "blocked_by", "task": 8, "title": "Record", "status": "done"}], "attachments": [{"kind": "file", "ref": "a.md", "path": "/r/a.md", "opens": "doc"}, {"kind": "url", "ref": "https://x.y", "opens": "teleport"}], "primary": {"action": "reveal", "label": "Open Coder", "session": "agt_1"}}"#
        let task = try JSONDecoder().decode(BacklogTask.self, from: Data(json.utf8))
        XCTAssertEqual(task.primary, BacklogPrimary(action: .reveal, label: "Open Coder", session: "agt_1"))
        XCTAssertEqual(task.links.first?.detail, "blocked by · done")
        XCTAssertEqual(task.attachments.map(\.opens), [.doc, .other])
        XCTAssertEqual(task.attachments.first?.path, "/r/a.md")
        XCTAssertEqual(try JSONDecoder().decode(BacklogPrimary.self, from: Data(#"{"action": "teleport", "label": "Go"}"#.utf8)).action, .other)
    }

    func testANewTaskOfflineWaitsAsAPendingRow() async throws {
        let runner = BacklogRunner()
        let store = BacklogStore(workspace: "w", runner: runner, queue: ActionQueue(file: nil), computer: "m", queues: { true })
        store.newDraft.title = "Ship it"

        try await store.addNew()

        XCTAssertEqual(store.newDraft, BacklogDraft())
        XCTAssertEqual(store.outbox.map(\.text), ["Ship it"])
        XCTAssertFalse(runner.calls.contains { $0.id == BacklogCommand.add })
    }

    func testWontDoQueuesACloseWithItsReason() async throws {
        let runner = BacklogRunner()
        let store = BacklogStore(workspace: "w", runner: runner, queue: ActionQueue(file: nil), computer: "m", queues: { true })

        try await store.close(9, reason: "  covered by #4 \n")

        XCTAssertEqual(store.outbox.map(\.title), ["Won't do #9"])
        XCTAssertEqual(store.outbox.first?.args, .object(["id": .number(9), "reason": .string("covered by #4")]))
    }

    func testTheWaysComeFromTheMacAndAnUnknownOneIsLeftOut() throws {
        let task = try JSONDecoder().decode(BacklogTask.self, from: Data(#"""
        {"id":7,"title":"Retry","status":"in_progress","place":{"word":"board","needsYou":true},"top":{
          "state":{"place":"Борда · card #9","text":"Designer · asks you","tone":"warning"},
          "actions":[{"id":"open-card","label":"Open card","primary":true,"card":"fc_9"},{"id":"teleport","label":"Teleport"},{"id":"return","label":"Return to backlog…","confirm":{"title":"Return #7 to Todo?","message":"This closes card #9.","detail":"The branch stays.","button":"Return","danger":true}}],
          "more":[{"id":"wont-do","label":"Won't do","confirm":{"title":"Won't do #7?","button":"Close","reason":true}}],
          "discuss":{"agents":[{"value":"claude"}]}}}
        """#.utf8))
        let top = try XCTUnwrap(task.top)
        XCTAssertEqual(task.place, BacklogMark(word: BacklogMark.board, needsYou: true))
        XCTAssertEqual(top.actions.map(\.kind), [.openCard, .returnToBacklog])
        XCTAssertEqual(top.way(.openCard)?.card, "fc_9")
        XCTAssertEqual(top.way(.returnToBacklog)?.plainLabel, "Return to backlog")
        XCTAssertEqual(top.way(.returnToBacklog)?.confirm?.words, "This closes card #9.\nThe branch stays.")
        XCTAssertEqual(top.way(.wontDo)?.confirm?.reason, true)
        XCTAssertNil(top.discuss, "a form this phone can't read is no form")

        let older = try JSONDecoder().decode(BacklogTask.self, from: Data(#"{"id":7,"title":"Retry","status":"todo","primary":{"action":"start","label":"Start agent"}}"#.utf8))
        XCTAssertNil(older.top)
        XCTAssertNil(older.place)
    }

    func testTheWaysThatTheMacSendsDecode() throws {
        let file = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../../StoreContract/Fixtures/backlog-details.json")
        let tasks = try JSONDecoder().decode([BacklogTask].self, from: Data(contentsOf: file))
        XCTAssertEqual(tasks.first?.top?.actions.map(\.kind), [.openDiscussion, .endDiscussion])
        XCTAssertEqual(tasks.first?.top?.way(.openDiscussion)?.session, "agt_new")
        XCTAssertEqual(tasks.last?.top?.actions.map(\.kind), [.openCard, .returnToBacklog])
        XCTAssertEqual(tasks.last?.top?.state?.place, "Борда · card #3")
        XCTAssertEqual(tasks.last?.top?.more.map(\.kind), [.done, .wontDo, .delete])
    }

    func testAWayIsAWriteThatWaitsWithWhatTheUserSaw() async throws {
        let runner = SyncRunner([BacklogCommand.list: [#"{"tasks":[{"id":7,"title":"Old","status":"todo"}],"removed":[],"order":[7],"cursor":"e.3","delta":false,"boards":true}"#]])
        let store = BacklogStore(workspace: "w", runner: runner, queue: ActionQueue(file: nil), computer: "m", queues: { true })
        await store.refresh()
        XCTAssertTrue(store.hasBoards)

        try await store.discuss(7, agent: "codex", model: "", prompt: " Which case first? \n")
        try await store.send(7, to: BacklogBoard(id: "fb_1", title: "Борда"))

        XCTAssertEqual(store.queued(7).map(\.title), ["Discuss #7", "Send #7 to Борда"])
        XCTAssertEqual(store.queued(7).map(\.seen), ["e.3", "e.3"])
        XCTAssertEqual(store.queued(7).first?.args, .object(["id": .number(7), "agent": .string("codex"), "prompt": .string("Which case first?")]))
        XCTAssertEqual(store.queued(7).first?.text, "Which case first?")
        XCTAssertEqual(store.queued(7).last?.args, .object(["id": .number(7), "board": .string("fb_1")]))
    }

    func testDraftSendsOnlyChangedFieldsAndNeverInProgress() {
        let task = BacklogTask(id: 7, title: "Retry", description: "x", status: .inProgress, priority: .high)
        var draft = BacklogDraft(task)
        XCTAssertEqual(draft.changes(from: task), [:])
        draft.title = "  Retry the charge  "
        draft.priority = .low
        XCTAssertEqual(draft.changes(from: task), ["title": .string("Retry the charge"), "priority": .string("low")])
        draft.status = .done
        XCTAssertEqual(draft.changes(from: task)["status"], .string("done"))
        draft.status = .wontDo
        XCTAssertNil(draft.changes(from: task)["status"])
    }
}

@MainActor
final class CancelledRunner: CommandRunner {
    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        throw CancellationError()
    }
}

@MainActor
final class BacklogRunner: CommandRunner {
    private(set) var calls: [(id: String, args: JSONValue?)] = []
    var failure: RemoteError?

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        calls.append((id, args))
        if let failure { throw failure }
        let all = try JSONDecoder().decode(JSONValue.self, from: fixture("backlog-tasks"))["tasks"]?.arrayValue ?? []
        let status = args?["status"]?.stringValue ?? "open"
        let open: Set<String> = ["idea", "todo", "in_progress"]
        let tasks = all.filter { task in
            let value = task["status"]?.stringValue ?? ""
            return status == "open" ? open.contains(value) : value == status
        }
        return .object(["tasks": .array(tasks)])
    }
}

@MainActor
final class SyncRunner: CommandRunner {
    private var replies: [String: [String]]
    private(set) var calls: [(id: String, args: JSONValue)] = []
    private var requests: [(id: String, request: String?)] = []
    var holdList = false
    private var held: CheckedContinuation<Void, Never>?

    var holding: Bool {
        held != nil
    }

    func release() {
        held?.resume()
        held = nil
    }

    init(_ replies: [String: [String]]) {
        self.replies = replies
    }

    func args(_ id: String) -> [JSONValue] {
        calls.filter { $0.id == id }.map(\.args)
    }

    func requestIds(_ id: String) -> [String?] {
        requests.filter { $0.id == id }.map(\.request)
    }

    func command(_ id: String, workspace: String?, args: JSONValue?, requestId: String?) async throws -> JSONValue {
        requests.append((id, requestId))
        return try await command(id, workspace: workspace, args: args)
    }

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        calls.append((id, args ?? .null))
        if id == BacklogCommand.list, holdList {
            holdList = false
            await withCheckedContinuation { held = $0 }
        }
        guard let reply = replies[id]?.first else { return .null }
        replies[id]?.removeFirst()
        if reply == ServerReason.stale { throw RemoteError.server(code: ServerReason.stale, message: "#7 changed") }
        if reply == "failed" { throw RemoteError.server(code: "failed", message: "boom") }
        return try JSONDecoder().decode(JSONValue.self, from: Data(reply.utf8))
    }
}
