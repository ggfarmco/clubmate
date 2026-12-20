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

    func testTreeWaitsForTheInboxWhileSomethingNeedsYou() throws {
        let old = try sessions(#"[{"id":"a","status":"waiting","group":"needsYou","needsYou":true,"listGroupKey":"0"}]"#)
        XCTAssertFalse(AgentsTree.supported(old))
        XCTAssertTrue(AgentsTree.supported(try sessions(#"[{"id":"a","status":"done","group":"done","listGroupKey":"0"}]"#)))
        XCTAssertTrue(AgentsTree.supported(try sessions()))
        XCTAssertFalse(AgentsTree.supported(try sessions(#"[{"id":"a","status":"done","group":"done"}]"#)))
    }

    func testABoardSectionHasNoWorktreeToStartASessionIn() throws {
        let sections = AgentsTree.sections(try sessions(#"""
        [
          {"id":"m1","worktree":"/r/m","status":"done","group":"done","listKey":"t1 m1","listGroupKey":"0","listGroupLabel":"main"},
          {"id":"c1","worktree":"/r/m","status":"running","group":"running","listKey":"t2 c1","listGroupKey":"1t2 board:fb_1","listGroupLabel":"Борда","listGroupBoard":true}
        ]
        """#))
        XCTAssertEqual(sections.map(\.kind), [.worktree("0"), .worktree("1t2 board:fb_1")])
        XCTAssertEqual(sections[0].worktree, "/r/m")
        XCTAssertNil(sections[1].worktree)
    }

    func testRunsGetTheirOwnSectionAfterTheWorktreesAndTheirCopyNamesTheWorktree() throws {
        let rows = try JSONDecoder.clubmate.decode([JSONValue].self, from: Data(#"""
        [
          {"id":"m1","worktree":"/r/m","status":"done","group":"done","listKey":"t1 m1","listGroupKey":"0","listGroupLabel":"main"},
          {"id":"gr_1","kind":"run","worktree":"/r/b","status":"waiting","group":"needsYou","needsYou":true,"listKey":"t0 n1","listGroupKey":"1t0 /r/b","listGroupLabel":"chore","inboxKey":"0 t0 gr_1"},
          {"id":"n1","worktree":"/r/b","run":{"id":"gr_1"},"status":"running","group":"running","listKey":"t0 n1","listGroupKey":"1t0 /r/b","listGroupLabel":"chore"},
          {"id":"n2","worktree":"/r/b","run":{"id":"gr_2"},"status":"running","group":"running","listKey":"t2 n2","listGroupKey":"1t0 /r/b","listGroupLabel":"chore"}
        ]
        """#.utf8))
        let runs = try JSONDecoder.clubmate.decode([AgentRunRow].self, from: Data(#"""
        [
          {"id":"gr_1","graph":"g","title":"Nightly","state":"asks","detail":"asks you","needsYou":true,"sessions":["n1"],"home":"group","group":"needsYou","status":"waiting","listGroupKey":"2","listGroupLabel":"Runs"},
          {"id":"gr_2","graph":"g","title":"Tidy","state":"running","detail":"turn 1","sessions":["n2"],"home":"group","group":"running","status":"running","listGroupKey":"2","listGroupLabel":"Runs"}
        ]
        """#.utf8))
        let sections = AgentsTree.sections(RunRows.sessions(rows, runs: runs))
        XCTAssertEqual(sections.map(\.kind), [.needsYou, .worktree("0"), .runs])
        XCTAssertEqual(sections.map(\.title), ["Needs you", "main", "Runs"])
        XCTAssertEqual(sections[2].nodes.map(\.id), ["gr_1", "gr_2"])
        XCTAssertNil(sections[2].worktree)
        XCTAssertEqual(sections[0].rows(expanded: [], folded: [], unfolded: []).map(\.place), ["chore"])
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

    func testAFoldedParentHidesItsRowsThatNeedYou() throws {
        var rows = [
            #"{"id":"r","status":"done","group":"needsYou","listKey":"t0 r","listGroupKey":"0","listGroupLabel":"main","inboxKey":"0 t0 r"}"#,
            #"{"id":"o","parentSession":"r","status":"done","group":"needsYou","listKey":"t1 o","listGroupKey":"0"}"#,
        ]
        for i in 0..<29 {
            let needs = i == 7 || i == 20
            rows.append(#"{"id":"k\#(i)","parentSession":"o","status":"\#(needs ? "done" : "closed")","group":"\#(needs ? "needsYou" : "closed")","needsYou":\#(needs),"listKey":"t\#(100 + i) k\#(i)","listGroupKey":"0"}"#)
        }
        let sessions = try JSONDecoder.clubmate.decode([AgentSession].self, from: Data(("[" + rows.joined(separator: ",") + "]").utf8))
        let home = try XCTUnwrap(AgentsTree.sections(sessions).first { $0.kind == .worktree("0") })
        let shown = { (expanded: Set<String>) in home.rows(expanded: expanded, folded: [], unfolded: []).map(\.item.id) }
        XCTAssertEqual(shown([]), ["r"])
        XCTAssertEqual(shown(["r"]), ["r", "o"])
        XCTAssertEqual(shown(["r", "o"]).count, 31)
        let orch = try XCTUnwrap(home.rows(expanded: ["r"], folded: [], unfolded: []).last?.item)
        XCTAssertEqual(orch.node.session.listLine(now: Date(), mirror: false, waitingChildren: orch.node.waitingDescendants, folded: !orch.expanded)?.text, "2 need you")
    }
}
