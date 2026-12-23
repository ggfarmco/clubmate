import Foundation
import Synchronization
import XCTest

import CompanionKit

@MainActor
final class AgentsTests: XCTestCase {
    func testDecodesSessionsFixtureIntoGroups() throws {
        let sessions = try JSONDecoder.clubmate.decode([AgentSession].self, from: fixture("agents-sessions"))
        XCTAssertEqual(sessions.map(\.status), [.waiting, .done, .closed])
        XCTAssertEqual(sessions[0].pending, ["permission-3"])
        XCTAssertEqual(sessions[0].pendingSummary, PendingSummary(kind: .permission, text: "go test ./...", tool: "execute", at: Date.parseRFC3339("2026-10-30T09:41:00Z")!))
        XCTAssertEqual(sessions[1].pendingSummary?.kind, .question)
        XCTAssertEqual(sessions[1].question, "Should I add retries to the charge step?")
        XCTAssertEqual(sessions[0].modeLabel, "Ask before edits")
        XCTAssertEqual(sessions[0].agentWords, "Claude · High")
        XCTAssertEqual(sessions.map(\.reopen?.command), [nil, nil, "agents.handoff"])
        XCTAssertEqual(sessions[0].createdAt, Date.parseRFC3339("2026-10-30T09:41:00Z"))
        XCTAssertEqual(AgentSession.grouped(sessions).map { $0.group }, [.needsInput, .closed])
        XCTAssertEqual(AgentSession.grouped(sessions)[0].sessions.map(\.id).sorted(), ["agt_0000000000000001", "agt_0000000000000002"])
        XCTAssertEqual(AgentsTree.sections(sessions).map(\.id), ["inbox", "wt:0", "closed"])
        XCTAssertTrue(AgentsTree.supported(sessions))
    }

    func testDecodesTranscriptFixture() throws {
        let transcript = try JSONDecoder.clubmate.decode(AgentTranscript.self, from: fixture("agents-transcript"))
        XCTAssertEqual(transcript.modes.map(\.id), ["default", "plan"])
        guard transcript.entries.count == 10,
              case .user(let prompt, false, [], []) = transcript.entries[0].content,
              case .thought = transcript.entries[1].content,
              case .agent(let markdown) = transcript.entries[2].content,
              case .plan(let plan) = transcript.entries[3].content,
              case .tool(let read) = transcript.entries[4].content,
              case .tool(let edit) = transcript.entries[5].content,
              case .tool(let write) = transcript.entries[6].content,
              case .compaction(let compaction) = transcript.entries[8].content,
              case .permission(let permission) = transcript.entries[9].content
        else { return XCTFail("unexpected entries \(transcript.entries.map(\.id))") }
        XCTAssertEqual(compaction.title, "Context compacted")
        XCTAssertFalse(compaction.summary.isEmpty)
        XCTAssertEqual(transcript.usage?.contextLabel, "42% context")
        XCTAssertEqual(transcript.usage?.tokensLabel, "84k of 200k tokens")
        XCTAssertEqual(transcript.usage?.costLabel, "$0.84")
        XCTAssertEqual(transcript.configOptions.filter(\.isToggle).map(\.currentValue), ["true"])
        XCTAssertEqual(transcript.chip.map(\.text), ["Claude", "Ask before edits", "Default · High", "Fast mode", "Ask when done"])
        XCTAssertEqual(transcript.chip.map { $0.pickers(in: transcript.pickers).map(\.id) }, [[], [], ["model", "effort"], ["fast"], ["advisor", "finish", "handoff", "afk"]])
        XCTAssertEqual(prompt, "Refactor the cart total into its own function")
        XCTAssertEqual(Markdown.blocks(markdown).first, .heading(level: 2, text: "Plan"))
        XCTAssertEqual(plan.map(\.status), [.completed, .inProgress, .pending])
        XCTAssertEqual(read.displayTitle, "Read cart.go")
        XCTAssertEqual(edit.displayTitle, "Edit cart.go")
        XCTAssertEqual(edit.status, .completed)
        XCTAssertNil(edit.doc)
        XCTAssertEqual(write.doc, "/Users/me/src/shop/docs/checkout-retries.md")
        XCTAssertEqual(edit.diffs.first?.lines, [DiffLine(text: "func total(items []Item) int {", kind: .removed), DiffLine(text: "func cartTotal(items []Item) int {", kind: .added)])
        XCTAssertEqual(permission.id, "permission-3")
        XCTAssertEqual(permission.toolCall.command, "go test ./...")
        XCTAssertEqual(permission.options.map(\.optionId), ["allow", "allow_always", "deny", "deny_always"])
        XCTAssertNil(permission.outcome)
        XCTAssertEqual(permission.card?.title, "Run a command?")
        XCTAssertEqual(permission.card?.caption, "Claude says: Run the shop tests")
        XCTAssertEqual(permission.card?.buttons.map(\.label), ["Allow once", "Always allow…", "Reject"])
        XCTAssertEqual(permission.card?.menu.map(\.id), ["deny_always"])
        XCTAssertEqual([permission.alwaysConfirm("allow_always")?.rule, permission.alwaysConfirm("allow_always")?.workspace], ["Bash(go test:*)", "demo"])
        XCTAssertEqual((1...4).map { permission.keyed($0)?.id }, ["allow", "allow_always", "deny", nil])
    }

}

@MainActor
final class CreateRunner: CommandRunner {
    private(set) var calls: [(id: String, args: JSONValue?)] = []

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        calls.append((id, args))
        switch id {
        case "agents.new": return .object(["session": .string("s")])
        case "agents.sessions": return .array([])
        case AgentsStore.placesCommand: return try JSONDecoder().decode(JSONValue.self, from: Data(Self.places.utf8))
        default: return .null
        }
    }

    static let places = """
    {"repos": [{"repo": "/r/shop", "name": "shop", "label": "Worktrees · shop", "phoneLabel": "In · shop"},
               {"repo": "/r/ledger", "name": "ledger", "label": "Worktrees · ledger · Tool call gates", "phoneLabel": "In · ledger · Tool call gates", "gated": true, "reason": "Codex can't run here: ledger has Tool call gates", "use": "claude", "useLabel": "Claude"}],
     "worktrees": [{"path": "/r/ledger/.worktrees/gone", "repo": "/r/ledger", "label": "gone", "word": "missing", "missing": true, "reason": "The folder .worktrees/gone is gone."},
                   {"path": "/r/shop", "repo": "/r/shop", "branch": "main", "label": "main", "word": "current", "phoneWord": "current on the Mac", "current": true},
                   {"path": "/r/ledger", "repo": "/r/ledger", "branch": "main", "label": "main", "listGroupKey": "1 /r/ledger"}],
     "branches": [{"repo": "/r/ledger", "name": "fx-rates", "word": "+ worktree"}],
     "more": {"/r/shop": 3}}
    """
}

@MainActor
final class SlowSessionsRunner: CommandRunner {
    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        try await Task.sleep(for: .milliseconds(100))
        return try JSONDecoder().decode(JSONValue.self, from: fixture("agents-sessions"))
    }
}

@MainActor
final class ImageRunner: CommandRunner {
    var calls = 0
    var data: String?
    var scaled = false
    var sides: [Double?] = []

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        if id == AgentCommand.sessions { return .array([]) }
        if id == AgentCommand.transcript {
            return try JSONDecoder().decode(JSONValue.self, from: Data(#"{"session":{"id":"s","status":"done"},"entries":[]}"#.utf8))
        }
        calls += 1
        let side = args?["side"]?.numberValue
        sides.append(side)
        guard let data else { throw RemoteError.server(code: "error", message: "no such image") }
        if scaled, let side {
            return .object(["mimeType": .string("image/jpeg"), "data": .string(Data("thumb \(Int(side))".utf8).base64EncodedString()), "scaled": .bool(true)])
        }
        return .object(["mimeType": .string("image/png"), "data": .string(data)])
    }
}

@MainActor
final class TranscriptImageTests: XCTestCase {
}

@MainActor
final class FakeRunner: CommandRunner {
    let calls = Recorder<String>()

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        calls.add(id)
        let name = id == "agents.sessions" ? "agents-sessions" : "agents-transcript"
        return try JSONDecoder().decode(JSONValue.self, from: fixture(name))
    }
}

@MainActor
final class TranscriptRefreshTests: XCTestCase {

}

@MainActor
final class PermissionAnswerTests: XCTestCase {
}

@MainActor
final class ElicitationDraftTests: XCTestCase {
    private static let openEntry = #"{"kind":"openItems","id":"open-1","turn":3,"later":true,"overflow":[211],"items":[{"id":"oi-1","kind":"decision","header":"Lists","question":"How?","quote":"Q","options":[{"label":"All","description":"Every list"},{"label":"Prop","description":"Only here"}],"state":"answered","answer":"All"},{"id":"oi-2","kind":"decision","header":"Tags","question":"Which?","quote":"Q","multiSelect":true,"options":[{"label":"A","description":"a"},{"label":"B","description":"b"}],"state":"open","at":"2026-11-04T10:00:00.123456Z"},{"id":"oi-3","kind":"offer","label":"Add a screen","quote":"Q","state":"open"},{"id":"oi-4","kind":"offer","label":"Close it","quote":"Q","state":"open"}]}"#

    private func openItems() throws -> OpenItems {
        guard case .openItems(let items) = try JSONDecoder.clubmate.decode(TranscriptEntry.self, from: Data(Self.openEntry.utf8)).content else { throw RemoteError.badResponse }
        return items
    }

}

private struct OpenItemsWire: Decodable {
    let sessions: [AgentSession]
    let transcript: AgentTranscript
    let queue: [OpenQueueEntry]
}

@MainActor
final class AnswerRunner: CommandRunner {
    let pending: [String]
    let failure: RemoteError?
    private(set) var commands: [String] = []
    private(set) var sessionArgs: [JSONValue?] = []
    private(set) var listedAtPermission: [String] = []
    weak var store: AgentsStore?

    init(pending: [String], failure: RemoteError?) {
        self.pending = pending
        self.failure = failure
    }

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        commands.append(id)
        switch id {
        case "agents.sessions":
            sessionArgs.append(args)
            let other: [JSONValue] = args?["session"] == nil ? [.object(["id": .string("other"), "status": .string("done")])] : []
            return .array([.object(["id": .string("s"), "status": .string("waiting"), "pending": .array(pending.map(JSONValue.string))])] + other)
        case "agents.permission":
            listedAtPermission = store?.sessions.map(\.id) ?? []
            if let failure { throw failure } else { return .null }
        default: return .array([])
        }
    }
}

@MainActor
func XCTAssertThrowsAsync<E: Error & Equatable>(_ work: @autoclosure @MainActor () async throws -> Void, _ expected: E, file: StaticString = #filePath, line: UInt = #line) async {
    do {
        try await work()
        XCTFail("no error", file: file, line: line)
    } catch {
        XCTAssertEqual(error as? E, expected, file: file, line: line)
    }
}

@MainActor
final class ScriptedRunner: CommandRunner {
    private var replies: [String]
    private var sessions: [String]
    private(set) var args: [JSONValue] = []
    private(set) var sessionArgs: [JSONValue] = []
    private(set) var toolCalls: [JSONValue] = []
    var durable = false
    var held = false
    var unsupported: Set<String> = []
    var heldCommand = "agents.transcript"
    private(set) var waiting: CheckedContinuation<Void, Never>?

    init(replies: [String], sessions: [String] = []) {
        self.replies = replies
        self.sessions = sessions
    }

    func supports(_ command: String) -> Bool {
        (command != AgentCommand.toolCall || durable) && !unsupported.contains(command)
    }

    func release() {
        held = false
        waiting?.resume()
        waiting = nil
    }

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        if id == AgentCommand.toolCall {
            toolCalls.append(args ?? .null)
            return .object(["tool": .object(["title": .string("Read a.go"), "kind": .string("read"), "content": .array([.object(["type": .string("content"), "content": .object(["type": .string("text"), "text": .string("package a")])])])])])
        }
        if id == heldCommand, held { await withCheckedContinuation { waiting = $0 } }
        guard id == "agents.transcript" else {
            sessionArgs.append(args ?? .null)
            guard !sessions.isEmpty else { return .array([]) }
            let reply = sessions.removeFirst()
            if reply == ServerReason.stale { throw RemoteError.server(code: reply, message: "turn 4 is over") }
            return try JSONDecoder().decode(JSONValue.self, from: Data(reply.utf8))
        }
        self.args.append(args ?? .null)
        return try JSONDecoder().decode(JSONValue.self, from: Data(replies.removeFirst().utf8))
    }
}

@MainActor
final class ClosedRunner: CommandRunner {
    var sync: String
    var page = ""
    var held = false
    private(set) var rows: [String?] = []

    init(_ sync: String) { self.sync = sync }

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        if id == AgentCommand.sessionsOlder { rows.append(args?["row"]?.stringValue) }
        while held, id == AgentCommand.sessionsOlder { try await Task.sleep(for: .milliseconds(5)) }
        return try JSONDecoder().decode(JSONValue.self, from: Data((id == AgentCommand.sessionsOlder ? page : sync).utf8))
    }
}

@MainActor
final class AgentsClosedTests: XCTestCase {
    private static let sessions = #""sessions":[{"id":"mine","title":"Mine","status":"closed","closedRow":"closed:","closedLabel":"Mine"},{"id":"dev","title":"Dev 7","status":"closed","closedRow":"card:b/7","closedLabel":"Dev"}],"removed":[],"olderCount":2"#

    private func grouped(_ cards: Int) -> String {
        #"{\#(Self.sessions),"cursor":"e.\#(cards)","closedKeys":["closed:","older:","closed:board:b"],"closedGroups":[{"key":"closed:","kind":"closed","label":"Closed","count":1},{"key":"older:","kind":"older","label":"Older","count":2},{"key":"closed:board:b","kind":"board","label":"Closed · Shop","count":\#(cards),"rows":[{"key":"card:b/7","label":"Cart","count":\#(cards),"changed":"t"}]}]}"#
    }

    private static func shown(_ store: AgentsStore) -> [String] {
        store.shownSections.flatMap { section in
            ["\(section.section.title ?? "") \(section.section.count)"] + section.rows.map(\.session) + section.lines.map { line in
                switch line.content {
                case .fold(let label, _, let count, _, _): "\(label) \(count)"
                case .session(_, let label, _, _): label ?? ""
                case .more(let left, _): "more \(left)"
                case .loading: "loading"
                case .failed(let error): error
                }
            }
        }
    }

    func testClosedHoldsYourSessionsAndACardRowKeepsItsRowsUntilTheNewOnesCome() async throws {
        let runner = ClosedRunner(grouped(1))
        let store = AgentsStore(workspace: "w", runner: runner)
        await store.refresh()
        for key in ["closed:", "closed:board:b", "card:b/7"] { store.toggleSection(key) }
        runner.page = #"{"sessions":[{"id":"dev","status":"closed","closedRow":"card:b/7","closedLabel":"Dev"}],"count":1}"#
        XCTAssertEqual(Self.shown(store), ["Closed 1", "Mine", "Older 2", "Closed · Shop 1", "Cart 1", "loading"])
        try await waitUntilAsync { await Self.shown(store).last == "Dev" }

        runner.sync = grouped(2)
        runner.page = #"{"sessions":[{"id":"dev","status":"closed","closedRow":"card:b/7","closedLabel":"Dev"},{"id":"qa","status":"closed","closedRow":"card:b/7","closedLabel":"QA"}],"count":2}"#
        runner.held = true
        await store.refresh()
        XCTAssertEqual(Self.shown(store).suffix(2), ["Cart 2", "Dev"])
        runner.held = false
        try await waitUntilAsync { await Self.shown(store).last == "QA" }
        XCTAssertEqual(runner.rows, ["card:b/7", "card:b/7"])
    }

    func testAnOlderMacKeepsOneClosedAndOneOlder() async throws {
        let runner = ClosedRunner("{\(Self.sessions),\"cursor\":\"e.1\"}")
        let store = AgentsStore(workspace: "w", runner: runner)
        await store.refresh()
        store.unfoldedSections = ["closed"]
        XCTAssertEqual(Self.shown(store), ["Closed 2", "dev", "mine", "Older 2"])
    }
}

@MainActor
final class ListFoldTests: XCTestCase {
    private func reply(_ needs: Int, _ rows: [String]) -> String {
        let words = needs == 1 ? "1 needs you" : "\(needs) need you"
        return "{\"cursor\":\"e.\(rows.count)\",\"sessions\":[" + rows.joined(separator: ",") + "],\"groups\":[{\"key\":\"0\",\"fold\":\"/shop\"},{\"key\":\"1 cart\",\"fold\":\"/shop/cart\",\"needs\":\(needs),\"words\":\"" + words + "\"}]}"
    }

    private func row(_ id: String, _ key: String, asks: Bool = false, parent: String? = nil) -> String {
        let inbox = asks ? ",\"needsYou\":true,\"group\":\"needsYou\",\"inboxKey\":\"0 " + id + "\"" : ""
        return "{\"id\":\"" + id + "\",\"status\":\"done\",\"worktree\":\"/w\",\"listGroupKey\":\"" + key + "\",\"listGroupLabel\":\"" + key + "\"" + inbox + (parent.map { ",\"parentSession\":\"" + $0 + "\"" } ?? "") + "}"
    }

    func testAFoldedGroupStaysFoldedForANewQuestionAndANewStartAndOpensForALink() async throws {
        let suite = "folds." + UUID().uuidString
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let runner = ClosedRunner(reply(1, [row("home", "0"), row("ask", "1 cart", asks: true), row("quiet", "1 cart"), row("deep", "1 cart", parent: "quiet")]))
        let store = AgentsStore(workspace: "w", runner: runner, computer: "m", defaults: defaults)
        await store.refresh()
        let cart = { (store: AgentsStore) in try XCTUnwrap(store.shownSections.first { $0.id == "wt:1 cart" }) }
        store.toggle(try cart(store).section)
        XCTAssertEqual(try cart(store).words, "1 needs you")

        runner.sync = reply(2, [row("home", "0"), row("ask", "1 cart", asks: true), row("quiet", "1 cart", asks: true), row("deep", "1 cart", parent: "quiet")])
        let next = AgentsStore(workspace: "w", runner: runner, computer: "m", defaults: defaults)
        await next.refresh()
        await next.reveal("deep")
        XCTAssertEqual(try cart(next).rows, [])
        XCTAssertEqual(try cart(next).words, "2 need you")

        await next.reveal("deep", unfolds: true)
        XCTAssertEqual(try cart(next).rows.map(\.session), ["ask", "quiet", "deep"])
    }
}

@MainActor
final class SlowRunner: CommandRunner {
    private(set) var started = 0

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        guard id == "agents.transcript" else { return .array([]) }
        started += 1
        try await Task.sleep(for: .milliseconds(50))
        return try JSONDecoder().decode(JSONValue.self, from: Data(#"{"session":{"id":"s","status":"done"},"entries":[]}"#.utf8))
    }
}

@MainActor
final class SearchRunner: CommandRunner {
    private var held: CheckedContinuation<Void, Never>?
    private(set) var queries: [String] = []
    private(set) var returned = 0

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        let query = args?["query"]?.stringValue ?? ""
        queries.append(query)
        if query == "cart" { await withCheckedContinuation { held = $0 } }
        returned += 1
        return try JSONDecoder().decode(JSONValue.self, from: Data(#"[{"session":"s-\#(query)","title":"","status":"closed","worktree":"/w","updatedAt":"2026-10-30T09:41:00Z","hits":[{"kind":"prompt","turn":2,"snippet":"p"}]}]"#.utf8))
    }

    func release() {
        held?.resume()
        held = nil
    }
}

@MainActor
final class AgentSearchTests: XCTestCase {
}

@MainActor
final class TranscriptCacheTests: XCTestCase {
    private let slimReply = #"{"session":{"id":"s","status":"done"},"cursor":"7:3:e:k","entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"one"},{"kind":"tool","id":"t1","turn":1,"tool":{"title":"Edit a.go","kind":"edit","status":"completed","locations":[{"path":"/w/a.go"}]},"toolSummary":{"diffs":[{"path":"/w/a.go","added":2,"removed":1}]}}]}"#
    private let emptyDelta = #"{"session":{"id":"s","status":"done"},"cursor":"7:3:e:k","delta":true,"entries":[]}"#

    private func transcript(_ json: String) throws -> AgentTranscript {
        try JSONDecoder.clubmate.decode(AgentTranscript.self, from: Data(json.utf8))
    }

}

func waitUntilAsync(timeout: Duration = .seconds(5), _ condition: @Sendable () async -> Bool) async throws {
    let deadline = ContinuousClock.now + timeout
    while await !condition() {
        guard ContinuousClock.now < deadline else { throw CancellationError() }
        try await Task.sleep(for: .milliseconds(5))
    }
}
