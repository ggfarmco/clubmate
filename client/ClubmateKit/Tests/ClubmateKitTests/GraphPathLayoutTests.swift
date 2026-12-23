import CoreGraphics
import Foundation
import XCTest

import ClubmateKit
import ClubmateProtocol

final class GraphPathLayoutTests: XCTestCase {
    func testTheLargestBoardIsPlacedQuicklyWithoutOverlap() {
        let main = (1...40).map { "m\($0)" }
        let largest = board(main, trays: (0..<8).map { i in
            Tray(steps: (0..<3).map { "v\(i)\($0)" }, from: main[i * 5], to: main[i * 5 + 1])
        }, back: 200)
        let odd = [
            board(["a"], trays: [Tray(steps: ["x"], from: nil, to: "a"), Tray(steps: ["y", "z"], from: nil, to: nil)]),
            board(["a", "b", "c", "d"], trays: [
                Tray(steps: ["o1", "o2"], from: "a", to: "b"), Tray(steps: ["p"], from: "a", to: "c"), Tray(steps: ["q"], from: "b", to: "c"),
                Tray(steps: ["r"], from: nil, to: "b"), Tray(steps: ["s"], from: "c", to: nil), Tray(steps: ["t"], from: "d", to: "a"),
            ]),
            board(["a", "b"], trays: [Tray(steps: (1...62).map { "o\($0)" }, from: "a", to: "b")]),
        ]
        for pane in [CGSize(width: 697, height: 572), CGSize(width: 617, height: 386), CGSize(width: 1192, height: 895)] {
            for graph in [largest] + odd {
                let layout = GraphPathLayout(graph: graph, pane: pane) { CGFloat($0.count) * 7.2 }
                XCTAssertEqual(Set(layout.order), Set(graph.nodes.map(\.id)))
                for node in graph.nodes {
                    XCTAssertEqual(layout.cards[node.id].map { $0.minX.isFinite && $0.minY.isFinite && $0.width > 0 && $0.height > 0 }, true, node.id)
                }
                let boxes = (graph.path?.main ?? []).compactMap { layout.cards[$0] } + layout.trays.map(\.rect)
                for i in boxes.indices {
                    XCTAssertFalse(boxes[..<i].contains { $0.intersects(boxes[i]) }, "\(pane) \(boxes[i])")
                }
            }
            let quickest = (0..<3).map { _ in
                ContinuousClock().measure { _ = GraphPathLayout(graph: largest, pane: pane) { CGFloat($0.count) * 7.2 } }
            }.min()
            XCTAssertLessThan(quickest ?? .seconds(1), .milliseconds(100))
        }
    }

    private struct Tray {
        let steps: [String]
        let from: String?
        let to: String?
    }

    private func board(_ main: [String], trays: [Tray], back: Int = 0) -> SDUIGraph {
        let steps = main + trays.flatMap(\.steps)
        let nodes = steps.map { id -> JSONValue in
            .object(["id": .string(id), "label": .string("Step \(id): read it"), "no": .number(Double((main.firstIndex(of: id) ?? -1) + 1)), "counts": .string("back: 2 in, 1 out"), "also": .string("also to step 3")])
        }
        let plain = zip(main, main.dropFirst()).map { ($0, $1, "plain") }
        let returns = (0..<back).map { (steps[$0 % (steps.count - 1) + 1], steps[$0 % 5], "never") }
        let edges = (plain + returns).map { from, to, state -> JSONValue in
            .object(["from": .string(from), "to": .string(to), "out": .string(to), "state": .string(state)])
        }
        let places = trays.map { tray -> JSONValue in
            var fields: [String: JSONValue] = ["steps": .array(tray.steps.map { .string($0) }), "also": .string("also to step 4")]
            fields["from"] = tray.from.map { .string($0) }
            fields["to"] = tray.to.map { .string($0) }
            return .object(fields)
        }
        let path = JSONValue.object(["main": .array(main.map { .string($0) }), "trays": .array(places)])
        return SDUINode(type: "graph", id: "g", props: ["nodes": .array(nodes), "edges": .array(edges), "path": path]).graph()!
    }
}
