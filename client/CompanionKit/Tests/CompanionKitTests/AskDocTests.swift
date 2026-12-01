import Foundation
import XCTest

import CompanionKit

@MainActor
final class AskDocTests: XCTestCase {
    func testTranscriptCarriesCardRecordBarAndComposerRole() throws {
        let transcript = try JSONDecoder.clubmate.decode(AgentTranscript.self, from: Data(#"""
        {"session":{"id":"s","status":"waiting","pending":["ask-3"],"needsYou":true,"askDocs":["ask-3"],"askDocLine":"5 questions",
          "pendingSummary":{"kind":"askDoc","lead":"Asks:","text":"5 questions · PR #212","subject":"5 questions","onMac":true,"at":"2026-12-01T09:14:00Z"}},
         "entries":[
          {"kind":"askdoc","id":"ask-2","askDoc":{"request":"ask-2","record":{"state":"answered","head":"✓ Answered · PR #210","rows":[{"number":1,"header":"Approve","text":"Approve and merge","note":"after CI"}],"comments":"1 comment: on Figure 2","prompt":"[Clubmate] Answers","promptLink":"What Claude got","open":"Open the doc","key":"⌥Q"}}},
          {"kind":"askdoc","id":"ask-3","askDoc":{"request":"ask-3","card":{"head":"Claude is asking in a doc","title":"PR #212 · Retry on 429","line":"5 questions · 1 note","bars":["answered","skipped","open"],"count":"3 of 5","open":"Open the doc","key":"⌥Q"}}}],
         "askBar":{"request":"ask-3","title":"5 questions · PR #212","line":"3 of 5 answered · 3 comments","open":"Open","key":"⌥Q"},
         "composerRole":{"chip":"Note for the doc","line":"Types the note for the doc · Send is in the doc","request":"ask-3"}}
        """#.utf8))
        guard case .askDoc(let record) = transcript.entries[0].content, case .askDoc(let card) = transcript.entries[1].content else {
            return XCTFail("askdoc entries not decoded: \(transcript.entries.map(\.content))")
        }
        XCTAssertEqual(record.record?.rows, [AskDocEntry.Row(number: 1, header: "Approve", text: "Approve and merge", note: "after CI")])
        XCTAssertEqual(record.record?.prompt, "[Clubmate] Answers")
        XCTAssertEqual(card.card?.bars, [.answered, .skipped, .open])
        XCTAssertEqual(transcript.askBar, AskBar(request: "ask-3", title: "5 questions · PR #212", line: "3 of 5 answered · 3 comments", open: "Open", key: "⌥Q"))
        XCTAssertEqual(transcript.composerRole?.chip, "Note for the doc")

        let session = transcript.session
        XCTAssertEqual(session.askDocs, ["ask-3"])
        XCTAssertEqual(session.askDocLine, "5 questions")
        XCTAssertFalse(session.answersOnMac)
        XCTAssertEqual(session.glyph, .question)
        let line = session.stateLine(now: Date(timeIntervalSince1970: 0))
        XCTAssertEqual(line.lead, "Asks:")
        XCTAssertEqual(line.text, "5 questions · PR #212")

        let screen = SessionScreen(entries: transcript.entries, session: session, askBar: transcript.askBar)
        XCTAssertEqual(screen.dock, .askDoc(try XCTUnwrap(transcript.askBar)))
        XCTAssertEqual(screen.rows.map(\.id), ["askdoc/ask-2", "askdoc/ask-3"])
    }

    func testPageStateFromTheSharedFixture() throws {
        let url = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../../ClubmateDocument/Tests/ClubmateDocumentTests/Fixtures/askdoc-state.json")
        let state = try JSONDecoder().decode(JSONValue.self, from: Data(contentsOf: url))
        let page = try AskDocPage(read: .object(["title": .string("PR #212"), "path": .string("/d/ask.html"), "html": .string("<p>x</p>"), "rev": .number(12), "state": state]))
        let footer = try XCTUnwrap(page.state.footer)
        XCTAssertTrue(page.state.waiting)
        XCTAssertEqual(footer.head, "3 of 5 answered · 3 comments")
        XCTAssertEqual(footer.second(urgent: false), "2 left: Backport, Release note")
        XCTAssertEqual(footer.second(urgent: true), "↑ 2 left: Backport, Release note")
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

    func testAsideEventBecomesAnAsideAnchor() {
        let option = AskEvent.asideAnchor(request: "ask-3", event: #"{"op":"aside","q":"backport","value":"2"}"#)
        XCTAssertEqual(option?.pairs.map(\.key), ["option", "askDoc", "askQ"])
        let passage = AskEvent.asideAnchor(request: "ask-3", event: #"{"op":"aside","b":"b4","quote":"time.Sleep"}"#)
        XCTAssertEqual(passage?.pairs.map(\.value), ["time.Sleep", "ask-3", "b4"])
        XCTAssertNil(AskEvent.asideAnchor(request: "ask-3", event: #"{"op":"pick","q":"backport","value":"2"}"#))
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
