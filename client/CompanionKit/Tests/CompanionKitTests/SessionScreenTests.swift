import Foundation
import XCTest

import CompanionKit

final class SessionScreenTests: XCTestCase {
    func testPendingPermissionDocksAndToolsGroupAndPlanProseFolds() throws {
        let transcript = try JSONDecoder.clubmate.decode(AgentTranscript.self, from: fixture("agents-transcript"))
        let session = try JSONDecoder.clubmate.decode([AgentSession].self, from: fixture("agents-sessions"))[0]
        let screen = SessionScreen(entries: transcript.entries, session: session)
        XCTAssertEqual(session.state, .waitingForYou)
        XCTAssertEqual(session.headerDetail, "shop")
        XCTAssertEqual(screen.rows.map(\.id), ["user/prompt-1", "thought/thought-1", "agent/agent-2", "plan/plan-1", "tool/read1", "tool/sub-1", "compaction/compact1"])
        guard case .agent(_, _, let blocks, _, _, _, _, _, _, _) = screen.rows[2], case .tools(_, let tools) = screen.rows[4],
              case .tools(_, let subagent) = screen.rows[5],
              case .permission(let request, 0) = screen.dock
        else { return XCTFail("unexpected screen \(screen)") }
        XCTAssertEqual(blocks.first, .paragraph("I'll move the total into `cartTotal` and keep **behaviour** the same."))
        XCTAssertFalse(blocks.contains { if case .list = $0 { true } else { false } })
        XCTAssertEqual(tools.title, "3 actions")
        XCTAssertEqual(tools.detail, "read cart.go · edit cart.go · write checkout-retries.md")
        XCTAssertEqual(subagent.calls.map(\.stoppable), [true])
        XCTAssertEqual(request.id, "permission-3")
        XCTAssertEqual(request.question, "Run a command?")
        XCTAssertEqual(request.alwaysConfirm("allow_always")?.rule, "Bash(go test:*)")
        XCTAssertEqual(request.toolCall.intent, "Run the shop tests")
    }

    func testPendingElicitationOfAnUnknownModeIsAnsweredOnTheMac() throws {
        func screen(_ mode: String, pending: String) throws -> SessionScreen {
            let entry = #"{"kind":"elicitation","id":"elicitation-1","turn":1,"elicitation":{"mode":"\#(mode)","message":"Which line locks?","needsAnswer":true,"fields":[]}}"#
            let session = #"{"id":"s","title":"t","status":"waiting","pending":[\#(pending)]}"#
            return SessionScreen(entries: [try JSONDecoder.clubmate.decode(TranscriptEntry.self, from: Data(entry.utf8))], session: try JSONDecoder.clubmate.decode(AgentSession.self, from: Data(session.utf8)))
        }
        guard case .onMac("Which line locks?") = try screen("quiz", pending: #""elicitation-1""#).dock else { return XCTFail("the dock shows a form") }
        for mode in ["", "form", "url"] {
            guard case .elicitation = try screen(mode, pending: #""elicitation-1""#).dock else { return XCTFail("mode \(mode)") }
        }
        guard case .asked = try screen("quiz", pending: "").rows.first else { return XCTFail("an answered question left the transcript") }
    }

    func testAnAgreementIsOfferedAfterRequestsAndInsteadOfAGuessedQuestion() throws {
        let transcript = try JSONDecoder.clubmate.decode(AgentTranscript.self, from: fixture("agents-transcript"))
        func session(_ fields: String, status: String = "idle") throws -> AgentSession {
            try JSONDecoder.clubmate.decode(AgentSession.self, from: Data(#"""
            {"id":"agt_1","status":"\#(status)","asks":true,"needsYou":true,"discussion":{"task":7,"title":"Retry","updated":"2026-12-21T18:20:00Z","ways":[{"id":"work-here","label":"Start work here"},{"id":"open-card","label":"Open card"},{"id":"keep","label":"Keep in backlog"}]}\#(fields)}
            """#.utf8))
        }
        let question = [try JSONDecoder.clubmate.decode(TranscriptEntry.self, from: Data(#"{"kind":"agent","id":"1","turn":1,"text":"I updated the task. What is next?"}"#.utf8))]

        let agreed = SessionScreen(entries: question, session: try session(""))
        XCTAssertNil(agreed.dock)
        XCTAssertEqual(agreed.agreed?.space, .full)
        XCTAssertEqual(agreed.agreed?.discussion.ways.map(\.kind), [.workHere, .keep])
        guard case .agent(_, _, let blocks, _, _, _, _, _, _, _) = agreed.rows.first else { return XCTFail("no message") }
        XCTAssertEqual(blocks, [.paragraph("I updated the task. What is next?")])

        let held = SessionScreen(entries: transcript.entries, session: try session(#","pending":["permission-3"]"#, status: "waiting"))
        XCTAssertEqual(held.agreed?.space, .held)
        XCTAssertNil(SessionScreen(entries: question, session: try session("", status: "closed")).agreed)
    }

    func testAlwaysRuleIsReadFromTheAdaptersLabel() throws {
        let cases: [(kind: String, command: String, name: String, rule: String, session: Bool)] = [
            ("execute", "go test ./...", "Yes, and don't ask again for go test and npm run commands", "Bash(go test:*)\nBash(npm run:*)", false),
            ("execute", "make app && make lint", "Yes, and don't ask again for similar commands", "Bash(make:*)", false),
            ("execute", "  go vet ./...", "Always Allow", "Bash(go:*)", false),
            ("fetch", "", "Yes, and don't ask again for example.com", "WebFetch(domain:example.com)", false),
            ("edit", "", "Yes, allow all edits during this session", "Allow all edits during this session", true),
        ]
        for c in cases {
            let json = #"{"kind":"permission","id":"p","toolCall":{"kind":"\#(c.kind)","rawInput":{"command":"\#(c.command)"}},"options":[{"optionId":"x","name":"\#(c.name)","kind":"allow_always"}]}"#
            guard case .permission(let request) = try JSONDecoder.clubmate.decode(TranscriptEntry.self, from: Data(json.utf8)).content else { return XCTFail("not a permission") }
            XCTAssertEqual(request.alwaysConfirm("x")?.rule, c.rule, c.name)
            XCTAssertEqual(request.alwaysConfirm("x")?.forSession, c.session, c.name)
        }
    }

    func testAlwaysConfirmIsTheOptionThatAsked() throws {
        let json = #"""
        {"kind":"permission","id":"p","toolCall":{"kind":"execute","rawInput":{"command":"go test ./..."}},
         "options":[{"optionId":"a1","name":"Yes, and don't ask again for go test commands","kind":"allow_always"},{"optionId":"a2","name":"Yes, and don't ask again for go commands","kind":"allow_always"},{"optionId":"o","name":"Yes","kind":"allow_once"}],
         "card":{"title":"Run a command?","command":"go test ./...","options":[
           {"id":"o","label":"Yes","kind":"allow_once","shortcut":"opt+1"},
           {"id":"a1","label":"Yes, and don't ask again for go test commands","kind":"allow_always","shortcut":"opt+2","rule":"Bash(go test:*)","scope":"in shop on this Mac"},
           {"id":"a2","label":"Yes, and don't ask again for go commands","kind":"allow_always","shortcut":"opt+3","rule":"Bash(go:*)","scope":"in shop on this Mac"}]}}
        """#
        guard case .permission(let request) = try JSONDecoder.clubmate.decode(TranscriptEntry.self, from: Data(json.utf8)).content else { return XCTFail("not a permission") }
        XCTAssertEqual([request.keyed(2), request.keyed(3)].map { $0.flatMap { request.alwaysConfirm($0.id)?.rule } }, ["Bash(go test:*)", "Bash(go:*)"])
        XCTAssertNil(request.alwaysConfirm("o"))
        let bare = json.replacingOccurrences(of: #"(?s),\s*"card":\{.*\]\}\}"#, with: "}", options: .regularExpression)
        guard case .permission(let fallback) = try JSONDecoder.clubmate.decode(TranscriptEntry.self, from: Data(bare.utf8)).content else { return XCTFail("not a permission") }
        XCTAssertNil(fallback.card)
        XCTAssertEqual(["a1", "a2"].map { fallback.alwaysConfirm($0)?.rule }, ["Bash(go test:*)", "Bash(go:*)"])
    }

    func testAQuestionInProseDocksWithItsWordsAndNeverHidesOpenItems() throws {
        let agent = #"{"kind":"agent","id":"agent-1","turn":1,"text":"%@"}"#
        let items = #"{"kind":"openItems","id":"open-1","turn":1,"items":[{"id":"oi-1","kind":"offer","label":"Build it","quote":"Q","state":"open"}]}"#
        let screen = { (text: String, question: String, open: Bool) throws -> SessionScreen in
            let entries = [String(format: agent, text)] + (open ? [items] : [])
            let session = #"{"id":"s","workspace":"w","status":"done","asks":true,"needsYou":true,"question":"\#(question)","openCount":\#(open ? 1 : 0)}"#
            return SessionScreen(entries: try JSONDecoder.clubmate.decode([TranscriptEntry].self, from: Data("[\(entries.joined(separator: ","))]".utf8)),
                                 session: try JSONDecoder.clubmate.decode(AgentSession.self, from: Data(session.utf8)))
        }
        XCTAssertEqual(try screen("Ready? Yes.\\n\\nSign in and tell me when it is done.", "Sign in and tell me when it is done.", false).dock, .question("Sign in and tell me when it is done."))
        let asked = try screen("Done.\\n\\nShip it to everyone?", "Ship it to…", false)
        XCTAssertEqual(asked.dock, .question("Ship it to everyone?"))
        let open = try screen("Done.\\n\\nShip it?", "Ship it?", true)
        guard case .open = open.dock, case .agent(_, _, let blocks, _, _, _, _, _, _, _) = open.rows[0] else { return XCTFail("unexpected screen \(open)") }
        XCTAssertEqual(blocks.last, .paragraph("Ship it?"))
    }

    func testDockSaysWhatTheCardHides() throws {
        let json = #"""
        [{"kind":"permission","id":"p1","toolCall":{"kind":"execute","rawInput":{"command":"a\rb\u2028c\nd\ne"}},"options":[]}]
        """#
        let entries = try JSONDecoder.clubmate.decode([TranscriptEntry].self, from: Data(json.utf8))
        guard case .permission(let request) = entries[0].content else { return XCTFail("not a permission") }
        XCTAssertEqual(request.hiddenInDock, "2 more lines")
        XCTAssertEqual(request.subject, "a\nb\nc\nd\ne")
    }

    func testALongCommandIsCutWithAWordAboutIt() {
        let whole = CardCommand("Base · 0.2 ETH → 0x000000000000000000000000000000000000dEaD\nWhy it asks: no rules yet")
        XCTAssertNil(whole.hidden)
        let long = CardCommand(String(repeating: "x", count: 500) + "\nb\nc\nd")
        XCTAssertEqual(long.shown, String(repeating: "x", count: CardCommand.characters) + "…")
        XCTAssertEqual(long.hidden, "the end of a long line · 3 more lines")
    }
}

final class ToolGroupTests: XCTestCase {
    func testThePluginsToolGroupWinsOverTheLocalRule() throws {
        let json = #"""
        [{"kind":"tool","id":"t1","turn":1,"tool":{"kind":"read","title":"Read a.go","status":"completed"},"toolGroup":"t1"},
         {"kind":"tool","id":"t2","turn":1,"tool":{"kind":"read","title":"Read b.go","status":"completed"},"toolGroup":"t2"},
         {"kind":"tool","id":"t3","turn":1,"tool":{"kind":"agent","title":"Explore","status":"completed"},"toolGroup":"t2"}]
        """#
        let entries = try JSONDecoder.clubmate.decode([TranscriptEntry].self, from: Data(json.utf8))
        let rows = SessionScreen(entries: entries, session: nil).rows

        XCTAssertEqual(rows.map { if case .tools(let id, let group) = $0 { "\(id) \(group.calls.map(\.id))" } else { "" } }, [#"tool/t1 ["t1"]"#, #"tool/t2 ["t2", "t3"]"#])
    }
}
