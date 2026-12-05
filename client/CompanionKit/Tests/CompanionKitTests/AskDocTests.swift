import Foundation
import XCTest

import CompanionKit

@MainActor
final class AskDocTests: XCTestCase {
    func testTranscriptCarriesCardRecordAndBar() throws {
        let transcript = try JSONDecoder.clubmate.decode(AgentTranscript.self, from: Data(#"""
        {"session":{"id":"s","status":"waiting","pending":["ask-3"],"needsYou":true,"askDocs":["ask-3"],"askDocLine":"5 questions",
          "pendingSummary":{"kind":"askDoc","lead":"Asks:","text":"5 questions · PR #212","subject":"5 questions","onMac":true,"at":"2026-12-01T09:14:00Z"}},
         "entries":[
          {"kind":"askdoc","id":"ask-2","askDoc":{"request":"ask-2","record":{"state":"answered","head":"✓ Answered · PR #210","rows":[{"number":1,"header":"Approve","text":"Approve and merge","note":"after CI"}],"comments":"1 comment: on Figure 2","prompt":"[Clubmate] Answers","promptLink":"What Claude got","open":"Open the doc","key":"⌥Q"}}},
          {"kind":"askdoc","id":"ask-3","askDoc":{"request":"ask-3","card":{"head":"Claude is asking in a doc","title":"PR #212 · Retry on 429","line":"5 questions · 1 note","bars":["answered","skipped","open"],"count":"3 of 5","open":"Open the doc","key":"⌥Q"}}}],
         "askBar":{"request":"ask-3","title":"5 questions · PR #212","line":"3 of 5 answered · 3 comments","open":"Open","key":"⌥Q"}}
        """#.utf8))
        guard case .askDoc(let record) = transcript.entries[0].content, case .askDoc(let card) = transcript.entries[1].content else {
            return XCTFail("askdoc entries not decoded: \(transcript.entries.map(\.content))")
        }
        XCTAssertEqual(record.record?.rows, [AskDocEntry.Row(number: 1, header: "Approve", text: "Approve and merge", note: "after CI")])
        XCTAssertEqual(record.record?.prompt, "[Clubmate] Answers")
        XCTAssertEqual(card.card?.bars, [.answered, .skipped, .open])
        XCTAssertEqual(transcript.askBar, AskBar(request: "ask-3", title: "5 questions · PR #212", line: "3 of 5 answered · 3 comments", open: "Open", key: "⌥Q"))

        let session = transcript.session
        XCTAssertEqual(session.askDocs, ["ask-3"])
        XCTAssertEqual(session.askDocLine, "5 questions")
        XCTAssertFalse(session.answersOnMac)
        XCTAssertEqual(session.glyph, .question)
        let line = session.stateLine(now: Date(timeIntervalSince1970: 0))
        XCTAssertEqual(line.lead, "Asks:")
        XCTAssertEqual(line.text, "5 questions · PR #212")

        let screen = SessionScreen(entries: transcript.entries, session: session, askBar: transcript.askBar, askDock: transcript.askDock)
        XCTAssertEqual(screen.dock, .askDoc(try XCTUnwrap(transcript.askBar)))
        XCTAssertEqual(screen.rows.map(\.id), ["askdoc/ask-2", "askdoc/ask-3"])
        XCTAssertEqual(record.record?.actions, [])
        XCTAssertFalse(try XCTUnwrap(record.record).held)
        XCTAssertNil(transcript.askDock)
        XCTAssertNil(transcript.askComposer)
        XCTAssertNil(transcript.askDraft)
        XCTAssertNil(transcript.askNotice)
        XCTAssertNil(session.askHoldLine(now: Date(timeIntervalSince1970: 0)))
        XCTAssertNil(session.askHeader(now: Date(timeIntervalSince1970: 0)))
        XCTAssertNil(record.record?.subhead)
        XCTAssertEqual(record.record?.headline(now: Date(timeIntervalSince1970: 0)), "✓ Answered · PR #210")
    }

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

    func testAddendumFieldsGiveTheShortWordsAndTheSecondLines() throws {
        let transcript = try JSONDecoder.clubmate.decode(AgentTranscript.self, from: Data(#"""
        {"session":{"id":"s","status":"done","askHoldUntil":"2026-12-05T09:31:04.500Z","askHeaderWord":"Sending in %d s"},
         "entries":[
          {"kind":"askdoc","id":"ask-3","askDoc":{"request":"ask-3","record":{"state":"held","head":"Sending in 5 s… · PR #212 · 5 of 5","holdUntil":"2026-12-05T09:31:04.500Z","holdMs":5000,"holdLine":"Sending in %d s…"}}},
          {"kind":"askdoc","id":"ask-4","askDoc":{"request":"ask-4","record":{"state":"rejected","head":"Not this approach · PR #212 · nothing sent"}}}],
         "askDock":{"kind":"held","request":"ask-3","title":"Sending your answers in %d s","short":"Sending in %d s","line":"5 answers","holdUntil":"2026-12-05T09:31:04.500Z","holdMs":5000,
           "next":{"session":"s2","label":"Next waiting →","line":"Next: Rate-limit notices"}}}
        """#.utf8))
        let now = try XCTUnwrap(Date.parseRFC3339("2026-12-05T09:31:01.000Z"))
        guard case .askDoc(let held) = transcript.entries[0].content, case .askDoc(let rejected) = transcript.entries[1].content else { return XCTFail("records not decoded") }
        XCTAssertEqual(held.record?.headline(now: now), "Sending in 4 s…")
        XCTAssertEqual(held.record?.subhead, "PR #212 · 5 of 5")
        XCTAssertEqual(rejected.record?.headline(now: now), "Not this approach")
        XCTAssertEqual(rejected.record?.subhead, "PR #212 · nothing sent")
        let dock = try XCTUnwrap(transcript.askDock)
        XCTAssertEqual(dock.headline(now: now, narrow: true), "Sending in 4 s")
        XCTAssertEqual(dock.headline(now: now), "Sending your answers in 4 s")
        XCTAssertEqual(dock.line, "5 answers")
        XCTAssertEqual(dock.next?.line, "Next: Rate-limit notices")
        XCTAssertEqual(transcript.session.askHeader(now: now), "Sending in 4 s")
        XCTAssertNil(transcript.session.askHeader(now: now.addingTimeInterval(10)))
    }

    func testChangeCopyStateCarriesCancelAndTheShortFooterLine() throws {
        let footer: JSONValue = .object(["count": .string("1 change"), "comments": .string("Claude already has your first answers"), "short": .string("Sends after Claude's turn")])
        let state: JSONValue = .object(["request": .string("ask-4"), "state": .string("waiting"), "footer": footer, "change": .object(["badge": .string("changing"), "banner": .string("…"), "cancel": .string("Cancel"), "cancelKey": .string("⎋")])])
        let page = try AskDocPage(read: .object(["title": .string("PR"), "path": .string("/d/a.html"), "html": .string("<p>x</p>"), "state": state]))
        XCTAssertEqual(page.state.change, AskDocState.Change(cancel: "Cancel", cancelKey: "⎋"))
        XCTAssertEqual(page.state.footer?.short, "Sends after Claude's turn")
    }

    func testHoldWordCountsWholeSecondsUp() {
        let until = Date(timeIntervalSince1970: 100)
        XCTAssertEqual(AskHold.word("sending %d s", until: until, now: Date(timeIntervalSince1970: 95)), "sending 5 s")
        XCTAssertEqual(AskHold.word("sending %d s", until: until, now: Date(timeIntervalSince1970: 99.9)), "sending 1 s")
        XCTAssertEqual(AskHold.word("sending %d s", until: until, now: Date(timeIntervalSince1970: 101)), "sending 0 s")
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

    func testWaitingDocOffersNotThisApproach() throws {
        let state: JSONValue = .object(["request": .string("ask-3"), "rev": .number(4), "state": .string("waiting"), "reject": .object(["label": .string("Not this approach…"), "key": .string("⌥X")])])
        let page = try AskDocPage(read: .object(["title": .string("PR #212"), "path": .string("/d/ask.html"), "html": .string("<p>x</p>"), "state": state]))
        XCTAssertEqual(page.state.reject?.label, "Not this approach…")
        XCTAssertEqual(page.state.reject?.key, "⌥X")
    }

    func testClosedDocWithNoFooterHasNoAnswerBar() throws {
        let state: JSONValue = .object(["request": .string("ask-1"), "rev": .number(3), "state": .string("dismissed"), "readOnly": .bool(true), "footer": .null])
        let page = try AskDocPage(read: .object(["title": .string("PR #212"), "path": .string("/d/ask.html"), "html": .string("<p>x</p>"), "rev": .number(3), "state": state]))
        XCTAssertNil(page.state.footer)
    }

    func testAsideEventBecomesAnAsideAnchor() {
        let option = AskEvent.asideAnchor(request: "ask-3", event: #"{"op":"aside","q":"backport","value":"2"}"#)
        XCTAssertEqual(option?.pairs.map(\.key), ["option", "askDoc", "askQ"])
        let passage = AskEvent.asideAnchor(request: "ask-3", event: #"{"op":"aside","b":"b4","quote":"time.Sleep"}"#)
        XCTAssertEqual(passage?.pairs.map(\.value), ["time.Sleep", "ask-3", "b4"])
        XCTAssertNil(AskEvent.asideAnchor(request: "ask-3", event: #"{"op":"pick","q":"backport","value":"2"}"#))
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
