import XCTest

import ClubmateKit

final class GraphFillLayoutTests: XCTestCase {
    private let ids = ["analyst", "architect", "archcheck", "developer", "challenger", "qa", "second", "check", "merge"]

    private func flow(back: [(String, String)] = []) -> SDUIFlow {
        let forward = zip(ids, ids.dropFirst()).map { SDUIFlow.Edge(from: $0, out: "next", to: $1, state: .plain) }
        let backs = back.map { SDUIFlow.Edge(from: $0.0, out: "back", to: $0.1, state: .never, label: "back · cap 3") }
        let cards = ids.map { SDUIFlow.Card(id: $0, label: $0, state: "", start: $0 == ids[0], outs: [SDUIFlow.Out(id: "next", label: "", state: .plain), SDUIFlow.Out(id: "back", label: "", state: .never)]) }
        return SDUIFlow(cards: cards, edges: forward + backs, reached: false)
    }

    func testTheChainWrapsIntoRowsThatFitThePane() {
        let wide = GraphFillLayout(flow: flow(), pane: CGSize(width: 1100, height: 640))
        XCTAssertEqual(wide.rows, [["analyst", "architect", "archcheck", "developer", "challenger"], ["merge", "check", "second", "qa"]])
        XCTAssertEqual(wide.order, ids)

        let strip = GraphFillLayout(flow: flow(), pane: CGSize(width: 2400, height: 200))
        XCTAssertEqual(strip.rows, [ids])

        for layout in [wide, strip, GraphFillLayout(flow: flow(), pane: CGSize(width: 640, height: 700))] {
            XCTAssertGreaterThan(layout.scale, 0.75)
        }
    }

    func testATallPaneGetsTwoRowsAtALargerScaleInsteadOfOneSmallRow() {
        let six = Array(ids.prefix(6))
        let forward = zip(six, six.dropFirst()).map { SDUIFlow.Edge(from: $0, out: "next", to: $1, state: .plain) }
        let cards = six.map { SDUIFlow.Card(id: $0, label: $0, state: "", start: false, outs: [SDUIFlow.Out(id: "next", label: "", state: .plain)]) }
        let layout = GraphFillLayout(flow: SDUIFlow(cards: cards, edges: forward, reached: false), pane: CGSize(width: 1280, height: 700))
        XCTAssertEqual(layout.rows.count, 2)
        XCTAssertGreaterThan(layout.scale, 1.2)
    }

    func testAShortRowStartsUnderTheEndOfTheRowAbove() throws {
        let layout = GraphFillLayout(flow: flow(back: [("qa", "developer")]), pane: CGSize(width: 1100, height: 640))
        let turn = try XCTUnwrap(layout.routes.first { $0.edge == 4 })
        XCTAssertEqual(turn.points.first?.x, turn.points.last?.x)
        XCTAssertEqual(layout.cards["qa"]?.midX, layout.cards["challenger"]?.midX)
    }

    func testBackEdgesKeepClearOfEachOtherAndOfTheCards() throws {
        let flow = flow(back: [("archcheck", "architect"), ("challenger", "developer"), ("qa", "developer"), ("second", "developer"), ("check", "developer"), ("archcheck", "analyst")])
        for pane in [CGSize(width: 1100, height: 640), CGSize(width: 640, height: 700), CGSize(width: 1500, height: 900)] {
            let layout = GraphFillLayout(flow: flow, pane: pane)
            let backs = layout.routes.filter { $0.kind == .back }
            XCTAssertEqual(backs.count, 6)
            let pills = try backs.map { route in
                let at = try XCTUnwrap(layout.labels[route.edge])
                return CGRect(x: at.x - 45, y: at.y - 10, width: 90, height: 20)
            }
            for (i, pill) in pills.enumerated() {
                XCTAssertFalse(layout.cards.values.contains { $0.intersects(pill) }, "label \(i) covers a card in \(pane)")
                XCTAssertFalse(pills[(i + 1)...].contains { $0.intersects(pill) }, "label \(i) covers a label in \(pane)")
                XCTAssertTrue(CGRect(origin: .zero, size: layout.size).contains(pill), "label \(i) is cut in \(pane)")
            }
            XCTAssertEqual(Set(backs.map { "\($0.points.last ?? .zero)" }).count, backs.count)
        }
    }
}
