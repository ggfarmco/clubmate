import Foundation
import XCTest

import ClubmateProtocol

import ClubmateKit

final class SDUIFlowTests: XCTestCase {
    private func node(_ json: String) throws -> SDUINode {
        try JSONDecoder().decode(SDUINode.self, from: Data(json.utf8))
    }

    func testEdgeAtFindsTheNearestRoute() throws {
        let flow = SDUIFlow(
            cards: [SDUIFlow.Card(id: "a", label: "A", state: "", outs: [SDUIFlow.Out(id: "x", label: "x", state: .plain)]), SDUIFlow.Card(id: "b", label: "B", state: "", outs: [])],
            edges: [SDUIFlow.Edge(from: "a", out: "x", to: "b", state: .plain, tooltip: "when A is done → prompt B")]
        )
        let layout = GraphLayout(flow: flow, metrics: GraphMetrics())
        let route = try XCTUnwrap(layout.routes.first)
        XCTAssertEqual(layout.edge(at: route.middle, tolerance: 1), 0)
        XCTAssertNil(layout.edge(at: CGPoint(x: route.middle.x, y: route.middle.y + 40), tolerance: 7))
    }
}
