import XCTest

import ClubmateProtocol

final class ActivityTests: XCTestCase {
    func testActivitiesDecodeWithTheContractShapeAndTolerateNewKinds() throws {
        let json = """
        {"workspace":"w1","plugin":"agents","list":[
          {"id":"agents:session/agt_1","kind":"session","title":"Fix","model":"claude","root":"/r","state":"needsYou","word":"session"},
          {"id":"x:y","kind":"widget","title":"Y","state":"sleeping"}
        ]}
        """
        let decoded = try JSONDecoder().decode(Activities.self, from: Data(json.utf8))

        XCTAssertEqual(decoded.list[0], Activity(id: "agents:session/agt_1", kind: .session, title: "Fix", model: "claude", root: "/r", state: .needsYou, word: "session"))
        XCTAssertEqual(decoded.list[1].kind, .page)
        XCTAssertEqual(decoded.list[1].state, .running)
        XCTAssertEqual(ActivityID.kind(of: "editor-nvim:/r/.worktrees/a"), .nvim)
        XCTAssertEqual(ActivityID.nvimRoot(of: "editor-nvim:/r/.worktrees/a"), "/r/.worktrees/a")
        XCTAssertEqual(ActivityID.sessionID(of: "agents:session/agt_1"), "agt_1")
        XCTAssertEqual(ActivityID.local(of: "wiki:page/review-flow"), "page/review-flow")
    }
}
