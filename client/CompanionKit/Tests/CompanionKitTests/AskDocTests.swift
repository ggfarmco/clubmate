import Foundation
import XCTest

import CompanionKit

@MainActor
final class AskDocTests: XCTestCase {

    func testHeldSendCarriesDockComposerDraftAndNotice() throws {
        let transcript = try JSONDecoder.clubmate.decode(AgentTranscript.self, from: Data(#"""
        {"session":{"id":"s","status":"waiting","askHoldUntil":"2026-12-05T09:31:04.500Z","askHoldWord":"sending %d s"},
         "entries":[
          {"kind":"askdoc","id":"ask-3","askDoc":{"request":"ask-3","record":{"state":"held","head":"Sending…","holdUntil":"2026-12-05T09:31:04.500Z","holdMs":5000,"holdLine":"Sending in %d s…","actions":[{"op":"undo","label":"Undo","key":"⌘Z"},{"op":"","label":"x"}]}}}],
         "askBar":{"request":"ask-3","title":"old","line":"old"},
         "askDock":{"kind":"held","request":"ask-3","title":"Sending your answers in %d s","holdUntil":"2026-12-05T09:31:04.500Z","holdMs":5000,
           "next":{"session":"s2","label":"Next waiting →","key":"⌥N"},"actions":[{"op":"undo","label":"Undo","key":"⌘Z"},{"op":"sendNow","label":"Send now"}]},
         "askComposer":{"request":"ask-3","send":"Queue","caption":"Queued after your answers · Undo keeps it here, unsent"},
         "askDraft":{"request":"ask-3","text":"also check 0.8","id":"d1"},
         "askNotice":{"id":"n1","text":"Send undone · nothing went to Claude"}}
        """#.utf8))
        guard case .askDoc(let entry) = transcript.entries[0].content, let record = entry.record else { return XCTFail("record not decoded") }
        let now = try XCTUnwrap(Date.parseRFC3339("2026-12-05T09:31:01.000Z"))
        XCTAssertEqual(record.actions, [AskAction(op: "undo", label: "Undo", key: "⌘Z")])
        XCTAssertEqual(record.headline(now: now), "Sending in 4 s…")
        let dock = try XCTUnwrap(transcript.askDock)
        XCTAssertEqual(dock.kind, .held)
        XCTAssertEqual(dock.headline(now: now), "Sending your answers in 4 s")
        XCTAssertEqual(dock.left(now: now), 0.7, accuracy: 0.001)
        XCTAssertEqual(dock.next?.session, "s2")
        XCTAssertEqual(dock.actions.map(\.op), ["undo", "sendNow"])
        XCTAssertEqual(transcript.askComposer?.send, "Queue")
        XCTAssertNil(transcript.askComposer?.chip)
        XCTAssertEqual(transcript.askDraft?.text, "also check 0.8")
        XCTAssertEqual(transcript.askNotice?.text, "Send undone · nothing went to Claude")
        XCTAssertEqual(transcript.session.listLine(now: now, mirror: false)?.text, "sending 4 s")
        let screen = SessionScreen(entries: transcript.entries, session: transcript.session, askBar: transcript.askBar, askDock: dock)
        XCTAssertEqual(screen.dock, .askDock(dock))
        XCTAssertEqual(dock.headline(now: now, narrow: true), "Sending your answers in 4 s")
        XCTAssertNil(dock.line)
        XCTAssertNil(dock.next?.line)
        XCTAssertNil(record.subhead)
    }

    func testUnknownDockKindKeepsTheOldBar() throws {
        let transcript = try JSONDecoder.clubmate.decode(AgentTranscript.self, from: Data(#"""
        {"session":{"id":"s","status":"waiting"},"entries":[],
         "askBar":{"request":"ask-3","title":"5 questions","line":"3 of 5","open":"Open","key":"⌥Q"},
         "askDock":{"kind":"later","request":"ask-3","title":"x"}}
        """#.utf8))
        let screen = SessionScreen(entries: [], session: transcript.session, askBar: transcript.askBar, askDock: transcript.askDock)
        XCTAssertEqual(screen.dock, .askDoc(try XCTUnwrap(transcript.askBar)))
    }

    func testDraftAndNoticeApplyOncePerID() {
        var once = AskOnce()
        XCTAssertTrue(once.take("d1"))
        XCTAssertFalse(once.take("d1"))
        XCTAssertTrue(once.take("d2"))
        XCTAssertFalse(once.take(""))
    }

    func testPageStateFromTheSharedFixture() throws {
        let url = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../../ClubmateDocument/Tests/ClubmateDocumentTests/Fixtures/askdoc-state.json")
        let state = try JSONDecoder().decode(JSONValue.self, from: Data(contentsOf: url))
        let page = try AskDocPage(read: .object(["title": .string("PR #212"), "path": .string("/d/ask.html"), "html": .string("<p>x</p>"), "rev": .number(12), "state": state]))
        let footer = try XCTUnwrap(page.state.footer)
        XCTAssertTrue(page.state.waiting)
        XCTAssertEqual(footer.head, "3 of 5 answered · 3 comments")
        XCTAssertEqual(footer.second(urgent: false), "2 left")
        XCTAssertEqual(footer.second(urgent: true), "↑ 2 left")
        XCTAssertNil(footer.short)
        XCTAssertNil(page.state.change)
        XCTAssertEqual(page.state.firstMenuItems.map(\.op), ["reject"])
        XCTAssertEqual(footer.next?.target, "b16")
        XCTAssertEqual(footer.send?.ready, false)
        XCTAssertEqual(footer.send?.a11y, "Send, 2 questions left")
        XCTAssertTrue(footer.canSkip)
        XCTAssertEqual(try JSONDecoder().decode(JSONValue.self, from: Data(page.stateJSON.utf8)), state)
    }

    func testClosedDocWithNoFooterHasNoAnswerBar() throws {
        let state: JSONValue = .object(["request": .string("ask-1"), "rev": .number(3), "state": .string("dismissed"), "readOnly": .bool(true), "footer": .null])
        let page = try AskDocPage(read: .object(["title": .string("PR #212"), "path": .string("/d/ask.html"), "html": .string("<p>x</p>"), "rev": .number(3), "state": state]))
        XCTAssertNil(page.state.footer)
    }

    func testChangeAnswersFindsTheCopyWhileATranscriptLoadIsInFlight() async throws {
        let runner = ChangeRunner()
        let store = AgentsStore(workspace: "w", runner: runner)
        let load = Task { await store.loadTranscript("s") }
        try await waitUntil { runner.held != nil }
        let change = Task {
            try await store.askOp(AskDocKey(session: "s", request: "ask-3"), "change")
            return store.askDocWaiting("s", besides: "ask-3")
        }
        try await waitUntil { runner.changed }
        for _ in 0..<20 { await Task.yield() }
        runner.release()
        let copy = try await change.value
        XCTAssertEqual(copy, "ask-4")
        await load.value
    }

    func testAnOlderStateNeverReplacesANewerOne() async throws {
        let runner = AskRunner()
        let store = AgentsStore(workspace: "w", runner: runner)
        let key = AskDocKey(session: "s", request: "ask-3")
        runner.readRev = 5
        await store.loadAskDoc(key)
        runner.eventRev = 4
        try await store.askEvent(key, AskEvent.json(["op": "pick", "q": "approve", "value": "1"]))
        XCTAssertEqual(store.askPages[key]?.state.rev, 5)
        runner.eventRev = 6
        try await store.askEvent(key, AskEvent.json(["op": "pick", "q": "approve", "value": "2"]))
        XCTAssertEqual(store.askPages[key]?.state.rev, 6)
        runner.readRev = 3
        await store.loadAskDoc(key)
        XCTAssertEqual(store.askPages[key]?.state.rev, 6)
    }
}

private final class AskRunner: CommandRunner {
    var readRev = 0
    var eventRev = 0

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        switch id {
        case AskDocCommand.read:
            return .object(["title": .string("PR"), "path": .string("/d/a.html"), "html": .string("<p>x</p>"), "state": .object(["rev": .number(Double(readRev)), "state": .string("waiting")])])
        case AskDocCommand.event:
            return .object(["state": .object(["rev": .number(Double(eventRev)), "state": .string("waiting")])])
        case "agents.transcript":
            return .object(["session": .object(["id": .string("s"), "status": .string("waiting")]), "entries": .array([])])
        default:
            return .null
        }
    }
}

@MainActor
private final class ChangeRunner: CommandRunner {
    private(set) var changed = false
    private(set) var held: CheckedContinuation<Void, Never>?
    private var loads = 0

    func release() {
        held?.resume()
        held = nil
    }

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        guard id == "agents.transcript" else {
            changed = true
            return .null
        }
        loads += 1
        let copied = changed
        if loads == 1 { await withCheckedContinuation { held = $0 } }
        let card: JSONValue = .object(["kind": .string("askdoc"), "id": .string("ask-4"), "askDoc": .object(["request": .string("ask-4"), "card": .object(["head": .string("Changing your answers")])])])
        return .object(["session": .object(["id": .string("s"), "status": .string("waiting")]), "entries": .array(copied ? [card] : [])])
    }
}
