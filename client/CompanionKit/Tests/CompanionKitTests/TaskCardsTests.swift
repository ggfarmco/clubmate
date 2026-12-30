import ClubmateClient
import XCTest

import CompanionKit

private let connectNode = """
{"type": "request.connectRepo", "id": "s/connect/cr_1", "props": {"request": "cr_1", "title": "Connect 2 repos?", "connect": "Connect", "seen": "abc",
 "repos": [{"key": "/r/auth", "name": "auth", "path": "~/r/auth", "remote": "github.com/acme/auth", "state": "main · clean"},
           {"key": "/r/shop", "name": "shop", "path": "~/r/shop", "state": "3 behind origin/main", "warn": true}]}}
"""

private let landNode = """
{"type": "request.land", "id": "s/land/lr_1", "props": {"request": "lr_1", "title": "Land auth?", "name": "auth",
 "options": [{"id": "review", "label": "Review…"}, {"id": "merge", "label": "Merge"}, {"id": "leave", "label": "Leave it unlanded…"}]}}
"""

private let reposNode = """
{"type": "repos", "id": "s/repos", "props": {"title": "2 repos", "foldKey": "card/1", "action": "a", "rowAction": "b", "summary": [{"text": "1 failed", "tone": "danger"}],
 "footer": "All children done", "footerAction": "s/repos/footer",
 "rows": [{"id": "r1", "order": 1, "name": "auth", "path": "/r/auth", "session": "kid", "landsBy": "merge", "state": "failed", "tone": "danger", "opens": true, "open": true, "tail": "tests failed", "actions": "s/repos/r1/actions", "foldKey": "failed/1"},
          {"id": "r2", "order": 2, "name": "shop", "landsBy": "merge", "state": "waits for 1", "opens": true, "foldKey": "waits/0"}]},
 "children": [{"type": "stack", "id": "s/repos/r1/actions", "children": [
   {"type": "button", "id": "fix", "props": {"label": "Ask it to fix", "action": "repoFix"}},
   {"type": "button", "id": "session", "props": {"label": "Open its session", "action": "repoSession"}},
   {"type": "button", "id": "code", "props": {"label": "Open in Code", "action": "repoCode"}},
   {"type": "spacer"},
   {"type": "button", "id": "leave", "props": {"label": "Leave it unlanded…", "action": "repoLeave", "confirm": "Leave auth unlanded?"}}]},
  {"type": "stack", "id": "s/repos/footer", "children": [{"type": "button", "id": "archive", "props": {"label": "Archive task…", "action": "archive"}}]}]}
"""

private let planJSON = """
{"session": "s", "title": "Pause", "workspace": "shop", "sessions": 3, "seen": "plan1", "blockers": [], "holds": [], "repos": [
 {"name": "auth", "path": "/r/auth", "worktree": {"action": "remove"}, "branch": {"action": "delete"}, "summary": "Worktree removed · branch deleted", "seen": "tip1", "state": {"path": "/r/auth/.worktrees/x"}},
 {"name": "shop", "path": "/r/shop", "worktree": {"action": "keep"}, "branch": {"action": "keep"}, "summary": "Worktree kept · branch kept", "why": "1 file would be lost — open it on the Mac", "whyTone": "warning", "seen": "tip2", "state": {"path": "/r/shop/.worktrees/x"}}]}
"""

private func decoded<T: Decodable>(_ json: String, as type: T.Type = T.self) throws -> T {
    try JSONDecoder.clubmate.decode(type, from: Data(json.utf8))
}

private let heldNode = """
{"type": "request.land", "id": "s/gateCard/lg_1", "props": {"request": "lg_1", "title": "Plan pipeline still asks for changes after 2 rounds", "name": "Write the plan", "question": "Accept the plan as done?",
 "options": [{"id": "merge", "label": "Accept as done", "kind": "allow_once"}, {"id": "more", "label": "One more round"}, {"id": "leave", "label": "Stop", "kind": "reject_once"}]}}
"""

private let secretNode = """
{"type": "permissionCard", "id": "k/permission/permission-1", "props": {"request": "permission-1", "session": "k", "text": "Claude wants to use GH_TOKEN", "title": "GH_TOKEN", "command": "GH_TOKEN → gh pr list", "caption": "Release notes · below",
 "options": [{"id": "allow_once", "label": "Allow once", "kind": "allow_once", "shortcut": "opt+1"}, {"id": "allow_always", "label": "Allow for this session", "kind": "allow_always", "shortcut": "opt+2", "confirmTitle": "Allow GH_TOKEN for this session?", "confirmText": "Until it closes."}, {"id": "reject_once", "label": "Deny", "kind": "reject_once", "shortcut": "opt+3"}]}}
"""

private func transcript(request: String = "null", repos: String = "null", session: String = #"{"id": "s", "status": "done"}"#) throws -> AgentTranscript {
    try decoded(#"{"session": \#(session), "entries": [], "request": \#(request), "repos": \#(repos)}"#)
}

private func landCard() throws -> LandCard {
    guard case .land(let card) = try transcript(request: landNode).request else { throw RemoteError.badResponse }
    return card
}

@MainActor
private final class TaskListRunner: CommandRunner {
    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        guard id == AgentCommand.sessions else { return .array([]) }
        return try JSONDecoder().decode(JSONValue.self, from: Data("""
        [{"id": "o", "status": "done", "taskFinished": true, "taskRows": [{"name": "ok", "session": "fine", "word": "merged"}, {"name": "bad", "session": "bad", "word": "failed", "tone": "danger"}]},
         {"id": "fine", "status": "done", "parentSession": "o", "repo": "ok"}, {"id": "bad", "status": "error", "parentSession": "o", "repo": "bad"}]
        """.utf8))
    }
}

@MainActor
private final class TaskRunner: CommandRunner {
    var requests: [String]
    var failure: (any Error)?
    var reply: JSONValue = .object([:])
    var during: (() -> Void)?
    private(set) var sent: [(id: String, args: JSONValue?)] = []

    init(requests: [String] = [], failure: (any Error)? = nil) {
        self.requests = requests
        self.failure = failure
    }

    var commands: [String] { sent.map(\.id) }

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        if id == AgentCommand.sessions {
            return .array([.object(["id": .string("s"), "status": .string("done"), "requests": .array(requests.map(JSONValue.string))])])
        }
        sent.append((id, args))
        during?()
        if let failure { throw failure }
        return reply
    }
}

@MainActor
final class TaskCardsTests: XCTestCase {
    func testLiveReposKeepOnlyActionsThePhoneCanRun() throws {
        let node: SDUINode = try decoded(reposNode)
        let card = try XCTUnwrap(ReposCard(screenNode: node))
        XCTAssertEqual(card.rows.first?.buttons.map(\.id), ["repoFix", "repoSession", "repoLeave"])
        XCTAssertEqual(card.rows.first?.buttons.last?.confirm, "Leave auth unlanded?")
        XCTAssertEqual(card.archive, "Archive task…")
        XCTAssertNil(ReposCard(screenNode: try decoded(landNode)))
    }

    func testVoiceTargetsTheComposingSession() {
        var ref = ScreenRef(workspace: WorkspaceRef(computer: "mac", workspace: "ws"), route: "agents.aside",
                            params: ["session": "A", "aside": "B"])
        XCTAssertEqual(ref.chatSession(ClientRoutes().behaviour(of: ref.route)), "B")
        ref.route = "agents.session"
        XCTAssertEqual(ref.chatSession(ClientRoutes().behaviour(of: ref.route)), "A")
        ref.route = "agents.aside"
        ref.params["aside"] = ""
        XCTAssertEqual(ref.chatSession(ClientRoutes().behaviour(of: ref.route)), "A")
    }
}
