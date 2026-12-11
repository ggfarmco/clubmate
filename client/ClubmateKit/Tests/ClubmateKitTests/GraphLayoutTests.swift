import Foundation
import XCTest

import ClubmateProtocol

import ClubmateKit

final class GraphLayoutTests: XCTestCase {
    private static let walkthrough = """
    {"type": "graph", "id": "g", "props": {
      "nodes": [
        {"id": "slicer", "label": "Slicer", "state": "idle · 3 turns", "start": true, "outs": [
          {"id": "step", "label": "step", "count": 3, "state": "last"},
          {"id": "complete", "label": "complete", "state": "never"}]},
        {"id": "quizzer", "label": "Quizzer", "state": "waiting for you", "attention": true, "outs": [
          {"id": "understood", "label": "understood", "count": 1, "state": "taken"},
          {"id": "gaps", "label": "gaps", "count": 1, "state": "taken"},
          {"id": "finish", "label": "finish", "state": "never"}]},
        {"id": "reconciler", "label": "Reconciler", "state": "not started", "pending": true, "outs": [
          {"id": "reported", "label": "reported", "state": "never", "end": true}]}],
      "edges": [
        {"from": "slicer", "out": "step", "to": "quizzer", "state": "last"},
        {"from": "slicer", "out": "complete", "to": "reconciler", "state": "never"},
        {"from": "quizzer", "out": "understood", "to": "slicer", "state": "taken"},
        {"from": "quizzer", "out": "gaps", "to": "slicer", "state": "taken"},
        {"from": "quizzer", "out": "finish", "to": "reconciler", "state": "never"}],
      "moves": [
        {"node": "slicer", "cause": -1, "tooltip": "move 1 · Slicer · 23:20"},
        {"node": "quizzer", "cause": 0, "out": "step", "tooltip": "move 2 · Quizzer · 23:22", "current": true, "last": true}]
    }}
    """

    private func graph(_ json: String) throws -> SDUIGraph {
        try XCTUnwrap(JSONDecoder().decode(SDUINode.self, from: Data(json.utf8)).graph())
    }

    private func kinds(_ layout: GraphLayout) -> [Int: GraphRoute.Kind] {
        Dictionary(uniqueKeysWithValues: layout.routes.map { ($0.edge, $0.kind) })
    }

    func testDanglingReferencesAreSkipped() throws {
        let json = """
        {"type": "graph", "id": "g", "props": {
          "nodes": [{"id": "a", "label": "A", "state": "", "start": true, "outs": [{"id": "x", "label": "x", "state": "taken"}]}],
          "edges": [{"from": "a", "out": "x", "to": "ghost", "state": "taken"}, {"from": "a", "out": "nope", "to": "a", "state": "taken"}, {"from": "a", "out": "x", "to": "a", "state": "last"}],
          "moves": [{"node": "a", "cause": 7, "tooltip": ""}, {"node": "a", "cause": 1e300, "tooltip": ""}]
        }}
        """
        let graph = try graph(json)
        let layout = GraphLayout(graph: graph, metrics: GraphMetrics())
        XCTAssertEqual(graph.moves.map(\.cause), [-1, -1])
        XCTAssertEqual(kinds(layout), [2: .back])
        XCTAssertEqual(layout.port(node: "ghost", out: "x"), .zero)
    }
}
