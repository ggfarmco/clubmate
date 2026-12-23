import Foundation
import XCTest

import ClubmateProtocol

final class EventRowDecodeTests: XCTestCase {
    private func list(_ id: String) throws -> SDUINode {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("StoreContract/Fixtures/sdui-rows.json")
        let root = try JSONDecoder().decode(SDUINode.self, from: Data(contentsOf: url))
        return try XCTUnwrap(root.children.first { $0.id == id })
    }

    func testAnEventRowDrawsItsTimeAndTextOnce() throws {
        let rows = try list("journal").newest.items()

        XCTAssertEqual(rows.map(\.lead), ["23:45", "23:48", nil])
        XCTAssertEqual(rows.map(\.detail), ["Developer → QA", nil, "d"])
        XCTAssertEqual(rows.map(\.excerpt), [nil, "Проект для #2075:\nчасть 1", nil])
        XCTAssertEqual(rows.compactMap(\.caption), [])
        XCTAssertEqual(rows.map(\.isEvent), [true, true, false])
    }

    func testARowKeepsItsColumns() throws {
        let rows = try list("team").newest.items()

        XCTAssertEqual(rows.map { $0.cells.map(\.text) }, [["Filled by", "Now"], ["Dev-1", "2 blocked"], []])
        XCTAssertEqual(rows[1].cells.last?.detail, "#7, #6 at Merge")
        XCTAssertEqual(rows[1].cells.last?.tone, "danger")
        XCTAssertEqual(rows.map(\.under), [false, false, true])
    }

    func testAGridPutsTheCardBesideItsAgent() throws {
        let lines = SDUIGridLine.lines(try list("grid").newest.items())

        XCTAssertEqual(lines.map { $0.items.map(\.id) }, [["columns"], ["person:1"], ["fill:dev", "rolerow:dev:1"], ["rolerow:dev:2", "assign:dev:2"], ["gate:dev"], ["fill:qa"], ["fill:sec"]])
        XCTAssertEqual(lines[2][1]?.grid?.now.map(\.text), ["Working on #3"])
        XCTAssertEqual(lines[2][0]?.grid?.change, "Change")
        XCTAssertEqual([lines[1][0]?.avatar?.text, lines[1][0]?.avatar?.colour], ["A", "magenta"])
        XCTAssertEqual(lines.compactMap { $0[0]?.grid?.apart }, [false, true, false, false, false, false])
        XCTAssertEqual(lines.compactMap { $0[0]?.grid?.acts }, [true, true, true, false, true, false])
        XCTAssertEqual(SDUIGridLine.blocks(lines).map { $0.map(\.id) }, [["columns"], ["person:1"], ["fill:dev", "rolerow:dev:2", "gate:dev"], ["fill:qa"], ["fill:sec"]])
    }

    func testTheRouteReplacesItsOlderList() throws {
        let route = try list("route").newest

        XCTAssertEqual(route.type, "route")
        XCTAssertEqual(route.id, "route")
        XCTAssertEqual(route.routeSteps().map(\.state), [.done, .skipped, .here, .ahead, .ahead])
        XCTAssertEqual(route.routeSteps().last?.name, "Merge · Requester")
    }

    func testAnUnknownNewerTypeKeepsTheOlderNode() {
        let node = SDUINode(type: "list", id: "l", props: ["newer": .object(["type": .string("hologram")])])

        XCTAssertEqual(node.newest, node)
    }
}
