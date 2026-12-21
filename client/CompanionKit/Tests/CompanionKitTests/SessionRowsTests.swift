import Foundation
import XCTest

import CompanionKit

final class SessionRowsTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    private static let exit1 = SessionFailure(word: "exit 1", badge: "Stopped · exit 1", line: "Claude exited with status 1.")

    func testFailedSessionOffersTheMacsRemoteActionsAndNamesTheRest() throws {
        let json = #"{"id":"e","status":"error","failure":{"word":"Stopped","badge":"Stopped · error","line":"Sign in to continue using Claude.","actions":[{"id":"signin","label":"Sign in","icon":"person.badge.key"},{"id":"retry","label":"Retry","icon":"arrow.clockwise","command":"agents.resume","args":{"session":"e"}},{"id":"continue","label":"Hand off to a new session","icon":"arrow.turn.down.right","command":"agents.handoff","args":{"session":"e"}}]}}"#
        let session = try JSONDecoder().decode(AgentSession.self, from: Data(json.utf8))
        XCTAssertEqual(session.failureButtons { $0 == "agents.resume" }.map(\.id), ["retry"])
        XCTAssertEqual(session.failureButtons { $0 == "agents.resume" }.first?.args, ["session": "e"])
        XCTAssertEqual(session.failureOnMac("Mac Studio"), ["Sign in on Mac Studio"])
        XCTAssertEqual(AgentSession(id: "old", status: .error, failure: Self.exit1).failureButtons { _ in true }, [])
    }

    func testNeedsYouGroupIsOldestFirstBySubtree() {
        let ago = { (seconds: Double) in self.now.addingTimeInterval(-seconds) }
        let needs = AgentSession.grouped([
            AgentSession(id: "a", status: .waiting, updatedAt: ago(1), needsYouSince: ago(60)),
            AgentSession(id: "b", status: .done, updatedAt: ago(500), group: .needsInput),
            AgentSession(id: "c", parentSession: "b", status: .waiting, updatedAt: ago(500), needsYouSince: ago(300)),
        ]).first { $0.group == .needsInput }?.sessions
        XCTAssertEqual(needs?.map(\.id), ["b", "a"])
    }

    func testAGateRowNeedsYouOnlyWhenThePluginSaysSo() {
        let parent = AgentSession.grouped([
            AgentSession(id: "p", status: .done, needsYou: false),
            AgentSession(id: "gt_a", parentSession: "p", status: .waiting, needsYou: true, kind: GateEntry.kind),
            AgentSession(id: "gt_b", parentSession: "p", status: .waiting, needsYou: false, kind: GateEntry.kind),
        ]).flatMap(\.sessions).first { $0.id == "p" }
        XCTAssertEqual(parent?.waitingDescendants, 1)
    }

    func testAMirrorOfALiftedNeedShowsWhoAsksBelow() throws {
        let json = #"{"id":"r","status":"done","group":"needsYou","inboxKey":"0 t r","inboxTarget":"k2","inboxWords":"2 below · Fix: Review asks for changes"}"#
        let session = try JSONDecoder.clubmate.decode(AgentSession.self, from: Data(json.utf8))
        XCTAssertEqual(session.inboxTarget, "k2")
        XCTAssertEqual(session.listLine(now: now, mirror: true, place: "main")?.text, "2 below · Fix: Review asks for changes")
        XCTAssertNotEqual(session.listLine(now: now, mirror: false)?.text, "2 below · Fix: Review asks for changes")
    }

    func testAFoldedParentShowsTheWordsOfTheMac() throws {
        let line = { (folded: String, open: Bool) in
            let json = #"{"id":"p","status":"done","rowWord":"↑ asks","rowLine":"↑ asks","rowFolded":"\#(folded)"}"#
            let session = try JSONDecoder.clubmate.decode(AgentSession.self, from: Data(json.utf8))
            return session.listLine(now: self.now, mirror: false, waitingChildren: 2, folded: !open)
        }
        XCTAssertEqual(try line("↑ asks · 1 below", false), SessionStateLine(text: "↑ asks · 1 below", tone: .needsYou))
        XCTAssertEqual(try line("↑ asks · 1 below", true)?.text, "↑ asks")
        XCTAssertEqual(try line("", false)?.text, "↑ asks")
    }
}
