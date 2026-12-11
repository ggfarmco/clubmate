import Foundation
import XCTest

import CompanionKit

final class GraphsTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    private func runPage() throws -> (rows: [JSONValue], runs: [AgentRunRow], dock: [AgentDockRow]) {
        let json = #"""
        {"sessions":[{"id":"agt_c","workspace":"ws","title":"Review gate · Coder","status":"idle","run":{"id":"gr_1","title":"Review gate"}},
                     {"id":"agt_x","workspace":"ws","title":"Solo","status":"done"},
                     {"id":"gr_1","kind":"run","workspace":"ws","title":"Review gate","status":"waiting","needsYou":true,"run":{"id":"gr_1","title":"Review gate","number":4}}],
         "runs":[{"id":"gr_1","graph":"review-gate","title":"Review gate","number":4,"state":"running","detail":"turn 2","sessions":["agt_c"],"home":"group","group":"running","status":"running"},
                 {"id":"gr_9","graph":"nightly","title":"Nightly","state":"emptied","detail":"no sessions","sessions":[],"home":"closed","group":"closed","status":"closed"}],
         "dock":[{"id":"service","label":"Service","icon":"gearshape.2","detail":"1","phoneDetail":"1","state":"asks you","attention":true},
                 {"id":"gates","label":"Gates","icon":"checkmark.shield","detail":"4","phoneDetail":"4","state":"1 landing","which":"into main"},
                 {"id":"graphs","label":"Graphs","icon":"point.3.connected.trianglepath.dotted","detail":"5","phoneDetail":"5","state":"2 to trust","attention":true}]}
        """#
        let page = try JSONDecoder().decode(JSONValue.self, from: Data(json.utf8))
        return (page["sessions"]?.arrayValue ?? [], try page["runs"]!.decode([AgentRunRow].self), try page["dock"]!.decode([AgentDockRow].self))
    }

    func testGraphCommandFallsBackOnOldMac() {
        let old = Hello(computer: ComputerInfo(id: "m", name: "M"), version: "1", commands: ["graphs.show"], topics: [])
        let new = Hello(computer: ComputerInfo(id: "m", name: "M"), version: "1", commands: ["agents.graph-show", "graphs.show"], topics: [])
        XCTAssertEqual(GraphCommand.id(GraphCommand.show, supports: old.commands.contains), "graphs.show")
        XCTAssertEqual(GraphCommand.id(GraphCommand.show, supports: new.commands.contains), "agents.graph-show")
    }
}
