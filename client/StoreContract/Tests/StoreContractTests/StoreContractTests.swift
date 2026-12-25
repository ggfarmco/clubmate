import Foundation
import XCTest

import ClubmateProtocol
import CompanionKit

final class StoreContractTests: XCTestCase {
    func testHelloAndWorkspacesDecode() throws {
        let hellos = try JSONDecoder.clubmate.decode([Hello].self, from: Fixture.data("hello"))
        let hello = try XCTUnwrap(hellos.first)
        XCTAssertEqual(hello.computer.id, "cmp_00000000000000a1")
        XCTAssertEqual(hello.computer.name, "Studio")
        XCTAssertEqual(hello.computer.model, "laptop")
        XCTAssertEqual(hello.version, "1.2.3")
        XCTAssertEqual(hello.commands, ["agents.sessions", "agents.graph-show", "backlog.list"])
        XCTAssertTrue(hello.topics.contains(Topic.notifyPosted))
        XCTAssertTrue(hello.ui && hello.requests && hello.reports && hello.rename)
        let tunnel = try XCTUnwrap(hello.tunnel)
        XCTAssertEqual(tunnel.url.absoluteString, "https://relay.example.com")
        XCTAssertEqual(tunnel.kid, "k1a2b3c4d5e6f708")
        let workspaces = try JSONDecoder.clubmate.decode([Workspace].self, from: Fixture.data("workspaces"))
        XCTAssertEqual(workspaces.map(\.name), ["Shop", "Empty"])
        XCTAssertEqual(workspaces.first?.home, true)
        let rows = try XCTUnwrap(Fixture.json("workspaces").arrayValue)
        XCTAssertEqual(workspaces.first?.activity?.needsYou, rows.first?["activity"]?["needsYou"]?.numberValue.map { Int($0) })
    }

    func testEverySessionRowDecodes() throws {
        let rows = try XCTUnwrap(Fixture.json("agents-sessions").arrayValue)
        XCTAssertGreaterThan(rows.count, 1)
        var withSummary = 0
        for row in rows {
            let session = try row.decode(AgentSession.self)
            XCTAssertEqual(session.id, row["id"]?.stringValue)
            XCTAssertEqual(session.title, row["title"]?.stringValue)
            XCTAssertEqual(session.status.rawValue, row["status"]?.stringValue, "status of \(session.id) fell back")
            if let summary = row["pendingSummary"] {
                withSummary += 1
                let decoded = try XCTUnwrap(session.pendingSummary, "pendingSummary of \(session.id) was dropped")
                XCTAssertEqual(decoded.text, summary["text"]?.stringValue)
            }
        }
        XCTAssertGreaterThan(withSummary, 0)
    }

    func testSessionListAppliesAsASyncedList() throws {
        let rows = try XCTUnwrap(Fixture.json("agents-sessions").arrayValue)
        var list = AgentSessionList()
        try list.apply(.object(["sessions": .array(rows), "cursor": .string("c1")]))
        XCTAssertEqual(list.items.map(\.id), rows.compactMap { $0["id"]?.stringValue })
    }

    func testBacklogListDecodes() throws {
        let reply = try Fixture.json("backlog-list")
        let rows = try XCTUnwrap(reply["tasks"]?.arrayValue)
        var list = SyncedList<BacklogTask>()
        try list.apply(reply)
        XCTAssertEqual(list.items.count, rows.count)
        let statuses = Set(list.items.map(\.status.rawValue))
        XCTAssertEqual(statuses, Set(rows.compactMap { $0["status"]?.stringValue }), "a status fell back")
        XCTAssertEqual(Set(statuses), ["idea", "todo", "in_progress", "done", "not_now", "wont_do"])
        let claimed = try XCTUnwrap(list.items.first { $0.status == .inProgress })
        XCTAssertEqual(claimed.claimedBy, "agt_00000000000000a1")
        XCTAssertNotNil(claimed.claimedAt)
        let planned = try XCTUnwrap(list.items.first { $0.title == "Plan the release" })
        XCTAssertEqual(planned.priority, .high)
        XCTAssertEqual(planned.tags, ["release"])
        XCTAssertEqual(planned.note, "waits for QA")
        XCTAssertEqual(planned.links.map(\.kind), ["blocks"])
    }

    func testATaskInADiscussionAndOnABoardKeepsOneButtonThatWorks() throws {
        let rows = try XCTUnwrap(Fixture.json("backlog-details").arrayValue).map { try $0.decode(BacklogTask.self) }
        let talked = try XCTUnwrap(rows.first?.primary)
        XCTAssertEqual(talked.action, .reveal)
        XCTAssertEqual(talked.label, "Open discussion")
        XCTAssertEqual(talked.session, "agt_new")
        let placed = try XCTUnwrap(rows.last)
        XCTAssertEqual(placed.primary?.action, .takeback)
        XCTAssertEqual(placed.primary?.label, "Stop card and return to Todo")
        XCTAssertEqual(placed.claimedBy, "Борда · card #3")
    }

    func testVoiceStatesDecode() throws {
        let rows = try XCTUnwrap(Fixture.json("voice-states").arrayValue)
        let states = try rows.map { try $0.decode(VoiceState.self) }
        XCTAssertEqual(states.map(\.phase.rawValue), rows.compactMap { $0["phase"]?.stringValue })
        XCTAssertEqual(states.map(\.rev), rows.compactMap { $0["rev"]?.numberValue.map { Int($0) } })
        let confirm = try XCTUnwrap(states.compactMap(\.confirm).first)
        XCTAssertEqual(confirm.command, "agents.close")
        XCTAssertNotNil(states.compactMap(\.sendDate).first)
        XCTAssertTrue(states.contains { $0.dictation && $0.text == "Fix the typo." })
    }

    func testNotifyPostedBecomesInboxItems() throws {
        let events = try JSONDecoder.clubmate.decode([BusEvent].self, from: Fixture.data("notify-posted"))
        let items = events.compactMap { InboxItem($0, computerID: "cmp", received: Date(timeIntervalSince1970: 0)) }
        XCTAssertEqual(items.count, events.count)
        let sent = events.compactMap { $0.payload["kind"]?.stringValue }
        XCTAssertEqual(items.map(\.kind.rawValue), sent, "a notification kind fell back")
        for item in items {
            XCTAssertEqual(item.workspace, "prj_00000000000000f1")
            XCTAssertEqual(item.message, "Run the tests?")
            XCTAssertEqual(item.title, "Claude")
            XCTAssertEqual(item.request, "lg_1")
            XCTAssertNotEqual(item.date, Date(timeIntervalSince1970: 0))
        }
    }

    func testPushPayloadsReadAsDeliveredNotices() throws {
        let payloads = try XCTUnwrap(Fixture.json("push-payloads").arrayValue)
        let alerts = payloads.filter { $0["resolved"] == nil }
        let resolved = try XCTUnwrap(payloads.first { $0["resolved"] != nil })
        let notices = try alerts.enumerated().map { index, payload -> DeliveredNotice in
            let info = try XCTUnwrap(try JSONSerialization.jsonObject(with: JSONEncoder().encode(payload)) as? [AnyHashable: Any])
            return DeliveredNotice(identifier: "n\(index)", userInfo: info)
        }
        XCTAssertEqual(notices.map(\.kind), alerts.map { $0["kind"]?.stringValue })
        XCTAssertTrue(notices.allSatisfy { $0.id != nil && $0.computer == "cmp" })
        XCTAssertEqual(notices.map(\.session), alerts.map { $0["session"]?.stringValue })
        XCTAssertEqual(notices.map(\.request), alerts.map { $0["request"]?.stringValue })
        let info = try XCTUnwrap(try JSONSerialization.jsonObject(with: JSONEncoder().encode(resolved)) as? [AnyHashable: Any])
        let gone = try XCTUnwrap(DeliveredNotice.resolved(info, from: notices))
        XCTAssertEqual(gone, notices.filter { $0.kind == "needs-input" && $0.request == "lg_1" }.map(\.identifier))
    }

    #if SESSION_PLACES
    func testPlacesStartInTheHomeWorktree() throws {
        let places = try Fixture.json("agents-places").decode(SessionPlaces.self)
        let home = try XCTUnwrap(places.worktrees.first)
        XCTAssertEqual(home.phoneWord, "home")
        XCTAssertEqual(places.start(group: nil, path: nil)?.worktree, home.path)
        XCTAssertEqual(places.newBranch("fx-rates", in: home.repo)?.worktree, home.path)
    }
    #endif

    func testSlotViewsDecodeIntoAKnownTree() throws {
        let views = try JSONDecoder.clubmate.decode([SlotView].self, from: Fixture.data("sdui-slots"))
        let view = try XCTUnwrap(views.first)
        XCTAssertEqual(view.slot, "backlog.sidebar")
        XCTAssertEqual(view.tree.type, "stack")
        let nodes = view.tree.flattened
        let tree = try XCTUnwrap(nodes.first { $0.id == "tasks" })
        XCTAssertEqual(tree.type, "tree")
        XCTAssertGreaterThan(tree.props["items"]?.arrayValue?.count ?? 0, 2)
        XCTAssertTrue(nodes.contains { $0.id == "search" && $0.type == "textField" })
    }

    func testOnlyANewPhoneListsAPhoneSection() throws {
        let sections = try JSONDecoder().decode([SectionInfo].self, from: Fixture.data("ui-sections"))
        XCTAssertTrue(sections.contains { $0.id == "secrets.audit" })
        let more = PhoneSections.more(sections).map(\.id)
        XCTAssertTrue(more.contains("cron"))
        XCTAssertEqual(more.contains("secrets.audit"), try Fixture.build() >= 1977)
    }

    func testAPhoneReadsEventRowsAndAnOldOneTheRouteAsAList() throws {
        let nodes = try JSONDecoder().decode(SDUINode.self, from: Fixture.data("sdui-rows")).flattened
        let rows = try XCTUnwrap(nodes.first { $0.id == "journal" }).items()
        let old = try Fixture.build() < 1977
        XCTAssertEqual(rows.map(\.detail), old ? ["23:45 · Developer → QA", "23:48", "d"] : ["Developer → QA", nil, "d"])
        XCTAssertEqual(rows.map(\.caption), old ? [nil, "Проект для #2075: часть 1", nil] : [nil, nil, nil])
        let route = try XCTUnwrap(nodes.first { $0.id == "route" })
        XCTAssertEqual(route.type, "list")
        XCTAssertEqual(route.items().map(\.label), ["Analyst", "Architect", "Developer", "QA", "Merge · Requester"])
        let shots = try XCTUnwrap(nodes.first { $0.id == "shots" })
        XCTAssertEqual(shots.type, "list")
        XCTAssertEqual(shots.items().map(\.label), ["Screenshots", "Gate", "Screenshot 2"])
        XCTAssertEqual(nodes.compactMap { $0.string("text") }, ["The gate shows the documents.", "In main 37d7b38c4", "1", "Open the gate.", "After card #47 and task #9."])
        XCTAssertEqual(nodes.first { $0.id == "attached" }?.items().map(\.label), ["Notes", "Task #9"])
    }

    func testAnOldPhoneReadsTheTimesAsRows() throws {
        let nodes = try JSONDecoder().decode(SDUINode.self, from: Fixture.data("sdui-times")).flattened
        func rows(_ id: String) throws -> [SDUIItem] {
            let node = try XCTUnwrap(nodes.first { $0.id == id })
            XCTAssertEqual(node.type, "list")
            return node.items()
        }
        XCTAssertEqual(try rows("time").map(\.label), ["3 h 31 min so far", "26 min waited for you", "7 h 18 min waited for the limit", "46 min other pauses"])
        let dev = try XCTUnwrap(rows("route").first { $0.id == "dev" })
        XCTAssertEqual(dev.detail, "1 h 24 min · 2 visits")
        XCTAssertEqual(try rows("paths").suffix(2).map(\.detail), ["6 h 54 min in all · 1 h waited for you", "Claude weekly · 13:02–16:03"])
    }

    func testAnOldPhoneReadsTheSpendAsRowsAndPicksThePeriod() throws {
        let nodes = try JSONDecoder().decode(SDUINode.self, from: Fixture.data("sdui-spend")).flattened
        func rows(_ id: String) throws -> [SDUIItem] { try XCTUnwrap(nodes.first { $0.id == id && $0.type == "list" }).items() }
        XCTAssertEqual(try rows("spend").map(\.detail), ["Weekly share not recorded", "3% · $3.0", "$11.7 · 14%"])
        XCTAssertEqual(try rows("route").first { $0.id == "dev/visit/1" }?.detail, "1 h 22 min · $33.8 · 40%")
        XCTAssertEqual(try rows("paths/rows").first { $0.id == "fc_2" }?.caption, "$84.2 at API rates")
        XCTAssertEqual(try rows("paths/rows").first { $0.id == "fc_2/limit" }?.label, "3 h 4 min waited for the limit")
        let period = try XCTUnwrap(nodes.first { $0.type == "select" })
        XCTAssertEqual(period.string("value"), "30d")
        let event = UIAction.event(for: period, trigger: .change("7d"), slot: "factory.main", workspaceID: "")
        XCTAssertEqual(event.action, "journalPeriod")
        XCTAssertEqual(event.value, .string("7d"))
    }

    func testAnOldPhoneReadsThePartsOfACardAsRows() throws {
        let nodes = try JSONDecoder().decode(SDUINode.self, from: Fixture.data("sdui-parts")).flattened
        let parts = try XCTUnwrap(nodes.first { $0.id == "parts" })
        XCTAssertEqual(parts.type, "list")
        let rows = parts.items()
        XCTAssertEqual(rows.map(\.label).prefix(3), ["Parts · 1 stuck · 2 of 4 done", "You moved the card to Developer: plan at 15:20.", "3.7 .env profiles"])
        XCTAssertEqual(rows.first { $0.id == "fc_7" }?.caption, "plan 2,400 lines · written 2,263")
        let event = UIAction.event(for: parts, trigger: .select("fc_7"), slot: "factory.main", workspaceID: "")
        XCTAssertEqual(event.action, "partOpen")
        XCTAssertEqual(event.value, .string("fc_7"))
    }

    func testAnOldPhoneAnswersAQuestionWithOneTapAndReadsTheWholeTile() throws {
        let nodes = try JSONDecoder().decode(SDUINode.self, from: Fixture.data("sdui-ask")).flattened
        XCTAssertEqual(nodes.first { $0.id == "page/answer/q1" }?.type, "form")
        let row = try XCTUnwrap(nodes.first { $0.id == "page/answer/q1/f/0/0" })
        let event = UIAction.event(for: row, trigger: .select("q1/0"), slot: "factory.main", workspaceID: "")
        XCTAssertEqual(event.action, "answerPick")
        XCTAssertEqual(event.value, .string("q1/0"))
        let column = try XCTUnwrap(nodes.first { $0.id == "needs" })
        let tiles = try XCTUnwrap(column.props["cards"]?.arrayValue)
        XCTAssertEqual(tiles.map { $0["state"]?.stringValue }, ["Dev-1 asks: When does the box go out?", "Stuck · checks failed twice"])
        XCTAssertEqual(nodes.first { $0.id == "page/automation" }?.string("label"), "Stop cards from automation")
    }

    func testAnOldPhoneReadsTheAgentTimesAndOpensTheLongestCall() throws {
        let nodes = try JSONDecoder().decode(SDUINode.self, from: Fixture.data("sdui-agent-times")).flattened
        func rows(_ id: String) throws -> [SDUIItem] { try XCTUnwrap(nodes.first { $0.id == id && $0.type == "list" }).items() }
        XCTAssertEqual(try rows("time").map(\.detail), ["Dec 15 01:12 – now", "≈ 90 h 10 min · 59% · was 61%", "1 min · 0% · was 0%", "Claude weekly · not in agent time"])
        XCTAssertEqual(try rows("tokens").last?.detail, "9.1 B · 8.2 B")
        XCTAssertEqual(try rows("limit").map(\.label), ["9 h 16 min waited for the limit so far", "Claude weekly · 6 h 49 min", "Codex · 2 h 27 min", "2 more stops"])
        XCTAssertEqual(try rows("session").dropFirst().map(\.label), ["6 h 49 min waited for the limit", "12 min other pauses"])
        let table = try XCTUnwrap(nodes.first { $0.type == "table" })
        let row = try XCTUnwrap(table.tableRows().first)
        XCTAssertEqual(row.cells.map(\.text), ["go test", "≈ 21 h", "44 s", "18 min 21 s"])
        XCTAssertEqual(row.cells.last?.link?.label, "Open")
        XCTAssertEqual(row.cells.last?.link?.action, "timesLongest")
    }

    func testATranscriptWithAnOfferStillRenders() throws {
        let transcript = try Fixture.json("agents-transcript-offer").decode(AgentTranscript.self)
        XCTAssertEqual(transcript.entries.map(\.entryID), ["of-1", "prompt-1", "agent-1"])
        XCTAssertEqual(transcript.entries.last?.content, .agent("I can show it."))
        try Enums.check("enums-transcript-entry-kind", TranscriptEntryKind.self)
    }

    func testAFinishedSessionOpensOnItsTranscript() throws {
        let transcript = try Fixture.json("agents-transcript-result").decode(AgentTranscript.self)
        XCTAssertEqual(SessionScreen(entries: transcript.entries, session: transcript.session).rows.map(\.id), ["user/prompt-1", "tool/e1", "agent/agent-1"])
    }

    func testAnOldQuizReadsAsAQuestion() throws {
        let transcript = try Fixture.json("agents-transcript-quiz").decode(AgentTranscript.self)
        let questions = transcript.entries.compactMap { entry -> Elicitation? in
            if case .elicitation(let question) = entry.content { question } else { nil }
        }
        XCTAssertEqual(questions.map(\.request.mode), ["form", "form"])
        XCTAssertEqual(questions.map(\.request.message), ["Why does the limiter check for less than 1?", "Where does the bucket grow?"])
        XCTAssertEqual(questions.map { $0.response?.action }, ["accept", nil])
        XCTAssertEqual(questions.map(\.request.fields.isEmpty), [true, true])
    }

    func testAPhoneAnswersASecretAndABoardCard() throws {
        let transcript = try Fixture.json("agents-transcript-secret").decode(AgentTranscript.self)
        guard case .permission(let request)? = transcript.entries.last?.content else { return XCTFail("no permission entry") }
        XCTAssertNil(request.outcome)
        XCTAssertEqual(request.options.map(\.optionId), ["allow_once", "allow_always", "reject_once"])
        XCTAssertEqual(request.toolCall.command, "GH_TOKEN → gh pr list")
        XCTAssertEqual(request.alwaysConfirm("allow_always")?.forSession, try Fixture.build() < 1977)

        let board = try Fixture.json("agents-transcript-plugin-ask").decode(AgentTranscript.self)
        guard case .permission(let question)? = board.entries.last?.content else { return XCTFail("no board question") }
        XCTAssertNil(question.outcome)
        XCTAssertEqual(question.options.map(\.optionId), ["create", "no"])
        XCTAssertEqual(question.toolCall.command?.split(separator: "\n").count, 5)
        XCTAssertNil(question.alwaysConfirm("create"))
    }

    func testEveryStrictEnumValueTheMacSendsDecodes() throws {
        try Enums.check("enums-pending-kind", PendingSummary.Kind.self)
        try Enums.check("enums-voice-phase", VoiceState.Phase.self)
        try Enums.check("enums-notification-kind", NotificationKind.self)
    }
}

extension SDUINode {
    var flattened: [SDUINode] { [self] + children.flatMap(\.flattened) }
}

enum Enums {
    static func check<Value: Decodable & RawRepresentable<String>>(_ name: String, _ type: Value.Type) throws {
        let sent = try JSONDecoder().decode([String].self, from: Fixture.data(name))
        XCTAssertFalse(sent.isEmpty, name)
        let accepted = Fixture.gaps(name)
        var stale: [String] = []
        var missing: [String] = []
        for value in sent {
            let decoded = try? JSONDecoder().decode([Value].self, from: Data("[\"\(value)\"]".utf8))
            let works = decoded?.first?.rawValue == value
            if works, accepted.contains(value) { stale.append(value) }
            if !works, !accepted.contains(value) { missing.append(value) }
        }
        XCTAssertEqual(missing, [], "\(name): the Mac sends values this build cannot decode; add them to its gaps in client/store-builds.json only when the build degrades without failing")
        XCTAssertEqual(stale, [], "\(name): these values decode now; remove them from the gaps of this build")
    }
}

enum Fixture {
    static func data(_ name: String) throws -> Data {
        let url = try XCTUnwrap(Bundle.module.url(forResource: name, withExtension: "json", subdirectory: "Fixtures"), name)
        return try Data(contentsOf: url)
    }

    static func json(_ name: String) throws -> JSONValue {
        try JSONDecoder().decode(JSONValue.self, from: data(name))
    }

    static func build() throws -> Int {
        try Int(XCTUnwrap(json("build")["build"]?.numberValue))
    }

    static func gaps(_ name: String) -> Set<String> {
        guard let build = try? json("build"), let list = build["gaps"]?[name]?.arrayValue else { return [] }
        return Set(list.compactMap(\.stringValue))
    }
}
