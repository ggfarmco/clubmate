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

    func testPausedSectionsPerResetAfterNeedsYou() throws {
        let json = #"""
        [
          {"id":"done","status":"done","group":"done"},
          {"id":"wed","status":"error","group":"paused","paused":true,"pausedUntil":1763892000,"failure":{"word":"resumes Wed","badge":"Stopped · resumes Wed","line":"Stopped by the usage limit · resumes Wed"}},
          {"id":"soon","status":"error","group":"paused","paused":true,"pausedUntil":1763319780,"failure":{"word":"resumes 19:03","badge":"Stopped · resumes 19:03","line":"Stopped by the usage limit · resumes 19:03"}},
          {"id":"parent","status":"done","group":"paused","pausedUntil":1763319780},
          {"id":"kid","parentSession":"parent","status":"error","group":"paused","paused":true,"pausedUntil":1763319780},
          {"id":"ask","status":"done","needsYou":true,"group":"needsYou"}
        ]
        """#
        let sessions = try JSONDecoder.clubmate.decode([AgentSession].self, from: Data(json.utf8))
        let sections = AgentSession.grouped(sessions)
        XCTAssertEqual(sections.map(\.group), [.needsInput, .paused, .paused, .idle])
        XCTAssertEqual(sections[1].sessions.map(\.id).sorted(), ["parent", "soon"])
        XCTAssertEqual(sections[2].sessions.map(\.id), ["wed"])
        XCTAssertNotEqual(sections[1].id, sections[2].id)
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        calendar.locale = Locale(identifier: "en_GB")
        let now = Date(timeIntervalSince1970: 1763312400)
        XCTAssertEqual(sections.map { $0.title(now: now, calendar: calendar) }, ["Needs you", "Paused until 19:03", "Paused until Sun", "Done"])
        XCTAssertEqual(sessions.map(\.glyph), [.done, .paused, .paused, .done, .paused, .question])
        XCTAssertEqual(sessions[2].stateLine(now: now).text, "Stopped by the usage limit · resumes 19:03")
        let old = try JSONDecoder.clubmate.decode([AgentSession].self, from: Data(#"[{"id":"x","status":"error","group":"later"}]"#.utf8))
        XCTAssertEqual(old[0].group, .idle)
    }

    func testGroupsTreesByThePluginsGroupOfTheirRoot() throws {
        let json = #"""
        [
          {"id":"root","status":"done","group":"needsYou","updatedAt":"2026-10-30T09:00:00Z"},
          {"id":"kid","parentSession":"root","status":"waiting","group":"needsYou","updatedAt":"2026-10-30T08:00:00Z"},
          {"id":"grandkid","parentSession":"kid","status":"done","group":"done","updatedAt":"2026-10-30T07:00:00Z"},
          {"id":"orphan","parentSession":"gone","status":"done","group":"done","updatedAt":"2026-10-30T10:00:00Z"},
          {"id":"voice","status":"running","service":true,"group":"service"},
          {"id":"loop-a","parentSession":"loop-b","status":"closed","group":"closed"},
          {"id":"loop-b","parentSession":"loop-a","status":"closed","group":"closed"}
        ]
        """#
        let groups = AgentSession.grouped(try JSONDecoder.clubmate.decode([AgentSession].self, from: Data(json.utf8)))
        XCTAssertEqual(groups.map(\.group), [.needsInput, .idle, .closed, .service])
        XCTAssertEqual(groups[0].sessions.map(\.id), ["root"])
        XCTAssertEqual(groups[0].sessions[0].children.map(\.id), ["kid"])
        XCTAssertEqual(groups[0].sessions[0].children[0].children.map(\.id), ["grandkid"])
        XCTAssertEqual(groups[1].sessions.map(\.id), ["orphan"])
        XCTAssertEqual(groups[2].sessions.map(\.id), ["loop-a"])
        XCTAssertEqual(groups[2].sessions[0].children.map(\.id), ["loop-b"])
    }

    private func gateCalls() throws -> [TranscriptEntry] {
        try JSONDecoder.clubmate.decode([TranscriptEntry].self, from: fixture("agents-gate-calls"))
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

    func testUnknownEntryKindBecomesOther() throws {
        let transcript = try JSONDecoder.clubmate.decode(AgentTranscript.self, from: Data(#"{"session":{"id":"s","status":"brand-new"},"entries":[{"kind":"hologram","id":"h1","turn":1}]}"#.utf8))
        XCTAssertEqual(transcript.session.status, .other)
        XCTAssertEqual(transcript.entries.map(\.content), [.other("hologram")])
    }

    func testStoreRefetchesOnChangesForItsWorkspace() async throws {
        let runner = FakeRunner()
        let store = AgentsStore(workspace: "prj_00000000000000f1", runner: runner)
        store.handle(.event(BusEvent(seq: 1, topic: "agents.changed", payload: .object(["workspace": .string("other"), "session": .string("agt_0000000000000001")]))))
        store.handle(.event(BusEvent(seq: 2, topic: "agents.changed", payload: .object(["workspace": .string("prj_00000000000000f1"), "session": .string("agt_0000000000000001")]))))
        try await waitUntil { store.sessions.count == 3 }
        XCTAssertEqual(runner.calls.values, ["agents.sessions"])
    }

    func testStopSendsItsTurnAndAStaleOneRefreshesTheSession() async throws {
        let runner = ScriptedRunner(replies: [], sessions: [
            #"{"sessions":[{"id":"b","status":"running","turns":4}],"removed":[],"cursor":"e.3"}"#,
            ServerReason.stale,
            #"{"sessions":[{"id":"b","status":"idle","turns":4}],"removed":[],"cursor":"e.4","delta":true}"#,
        ])
        let store = AgentsStore(workspace: "w", runner: runner)
        await store.refresh()
        do {
            try await store.cancel("b")
            XCTFail("a stop for an ended turn is refused")
        } catch {}
        XCTAssertEqual(runner.sessionArgs[1], .object(["session": .string("b"), "turn": .number(4)]))
        XCTAssertEqual(store.session("b")?.status, .idle)
    }

    func testACancelledCallerDoesNotLoseTheSessions() async throws {
        let runner = SlowSessionsRunner()
        let store = AgentsStore(workspace: "prj_00000000000000f1", runner: runner)
        let caller = Task { await store.refresh() }
        try await Task.sleep(for: .milliseconds(10))
        caller.cancel()
        try await waitUntil { store.loaded }
        XCTAssertEqual(store.sessions.count, 3)
        XCTAssertNil(store.error)
    }

    func testCreateWithAttachmentsStartsIdleThenPromptsWithImagesAndFiles() async throws {
        let runner = CreateRunner()
        let store = AgentsStore(workspace: "w", runner: runner)
        let id = try await store.create("look", attachments: [.photo(Data([1])), .file(name: "logs.zip", data: Data([2]))])
        XCTAssertEqual(id, "s")
        XCTAssertEqual(runner.calls.map(\.id), ["agents.new", "agents.prompt", "agents.sessions"])
        XCTAssertEqual(runner.calls[0].args, .object([:]))
        XCTAssertEqual(runner.calls[1].args, .object([
            "session": .string("s"),
            "text": .string("look"),
            "attachments": .array([
                .object(["kind": .string("image"), "mimeType": .string("image/jpeg"), "data": .string("AQ==")]),
                .object(["kind": .string("file"), "name": .string("logs.zip"), "data": .string("Ag==")]),
            ]),
        ]))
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
    func testImageLoadsOncePerMessageAndRetriesAfterAMiss() async {
        let runner = ImageRunner()
        let store = AgentsStore(workspace: "w", runner: runner)
        await store.loadImage("/w/a.png", entry: "e", in: "s")
        XCTAssertEqual(store.image("/w/a.png", entry: "e", in: "s"), .missing)
        runner.data = Data("png".utf8).base64EncodedString()
        await store.loadImage("/w/a.png", entry: "e", in: "s")
        await store.loadImage("/w/a.png", entry: "e", in: "s")
        XCTAssertEqual(store.image("/w/a.png", entry: "e", in: "s"), .loaded(Data("png".utf8)))
        XCTAssertEqual(runner.calls, 2)
        await store.loadImage("/w/a.png", entry: "later", in: "s")
        XCTAssertEqual(runner.calls, 3)
    }

    func testAnUnscaledThumbnailReplyServesTheFullImage() async {
        let runner = ImageRunner()
        runner.data = Data("png".utf8).base64EncodedString()
        let store = AgentsStore(workspace: "w", runner: runner)
        await store.loadImage("/w/a.png", entry: "e", in: "s", side: 336)
        await store.loadImage("/w/a.png", entry: "e", in: "s")
        XCTAssertEqual(store.image("/w/a.png", entry: "e", in: "s"), .loaded(Data("png".utf8)))
        XCTAssertEqual(runner.calls, 1)
    }

    func testLeavingASessionKeepsImagesAndTranscriptsOfTheLastFew() async throws {
        let runner = ImageRunner()
        runner.data = Data("png".utf8).base64EncodedString()
        let store = AgentsStore(workspace: "w", runner: runner)
        let sessions = (0...AgentsStore.keptTranscripts).map { "s\($0)" }
        for session in sessions {
            store.watch(session)
            try await waitUntil { store.transcripts[session] != nil }
        }
        await store.loadImage("/w/a.png", entry: "e", in: "s0")
        await store.loadImage("/w/a.png", entry: "e", in: "s1")
        await store.loadImage("/w/a.png", entry: "e", in: "t")

        for session in sessions { store.unwatch(session) }

        XCTAssertNil(store.image("/w/a.png", entry: "e", in: "s0"))
        XCTAssertEqual(store.image("/w/a.png", entry: "e", in: "s1"), .loaded(Data("png".utf8)))
        XCTAssertEqual(store.image("/w/a.png", entry: "e", in: "t"), .loaded(Data("png".utf8)))
        XCTAssertNil(store.transcripts["s0"])
        XCTAssertEqual(sessions.dropFirst().filter { store.transcripts[$0] != nil }, Array(sessions.dropFirst()))
    }

    func testOnlyTheNewestImagesStayLoaded() async {
        let runner = ImageRunner()
        runner.data = Data("png".utf8).base64EncodedString()
        let store = AgentsStore(workspace: "w", runner: runner)
        for index in 0...AgentsStore.imageLimit {
            await store.loadImage("/w/\(index).png", entry: "e", in: "s")
        }
        XCTAssertNil(store.image("/w/0.png", entry: "e", in: "s"))
        XCTAssertEqual(store.image("/w/1.png", entry: "e", in: "s"), .loaded(Data("png".utf8)))
        XCTAssertEqual(store.image("/w/\(AgentsStore.imageLimit).png", entry: "e", in: "s"), .loaded(Data("png".utf8)))
    }

    func testAnImageOnScreenIsNeverEvicted() async {
        let runner = ImageRunner()
        runner.data = Data("png".utf8).base64EncodedString()
        let store = AgentsStore(workspace: "w", runner: runner)
        store.showImage("/w/0.png", entry: "e", in: "s", shown: true)
        for index in 0...AgentsStore.imageLimit {
            await store.loadImage("/w/\(index).png", entry: "e", in: "s")
        }
        XCTAssertEqual(store.image("/w/0.png", entry: "e", in: "s"), .loaded(Data("png".utf8)))
        XCTAssertNil(store.image("/w/1.png", entry: "e", in: "s"))
    }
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

    func testAWarmRevisitMarksRefreshingOnlyWhileTheSlowReplyRuns() async throws {
        let reply = #"{"session":{"id":"s","status":"done"},"entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"one"}]}"#
        let runner = ScriptedRunner(replies: [reply, reply])
        let store = AgentsStore(workspace: "w", runner: runner)
        store.watch("s")
        try await waitUntil { store.transcripts["s"] != nil }
        XCTAssertTrue(store.refreshing.isEmpty)
        store.unwatch("s")
        runner.held = true
        store.watch("s")
        try await waitUntil { store.refreshing == ["s"] }
        runner.release()
        try await waitUntil { store.refreshing.isEmpty }
        store.unwatch("s")
    }

    func testTheListRefreshesOnReappearOnlyWhenStale() async throws {
        let runner = ScriptedRunner(replies: [])
        let store = AgentsStore(workspace: "w", runner: runner)
        await store.refreshIfStale()
        await store.refreshIfStale()
        XCTAssertEqual(runner.sessionArgs.count, 1)
        await store.refreshIfStale(now: .now + AgentsStore.listFresh)
        XCTAssertEqual(runner.sessionArgs.count, 2)
    }

    func testAHiddenRunningReviewerOpenedByIDKeepsFollowingItsTranscript() async throws {
        let first = #"{"session":{"id":"r","status":"running"},"entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"review"}]}"#
        let second = #"{"session":{"id":"r","status":"done"},"entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"review"},{"kind":"agent","id":"a1","turn":1,"text":"approved"}]}"#
        let runner = ScriptedRunner(replies: [first, second], sessions: [#"{"sessions":[{"id":"r","status":"running","hidden":true}],"removed":[],"cursor":"e.1"}"#])
        let store = AgentsStore(workspace: "w", runner: runner, sleep: { _ in try await Task.sleep(for: .milliseconds(10)) })
        await store.refresh()
        XCTAssertTrue(store.sessions.isEmpty)
        store.watch("r")
        try await waitUntil { store.transcripts["r"]?.entries.count == 2 }
        store.unwatch("r")
    }

    func testOpenedBannerOnlyForShownSession() {
        let store = AgentsStore(workspace: "w", runner: SlowRunner())
        store.watch("shown")
        let opened = { (session: String) in
            BusEvent(seq: 1, topic: "docs.opened", payload: .object(["workspace": .string("w"), "session": .string(session), "path": .string("/r/\(session).md")]))
        }
        store.handle(.event(opened("other")))
        store.handle(.event(opened("shown")))
        XCTAssertEqual(store.openedDocs, ["shown": "/r/shown.md"])
        store.dismissOpenedDoc("shown")
        XCTAssertEqual(store.openedDocs, [:])
        store.unwatch("shown")
    }

    func testShownDetailIsTheOnlyWatchedSession() {
        let store = AgentsStore(workspace: "w", runner: SlowRunner())
        let opened = { (session: String) in
            BusEvent(seq: 1, topic: "docs.opened", payload: .object(["workspace": .string("w"), "session": .string(session), "path": .string("/r/\(session).md")]))
        }
        store.show("a")
        store.show("a")
        store.show("b")
        store.handle(.event(opened("a")))
        store.handle(.event(opened("b")))
        XCTAssertEqual(store.openedDocs, ["b": "/r/b.md"])
        store.dismissOpenedDoc("b")
        store.show(AgentsPluginInfo.openQueue)
        store.handle(.event(opened("b")))
        XCTAssertEqual(store.openedDocs, [:])
    }

    func testSentPromptShowsUntilTheTranscriptRecordsIt() async throws {
        let before = #"{"session":{"id":"s","status":"done"},"entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"one"}]}"#
        let started = #"{"session":{"id":"s","status":"running"},"entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"one"}]}"#
        let recorded = #"{"session":{"id":"s","status":"running"},"entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"one"},{"kind":"user","id":"prompt-2","turn":2,"text":"one"}]}"#
        let runner = ScriptedRunner(replies: [before, started, recorded])
        let store = AgentsStore(workspace: "w", runner: runner)
        store.watch("s")
        try await waitUntil { store.transcripts["s"] != nil }
        try await store.send("one", to: "s")
        XCTAssertEqual(store.entries("s").map(\.isOutgoing), [false, true])
        XCTAssertEqual(store.entries("s").last?.content, .user(text: "one", fromAgent: false, images: []))
        store.handle(.event(BusEvent(seq: 1, topic: "agents.changed", payload: .object(["workspace": .string("w"), "session": .string("s")]))))
        try await waitUntil { store.transcripts["s"]?.entries.count == 2 }
        XCTAssertEqual(store.entries("s").map(\.id), ["user/prompt-1", "user/prompt-2"])
        store.unwatch("s")
    }

    func testAMaskedPromptReplacesItsEcho() async throws {
        let before = #"{"session":{"id":"s","status":"done"},"entries":[]}"#
        let recorded = #"{"session":{"id":"s","status":"running"},"entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"use ‹GH_TOKEN›"}]}"#
        let started = #"{"session":{"id":"s","status":"running"},"entries":[]}"#
        let runner = ScriptedRunner(replies: [before, started, recorded], sessions: [#"{"turn":1,"text":"use ‹GH_TOKEN›"}"#])
        let store = AgentsStore(workspace: "w", runner: runner)
        store.watch("s")
        try await waitUntil { store.transcripts["s"] != nil }
        try await store.send("use dummy-0123456789", to: "s")
        XCTAssertEqual(store.entries("s").map(\.content), [.user(text: "use ‹GH_TOKEN›", fromAgent: false, images: [])])
        store.handle(.event(BusEvent(seq: 1, topic: "agents.changed", payload: .object(["workspace": .string("w"), "session": .string("s")]))))
        try await waitUntil { store.transcripts["s"]?.entries.count == 1 }
        XCTAssertEqual(store.entries("s").map(\.id), ["user/prompt-1"])
        store.unwatch("s")
    }

    func testWatchRetriesAFailedLoadOnceThenShowsTheErrorUntilALoadSucceeds() async throws {
        let runner = ScriptedRunner(replies: ["", "", "", #"{"session":{"id":"s","status":"done"},"entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"one"}]}"#])
        let store = AgentsStore(workspace: "w", runner: runner)
        store.watch("s")
        try await waitUntil { store.transcriptErrors["s"] != nil }
        XCTAssertEqual(runner.args.count, 2)
        XCTAssertNil(store.transcripts["s"])
        await store.loadTranscript("s")
        XCTAssertEqual(store.transcripts["s"]?.entries.count, 1)
        XCTAssertNil(store.transcriptErrors["s"])
        store.unwatch("s")
    }

    func testACursorTheMacNoLongerKnowsRefetchesTheWholeTranscript() async throws {
        let first = #"{"session":{"id":"s","status":"done"},"cursor":"e.2","entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"one"},{"kind":"user","id":"prompt-2","turn":2,"text":"two"}]}"#
        let restarted = #"{"session":{"id":"s","status":"done"},"cursor":"f.1","entries":[{"kind":"user","id":"prompt-2","turn":2,"text":"two"}]}"#
        let full = #"{"session":{"id":"s","status":"done"},"cursor":"f.1","entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"one, edited"},{"kind":"user","id":"prompt-2","turn":2,"text":"two"}]}"#
        let runner = ScriptedRunner(replies: [first, restarted, full])
        let store = AgentsStore(workspace: "w", runner: runner)
        await store.loadTranscript("s")
        await store.loadTranscript("s", incremental: true)
        XCTAssertEqual(runner.args.last, .object(["session": .string("s"), "compact": .bool(true)]))
        XCTAssertEqual(store.transcripts["s"]?.entries.first?.content, .user(text: "one, edited", fromAgent: false, images: []))
    }

    func testReopeningASessionWhileItsLoadIsInFlightStillLoadsIt() async throws {
        let runner = SlowRunner()
        let store = AgentsStore(workspace: "w", runner: runner)
        store.watch("s")
        try await waitUntil { runner.started == 1 }
        store.unwatch("s")
        store.watch("s")
        try await waitUntil { store.transcripts["s"] != nil }
        store.unwatch("s")
    }

    func testFollowsARunningSessionUntilItsTurnEnds() async throws {
        let running = #"{"session":{"id":"s","status":"running"},"entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"one"}]}"#
        let done = #"{"session":{"id":"s","status":"done"},"entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"one"},{"kind":"agent","id":"a1","turn":1,"text":"answer"}]}"#
        let runner = ScriptedRunner(replies: [running, done], sessions: [#"[{"id":"s","status":"running"}]"#, #"[{"id":"s","status":"done"}]"#])
        let store = AgentsStore(workspace: "w", runner: runner, sleep: { _ in await Task.yield() })
        await store.refresh()
        store.watch("s")
        try await waitUntil { store.sessions.first?.status == .done }
        XCTAssertEqual(store.transcripts["s"]?.entries.map(\.id), ["user/prompt-1", "agent/a1"])
        XCTAssertEqual(runner.args, [.object(["session": .string("s"), "compact": .bool(true)]), .object(["session": .string("s"), "compact": .bool(true), "fromTurn": .number(1)])])
        store.unwatch("s")
    }
}

@MainActor
final class PermissionAnswerTests: XCTestCase {
    func testAnswerToARequestNoLongerPendingIsNotSent() async throws {
        let runner = AnswerRunner(pending: [], failure: nil)
        let store = AgentsStore(workspace: "w", runner: runner)
        await XCTAssertThrowsAsync(try await store.answer("s", request: "permission-1", option: "a"), AnswerError.alreadyAnswered)
        XCTAssertFalse(runner.commands.contains("agents.permission"))
    }

    func testRequestTheMacNoLongerKnowsReadsAsAlreadyAnswered() async throws {
        let runner = AnswerRunner(pending: ["permission-1"], failure: RemoteError.server(code: "internal", message: "agents.permission: unknown permission request"))
        let store = AgentsStore(workspace: "w", runner: runner)
        await XCTAssertThrowsAsync(try await store.answer("s", request: "permission-1", option: "a"), AnswerError.alreadyAnswered)
    }
}

@MainActor
final class ElicitationDraftTests: XCTestCase {
    func testDraftOutlivesTheCardUntilTheAnswerIsSent() async throws {
        let store = AgentsStore(workspace: "w", runner: ScriptedRunner(replies: []))
        var draft = ElicitationDraft()
        draft.picks["stores"] = ["pg", "redis"]
        draft.texts["note"] = "HA"
        store.setElicitationDraft(draft, session: "s", request: "elicitation-1")
        XCTAssertEqual(store.elicitationDraft("s", request: "elicitation-1"), draft)
        try await store.respond("s", request: "elicitation-1", action: "accept", answers: draft.answers([]))
        XCTAssertEqual(store.elicitationDraft("s", request: "elicitation-1"), ElicitationDraft())
    }

    func testSendWaitsForAnAnswerOnlyWhenThePluginSaysSo() throws {
        let json = #"{"kind":"elicitation","id":"elicitation-1","turn":1,"elicitation":{"mode":"form","needsAnswer":true,"fields":[{"key":"question_0","type":"multi","options":[{"value":"a","label":"A"}]},{"key":"question_0_custom","type":"text","title":"Other"}]}}"#
        let entry = try JSONDecoder.clubmate.decode(TranscriptEntry.self, from: Data(json.utf8))
        guard case .elicitation(let question) = entry.content else { return XCTFail("\(entry.content)") }
        let fields = question.request.fields
        var draft = ElicitationDraft()
        XCTAssertFalse(question.canSend(draft))
        draft.texts["question_0_custom"] = "closed row"
        XCTAssertFalse(question.canSend(draft))
        draft.toggleOther(fields[1])
        XCTAssertTrue(question.canSend(draft))
        draft = ElicitationDraft()
        draft.toggle(fields[0], fields[0].options[0])
        XCTAssertTrue(question.canSend(draft))

        let older = try JSONDecoder.clubmate.decode(TranscriptEntry.self, from: Data(json.replacingOccurrences(of: #""needsAnswer":true,"#, with: "").utf8))
        guard case .elicitation(let oldQuestion) = older.content else { return XCTFail("\(older.content)") }
        XCTAssertTrue(oldQuestion.canSend(ElicitationDraft()))
    }

    private static let openEntry = #"{"kind":"openItems","id":"open-1","turn":3,"later":true,"overflow":[211],"items":[{"id":"oi-1","kind":"decision","header":"Lists","question":"How?","quote":"Q","options":[{"label":"All","description":"Every list"},{"label":"Prop","description":"Only here"}],"state":"answered","answer":"All"},{"id":"oi-2","kind":"decision","header":"Tags","question":"Which?","quote":"Q","multiSelect":true,"options":[{"label":"A","description":"a"},{"label":"B","description":"b"}],"state":"open","at":"2026-11-04T10:00:00.123456Z"},{"id":"oi-3","kind":"offer","label":"Add a screen","quote":"Q","state":"open"},{"id":"oi-4","kind":"offer","label":"Close it","quote":"Q","state":"open"}]}"#

    private func openItems() throws -> OpenItems {
        guard case .openItems(let items) = try JSONDecoder.clubmate.decode(TranscriptEntry.self, from: Data(Self.openEntry.utf8)).content else { throw RemoteError.badResponse }
        return items
    }

    func testClosedItemsShowTheMacsLineAndCountsFromAnOlderMac() throws {
        let closed = { (line: String) in
            let json = #"{"kind":"openItems","id":"open-1","turn":3,\#(line)"items":[{"id":"oi-1","kind":"offer","label":"Add a screen","quote":"Q","state":"answered","answer":"do both","fromMessage":true}]}"#
            guard case .openItems(let items) = try JSONDecoder.clubmate.decode(TranscriptEntry.self, from: Data(json.utf8)).content else { throw RemoteError.badResponse }
            return items.summary
        }
        XCTAssertEqual(try closed(#""line":"Claude closed from your message: Add a screen → do both","#), "Claude closed from your message: Add a screen → do both")
        XCTAssertEqual(try closed(""), "1 answered")
    }

    func testUndoKeepsTheItemsOpenAndAMessageClosesThemFirst() async throws {
        let runner = ScriptedRunner(replies: [#"{"session":{"id":"s","status":"done"},"entries":[]}"#])
        let store = AgentsStore(workspace: "w", runner: runner, sleep: { _ in try await Task.sleep(for: .seconds(60)) })
        store.noOpenSoon("s") { XCTFail("\($0)") }
        store.undoNoOpen("s")
        XCTAssertTrue(store.closingOpen.isEmpty)
        XCTAssertTrue(runner.sessionArgs.isEmpty)
        store.noOpenSoon("s") { XCTFail("\($0)") }
        try await store.flushNoOpen("s")
        XCTAssertEqual(runner.sessionArgs.first, .object(["session": .string("s")]))
        XCTAssertTrue(store.closingOpen.isEmpty)
    }

    func testDraftAtALaterPageIsNotEmpty() async throws {
        let store = AgentsStore(workspace: "w", runner: ScriptedRunner(replies: []))
        var draft = ElicitationDraft()
        draft.page = 1
        store.setElicitationDraft(draft, session: "s", request: "elicitation-1")
        XCTAssertEqual(store.elicitationDraft("s", request: "elicitation-1").page, 1)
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
final class AgentsOlderTests: XCTestCase {
    private static let full = #"{"sessions":[{"id":"a","status":"done"}],"removed":[],"cursor":"e.1","olderCount":3}"#

    private static func page(_ ids: [String], count: Int, next: String? = nil, title: String = "") -> String {
        let rows = ids.map { #"{"id":"\#($0)","title":"\#(title)","status":"closed","older":true}"# }.joined(separator: ",")
        return #"{"sessions":[\#(rows)],"count":\#(count)\#(next.map { #","next":"\#($0)""# } ?? "")}"#
    }

    private static func delta(_ rows: String = "", removed: [String] = [], count: Int, cursor: Int) -> String {
        #"{"sessions":[\#(rows)],"removed":[\#(removed.map { "\"\($0)\"" }.joined(separator: ","))],"cursor":"e.\#(cursor)","delta":true,"olderCount":\#(count)}"#
    }

    func testOlderShowsOnlyWithACountAndTheCommand() async throws {
        let unsupported = ScriptedRunner(replies: [], sessions: [Self.full])
        unsupported.unsupported = [AgentCommand.sessionsOlder]
        let store = AgentsStore(workspace: "w", runner: unsupported)
        await store.refresh()
        XCTAssertEqual(store.olderCount, 3)
        XCTAssertFalse(store.olderShown)
        XCTAssertFalse(store.shownSections.contains { $0.section.kind == .older })
        let oldMac = AgentsStore(workspace: "w", runner: ScriptedRunner(replies: [], sessions: [#"[{"id":"a","status":"done"}]"#]))
        await oldMac.refresh()
        XCTAssertFalse(oldMac.olderShown)
    }

    func testOnlyOnePageRequestRunsAtATime() async throws {
        let runner = ScriptedRunner(replies: [], sessions: [Self.full, Self.page(["o1"], count: 3, next: "n.1"), Self.page(["o2"], count: 3)])
        let store = AgentsStore(workspace: "w", runner: runner)
        await store.refresh()
        runner.heldCommand = AgentCommand.sessionsOlder
        runner.held = true
        let first = Task { await store.openOlder() }
        try await waitUntil { runner.waiting != nil }
        runner.held = false
        await store.loadOlder()
        runner.release()
        await first.value
        XCTAssertEqual(runner.sessionArgs.count, 2)
        XCTAssertEqual(store.older.map(\.id), ["o1"])
    }

    func testARestoredRowStaysInOlderUntilTheHeldListLands() async throws {
        let runner = ScriptedRunner(replies: [], sessions: [
            #"{"sessions":[{"id":"a","status":"done","listKey":"t1 a","listGroupKey":"0"}],"removed":[],"cursor":"e.1","olderCount":2}"#,
            Self.page(["o1", "o2"], count: 2),
            Self.delta(#"{"id":"o1","status":"done","listKey":"t0 o1","listGroupKey":"0"}"#, count: 1, cursor: 2),
            Self.page(["o2"], count: 1),
        ])
        let store = AgentsStore(workspace: "w", runner: runner)
        await store.refresh()
        store.unfoldedSections = [ListSection.olderID]
        await store.openOlder()
        store.listOnScreen = true
        store.visibleRows = ["older|o1", "older|o2"]
        await store.refresh()
        try await waitUntil { store.older.map(\.id) == ["o2"] }
        XCTAssertNotNil(store.hold.pill)
        XCTAssertEqual(store.shownSections.map { $0.rows.map(\.session) }, [["a"], ["o1", "o2"]])
        store.landList()
        XCTAssertEqual(store.shownSections.map { $0.rows.map(\.session) }, [["o1", "a"], ["o2"]])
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
    func testDecodesResultsAndDropsAStaleReply() async throws {
        let runner = SearchRunner()
        let store = AgentsStore(workspace: "w", runner: runner, sleep: { _ in })
        store.searchQuery = "cart"
        try await waitUntil { runner.queries == ["cart"] }
        store.searchQuery = "checkout"
        try await waitUntil { store.searchResults != nil }
        runner.release()
        try await waitUntil { runner.returned == 2 }
        XCTAssertEqual(store.searchResults?.map(\.session), ["s-checkout"])
        XCTAssertEqual(store.searchResults?.first?.status, .closed)
        XCTAssertEqual(store.searchResults?.first?.displayTitle, "New Session")
    }
}

@MainActor
final class TranscriptCacheTests: XCTestCase {
    private let slimReply = #"{"session":{"id":"s","status":"done"},"cursor":"7:3:e:k","entries":[{"kind":"user","id":"prompt-1","turn":1,"text":"one"},{"kind":"tool","id":"t1","turn":1,"tool":{"title":"Edit a.go","kind":"edit","status":"completed","locations":[{"path":"/w/a.go"}]},"toolSummary":{"diffs":[{"path":"/w/a.go","added":2,"removed":1}]}}]}"#
    private let emptyDelta = #"{"session":{"id":"s","status":"done"},"cursor":"7:3:e:k","delta":true,"entries":[]}"#

    private func cache() -> TranscriptCache {
        TranscriptCache(lists: ListCache(dir: FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)))
    }

    private func transcript(_ json: String) throws -> AgentTranscript {
        try JSONDecoder.clubmate.decode(AgentTranscript.self, from: Data(json.utf8))
    }

    func testAMacWithoutTheDurableCursorGetsNoSlimRequestAndNothingOnDisk() async throws {
        let disk = cache()
        let runner = ScriptedRunner(replies: [slimReply])
        let cursorless = ScriptedRunner(replies: [#"{"session":{"id":"s","status":"done"},"entries":[]}"#])
        cursorless.durable = true
        let other = AgentsStore(workspace: "w", runner: cursorless, computer: "mac", transcriptCache: disk)
        other.watch("s")
        try await waitUntil { other.transcripts["s"] != nil }
        other.unwatch("s")
        let store = AgentsStore(workspace: "w", runner: runner, computer: "mac", transcriptCache: disk)
        store.watch("s")
        try await waitUntil { store.transcripts["s"] != nil }
        store.unwatch("s")
        XCTAssertNil(runner.args.first?["slim"])
        let cached = await disk.cached()
        XCTAssertTrue(cached.isEmpty)
    }

    func testTheOldestTranscriptLeavesTheDiskPastTheCap() async throws {
        let disk = TranscriptCache(lists: ListCache(dir: FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)), maxCount: 2)
        let reply = try transcript(slimReply)
        let key = { (s: String) in TranscriptCache.Key(computer: "mac", workspace: "w", session: s) }
        await disk.save(reply, key("a"))
        await disk.save(reply, key("b"))
        _ = await disk.load(key("a"))
        await disk.save(reply, key("c"))
        let kept = await disk.cached()
        XCTAssertEqual(Set(kept), [key("a"), key("c")])
        let gone = await disk.load(key("b"))
        XCTAssertNil(gone)
    }

    func testASessionRemovedOnTheMacLeavesTheDisk() async throws {
        let disk = cache()
        let key = TranscriptCache.Key(computer: "mac", workspace: "w", session: "s")
        await disk.save(try transcript(slimReply), key)
        let runner = ScriptedRunner(replies: [], sessions: [#"{"sessions":[{"id":"s","status":"done"}],"removed":[],"cursor":"e.1"}"#, #"{"sessions":[],"removed":["s"],"cursor":"e.2","delta":true}"#])
        let store = AgentsStore(workspace: "w", runner: runner, computer: "mac", transcriptCache: disk)
        await store.refresh()
        let listed = await disk.cached()
        XCTAssertEqual(listed, [key])
        await store.refresh()
        try await waitUntilAsync { await disk.cached().isEmpty }
    }

    func testElicitationLabelsDecodeWithEnglishFallback() throws {
        var russian = Elicitation.Labels()
        (russian.other, russian.answer, russian.send, russian.skip, russian.next) = ("Другое…", "Ваш ответ", "Отправить", "Пропустить", "Далее")
        (russian.back, russian.skipped, russian.cancelled, russian.answered) = ("Назад", "Пропущено", "Отменено", "Отвечено")
        var partial = Elicitation.Labels()
        (partial.other, partial.send) = ("Другое…", "Отправить")
        let cases: [(String, Elicitation.Labels)] = [
            (#"{"mode":"form","labels":{"other":"Другое…","answer":"Ваш ответ","send":"Отправить","skip":"Пропустить","next":"Далее","back":"Назад","skipped":"Пропущено","cancelled":"Отменено","answered":"Отвечено"}}"#, russian),
            (#"{"mode":"form","labels":{"other":"Другое…","send":"Отправить"}}"#, partial),
            (#"{"mode":"form"}"#, Elicitation.Labels()),
        ]
        for (json, want) in cases {
            let request = try JSONDecoder.clubmate.decode(Elicitation.Request.self, from: Data(json.utf8))
            XCTAssertEqual(request.labels, want, json)
        }
        XCTAssertEqual(Elicitation.Labels().other, "Other…")
    }
}

func waitUntilAsync(timeout: Duration = .seconds(5), _ condition: @Sendable () async -> Bool) async throws {
    let deadline = ContinuousClock.now + timeout
    while await !condition() {
        guard ContinuousClock.now < deadline else { throw CancellationError() }
        try await Task.sleep(for: .milliseconds(5))
    }
}
