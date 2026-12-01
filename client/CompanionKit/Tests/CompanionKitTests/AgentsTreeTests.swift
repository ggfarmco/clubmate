import Foundation
import XCTest

@testable import CompanionKit

@MainActor
final class AgentsTreeTests: XCTestCase {
    private static let tree = #"""
    [
      {"id":"m1","worktree":"/r/m","status":"done","group":"done","listKey":"t1 m1","listGroupKey":"0","listGroupLabel":"main"},
      {"id":"b1","worktree":"/r/b","status":"done","group":"open","openCount":2,"listOpen":3,"listKey":"t2 b1","listGroupKey":"1t2 /r/b","listGroupLabel":"chore","inboxKey":"1 t2 b1"},
      {"id":"b2","worktree":"/r/b","parentSession":"b1","status":"running","group":"running","openCount":1,"listKey":"t4 b2","listGroupKey":"1t2 /r/b","listGroupLabel":"chore","inboxKey":"0 t1 b2"},
      {"id":"m2","worktree":"/r/m","status":"waiting","group":"needsYou","needsYou":true,"listKey":"t3 m2","listGroupKey":"0","listGroupLabel":"main","inboxKey":"0 t5 m2"},
      {"id":"m0","worktree":"/r/m","status":"done","asks":true,"group":"needsYou","needsYou":true,"listKey":"t0 m0","listGroupKey":"0","listGroupLabel":"main","inboxKey":"0 t6 m0"},
      {"id":"p1","worktree":"/r/m","status":"error","group":"paused","paused":true,"pausedUntil":1800000000,"listKey":"t7 p1","listGroupKey":"0","listGroupLabel":"main"},
      {"id":"c1","worktree":"/r/m","status":"closed","group":"closed","listKey":"t8 c1","listGroupKey":"0","listGroupLabel":"main"},
      {"id":"s1","worktree":"/r/m","status":"waiting","service":true,"group":"needsYou","needsYou":true,"listKey":"t9 s1","listGroupKey":"0","listGroupLabel":"main"}
    ]
    """#

    private func sessions(_ json: String = tree) throws -> [AgentSession] {
        try JSONDecoder.clubmate.decode([AgentSession].self, from: Data(json.utf8))
    }

    func testInboxMirrorsSitOverWorktreeGroupsInThePluginsOrder() throws {
        let sections = AgentsTree.sections(try sessions())
        XCTAssertEqual(sections.map(\.id), ["inbox", "inbox-open", "paused-1800000000", "wt:0", "wt:1t2 /r/b", "closed", "service"])
        XCTAssertEqual(sections.map { $0.nodes.map(\.id) }, [["b2", "m2", "m0"], ["b1"], ["p1"], ["m0", "m1", "m2"], ["b1"], ["c1"], ["s1"]])
        XCTAssertEqual(sections.map(\.title), ["Needs you", "Open", "Paused", "main", "chore", "Closed", "Service"])
        XCTAssertEqual(sections[0].rows(expanded: [], folded: [], unfolded: []).map { [$0.id, $0.place] }, [["inbox|b2", "chore"], ["inbox|m2", "main"], ["inbox|m0", "main"]])
        XCTAssertEqual(sections[4].rows(expanded: ["b1"], folded: [], unfolded: []).map(\.id), ["wt:1t2 /r/b|b1", "wt:1t2 /r/b|b2"])
        XCTAssertEqual(sections[5].rows(expanded: [], folded: [], unfolded: []), [])
        XCTAssertEqual(sections[5].rows(expanded: [], folded: [], unfolded: ["closed"]).map(\.session), ["c1"])
    }

    func testOlderFollowsClosedAndCountsWhatThePluginSent() throws {
        let older = try sessions(#"[{"id":"o1","status":"closed","older":true},{"id":"o2","parentSession":"o1","status":"closed","older":true},{"id":"c1","status":"closed","older":true}]"#)
        let all = AgentsTree.sections(try sessions(), older: older, olderCount: 40)
        XCTAssertEqual(all.map(\.id).suffix(3), ["closed", "older", "service"])
        let section = try XCTUnwrap(all.first { $0.kind == .older })
        XCTAssertEqual(section.title, "Older")
        XCTAssertEqual(section.count, 40)
        XCTAssertEqual(section.nodes.map(\.id), ["o1"])
        XCTAssertEqual(section.rows(expanded: [], folded: [], unfolded: []), [])
        XCTAssertFalse(AgentsTree.sections(try sessions(), older: older).contains { $0.kind == .older })
    }

    func testRowsDrawThePluginsWordsAndMirrorsKeepTheAsk() throws {
        let rows = try sessions(#"""
        [
          {"id":"w","status":"waiting","needsYou":true,"pendingSummary":{"kind":"question","text":"Q4?","at":"2026-11-28T10:00:00Z"},"pending":["elicitation-1"],"rowWord":"↑ asks","rowLine":"↑ asks","listGroupKey":"0","inboxKey":"0 t1 w"},
          {"id":"k","parentSession":"r","status":"waiting","needsYou":true,"pending":["permission-1"],"listGroupKey":"0"},
          {"id":"d","status":"running","rowWord":"▤ doc","rowLine":"▤ wants to show agents.md","listGroupKey":"0"},
          {"id":"e","status":"error","rowWord":"failed · exit 1","rowLine":"failed · exit 1","rowTone":"danger","listGroupKey":"0"},
          {"id":"i","status":"running","listGroupKey":"0","activity":{"title":"Reading","at":"2026-11-28T10:00:00Z"}},
          {"id":"l","status":"done","rowWord":"landing","rowLine":"landing · 2 branches → main","rowTone":"accent","rowGlyph":"arrow.down.to.line","listGroupKey":"0"}
        ]
        """#)
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let line = { (id: String, mirror: Bool) in rows.first { $0.id == id }?.listLine(now: now, mirror: mirror, place: "main") }
        XCTAssertEqual(line("w", false), SessionStateLine(text: "↑ asks"))
        XCTAssertTrue(rows[0].pointsToNeedsYou)
        XCTAssertEqual(line("w", true)?.age, "main")
        XCTAssertEqual(line("w", true)?.lead, "Asks:")
        XCTAssertNil(line("k", false)?.age)
        XCTAssertEqual(line("k", false)?.tone, .needsYou)
        XCTAssertEqual(line("d", false), SessionStateLine(text: "▤ wants to show agents.md"))
        XCTAssertEqual(line("e", false), SessionStateLine(text: "failed · exit 1", tone: .danger))
        XCTAssertNil(line("i", false))
        XCTAssertNotNil(rows[4].listLine(now: now, mirror: false, words: false)?.age)
        XCTAssertEqual(rows[5].glyph, .landing)
        XCTAssertEqual(rows[5].listLine(now: now, mirror: false, words: false), SessionStateLine(text: "landing · 2 branches → main", tone: .accent))
    }

    func testWaitingDocsDecodeAsDocCardsAndSurviveTheCache() throws {
        let row = try XCTUnwrap(try sessions(#"""
        [{"id":"d","status":"done","docsWaiting":[
          {"path":"/r/design/review.html","kind":"artifact","title":"review.html","rel":"design/review.html"},
          {"path":"/r/notes.md","kind":"markdown","title":"Notes","rel":"notes.md"}]}]
        """#).first)

        XCTAssertEqual(row.docsWaiting.map(\.title), ["review.html", "Notes"])
        XCTAssertEqual(row.docsWaiting.map(\.kind), [.artifact, .markdown])
        XCTAssertEqual(row.docsWaiting[0].rel, "design/review.html")
        let again = try JSONDecoder().decode(AgentSession.self, from: JSONEncoder().encode(row))
        XCTAssertEqual(again.docsWaiting, row.docsWaiting)
    }

    func testAGateWaitingForTrustIsListedOnlyInTheInbox() throws {
        let gate = #"{"id":"gt_1","status":"waiting","kind":"gate","group":"needsYou","needsYou":true,"rowDetail":"Graph changed · 1 waits","listKey":"t9 gt_1","inboxKey":"0 t9 gt_1"}"#
        let all = try sessions(String(Self.tree.dropLast()) + ",\(gate)]")
        XCTAssertEqual(AgentsTree.sections(all).filter { $0.nodes.contains { $0.id == "gt_1" } }.map(\.id), ["inbox"])
    }

    func testARunWithNoNodeSessionYetKeepsItsGroupRow() throws {
        let run = #"{"id":"gr_1","status":"waiting","kind":"run","group":"needsYou","needsYou":true,"pending":["step-squash"],"listKey":"t9 gr_1","inboxKey":"0 t9 gr_1"}"#
        let all = try sessions(String(Self.tree.dropLast()) + ",\(run)]")
        XCTAssertEqual(AgentsTree.sections(all).filter { $0.nodes.contains { $0.id == "gr_1" } }.map(\.id), ["inbox", "wt:~"])
    }

    func testLoneHomeGroupIsHeadedOnlyUnderAnInbox() throws {
        let home = #"{"id":"m1","status":"done","group":"done","listKey":"t1 m1","listGroupKey":"0","listGroupLabel":"main"}"#
        let open = #"{"id":"m2","status":"done","group":"open","openCount":1,"listOpen":1,"listKey":"t2 m2","listGroupKey":"0","listGroupLabel":"main","inboxKey":"1 t2 m2"}"#
        XCTAssertEqual(AgentsTree.sections(try sessions("[\(home)]")).map(\.title), [nil])
        XCTAssertEqual(AgentsTree.sections(try sessions("[\(home),\(open)]")).map(\.title), ["Open", "main"])
    }

    func testTreeWaitsForTheInboxWhileSomethingNeedsYou() throws {
        let old = try sessions(#"[{"id":"a","status":"waiting","group":"needsYou","needsYou":true,"listGroupKey":"0"}]"#)
        XCTAssertFalse(AgentsTree.supported(old))
        XCTAssertTrue(AgentsTree.supported(try sessions(#"[{"id":"a","status":"done","group":"done","listGroupKey":"0"}]"#)))
        XCTAssertTrue(AgentsTree.supported(try sessions()))
        XCTAssertFalse(AgentsTree.supported(try sessions(#"[{"id":"a","status":"done","group":"done"}]"#)))
    }

    private static let before = #"""
    [
      {"id":"m1","status":"done","group":"done","listKey":"t1 m1","listGroupKey":"0"},
      {"id":"m2","status":"running","group":"running","listKey":"t2 m2","listGroupKey":"0"},
      {"id":"m3","status":"done","group":"done","listKey":"t3 m3","listGroupKey":"0"}
    ]
    """#

    private static let after = #"""
    [
      {"id":"m1","status":"done","group":"done","listKey":"t1 m1","listGroupKey":"0"},
      {"id":"m2","status":"waiting","group":"needsYou","needsYou":true,"listKey":"t2 m2","listGroupKey":"0","inboxKey":"0 m2"},
      {"id":"m3","status":"closed","group":"closed","listKey":"t3 m3","listGroupKey":"0"},
      {"id":"m4","status":"running","group":"running","listKey":"t4 m4","listGroupKey":"0"}
    ]
    """#

    private func layout(_ sessions: [AgentSession]) -> (sections: [ListSection], entries: [LayoutEntry]) {
        let sections = AgentsTree.sections(sessions)
        return (sections, AgentsTree.layout(sections, expanded: [], folded: [], unfolded: []))
    }

    func testAChangeThatMovesAVisibleRowWaitsAndNamesWhatWaits() throws {
        var hold = ListHold()
        hold.land(try sessions(Self.before))
        hold.offer(try sessions(Self.after), layout: layout, visible: ["wt:0|m1", "wt:0|m2", "wt:0|m3"], onScreen: true)
        XCTAssertEqual(hold.shown?.map(\.status), [.done, .running, .done])
        XCTAssertEqual(hold.pill, "1 needs you · 1 new · 1 moved")
        hold.land(try sessions(Self.after))
        XCTAssertNil(hold.pill)
        XCTAssertEqual(hold.shown?.map(\.id), ["m1", "m2", "m3", "m4"])
    }

    func testChangesOffScreenOrBelowTheLastVisibleRowLandAtOnce() throws {
        let appended = try sessions(Self.before.replacingOccurrences(of: "\n]", with: #",{"id":"m4","status":"running","group":"running","listKey":"t4 m4","listGroupKey":"0"}]"#))
        var hold = ListHold()
        hold.land(try sessions(Self.before))
        hold.offer(appended, layout: layout, visible: ["wt:0|m1", "wt:0|m2", "wt:0|m3"], onScreen: true)
        XCTAssertNil(hold.pill)
        XCTAssertEqual(hold.shown?.count, 4)
        hold.land(try sessions(Self.before))
        hold.offer(try sessions(Self.after), layout: layout, visible: ["wt:0|m1"], onScreen: false)
        XCTAssertNil(hold.pill)
        XCTAssertEqual(hold.shown?.count, 4)
    }

    private static func page(_ json: String, delta: Bool) -> String {
        #"{"sessions":\#(json),"removed":[],"cursor":"e.\#(delta ? 2 : 1)"\#(delta ? #","delta":true"# : "")}"#
    }

    func testASessionTheUserStartedLandsWhicheverArrivesFirst() async throws {
        let started = Self.before.replacingOccurrences(of: "\n]", with: #",{"id":"m0","status":"running","group":"running","listKey":"t0 m0","listGroupKey":"0"}]"#)
        let landed = Landed(item: QueuedAction(computer: "c", workspace: "w", command: AgentCommand.new, args: .object([:]), target: "", title: "New session"), result: .object(["session": .string("m0")]), at: .now)
        for landedFirst in [true, false] {
            let runner = ScriptedRunner(replies: [], sessions: [Self.page(Self.before, delta: false), Self.page(started, delta: true)])
            let store = AgentsStore(workspace: "w", runner: runner)
            await store.refresh()
            store.listOnScreen = true
            store.visibleRows = ["wt:0|m1", "wt:0|m2", "wt:0|m3"]
            if landedFirst { store.landed(landed) }
            await store.refresh()
            if !landedFirst {
                XCTAssertEqual(store.hold.pill, "1 new")
                store.landed(landed)
            }
            XCTAssertNil(store.hold.pill)
            XCTAssertEqual(store.shownSections.flatMap(\.rows).first?.session, "m0")
        }
    }

    func testTheUsersOwnActionLandsTheHeldListAndTheSessionsChangesForAWhile() async throws {
        let closed = Self.after.replacingOccurrences(of: #""status":"waiting","group":"needsYou","needsYou":true"#, with: #""status":"closed","group":"closed""#).replacingOccurrences(of: #","inboxKey":"0 m2""#, with: "")
        for expired in [false, true] {
            let runner = ScriptedRunner(replies: [], sessions: [Self.page(Self.after, delta: false), Self.page(Self.before, delta: true), "{}", Self.page("[]", delta: true), Self.page(closed, delta: true)])
            let store = AgentsStore(workspace: "w", runner: runner)
            store.actedLands = expired ? 0 : 10
            await store.refresh()
            store.listOnScreen = true
            store.visibleRows = ["inbox|m2", "wt:0|m1", "wt:0|m2"]
            await store.refresh()
            XCTAssertNotNil(store.hold.pill)
            try await store.close("m2")
            XCTAssertNil(store.hold.pill)
            await store.refresh()
            XCTAssertEqual(store.hold.pill != nil, expired)
            XCTAssertEqual(store.shownSections.map(\.id), expired ? ["wt:0"] : ["wt:0", "closed"])
        }
    }

    func testAQueuedActionOpensItsWindowWhenTheQueueSendsIt() async throws {
        let closed = Self.after.replacingOccurrences(of: #""status":"waiting","group":"needsYou","needsYou":true"#, with: #""status":"closed","group":"closed""#).replacingOccurrences(of: #","inboxKey":"0 m2""#, with: "")
        let runner = ScriptedRunner(replies: [], sessions: [Self.page(Self.after, delta: false), Self.page(Self.before, delta: true), Self.page(closed, delta: true)])
        let store = AgentsStore(workspace: "w", runner: runner)
        await store.refresh()
        store.listOnScreen = true
        store.visibleRows = ["inbox|m2", "wt:0|m1", "wt:0|m2"]
        await store.refresh()
        XCTAssertNotNil(store.hold.pill)
        store.landed(Landed(item: QueuedAction(computer: "c", workspace: "w", command: "agents.close", args: .object(["session": .string("m2")]), target: "session/m2", title: "Close the session"), result: .object([:]), at: .now))
        XCTAssertNil(store.hold.pill)
        await store.refresh()
        XCTAssertNil(store.hold.pill)
        XCTAssertEqual(store.shownSections.map(\.id), ["wt:0", "closed"])
    }

    func testAHeldRowStillShowsItsNewStateInPlace() async throws {
        let runner = ScriptedRunner(replies: [], sessions: [Self.page(Self.before, delta: false), Self.page(Self.after, delta: true)])
        let store = AgentsStore(workspace: "w", runner: runner)
        await store.refresh()
        store.listOnScreen = true
        store.visibleRows = ["wt:0|m1", "wt:0|m2", "wt:0|m3"]
        await store.refresh()
        XCTAssertEqual(store.hold.pill, "1 needs you · 1 new · 1 moved")
        let rows = store.shownSections.flatMap(\.rows)
        XCTAssertEqual(rows.map(\.id), ["wt:0|m1", "wt:0|m2", "wt:0|m3"])
        XCTAssertEqual(rows.map(\.item.node.session.glyph), [.done, .permission, .closed])
        XCTAssertEqual(store.sessions.needsYouCount, 1)
        store.landList()
        XCTAssertEqual(store.shownSections.map(\.id), ["inbox", "wt:0", "closed"])
    }
}
