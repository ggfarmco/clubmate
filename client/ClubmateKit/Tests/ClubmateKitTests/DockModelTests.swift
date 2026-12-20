import Foundation
import XCTest

import ClubmateKit
import ClubmateProtocol

final class DockModelTests: XCTestCase {
    private let plugins = ["agents", "backlog", "wiki", "graphs", "cron", "triggers", "processes"]

    func testIndexCountsMore() {
        let dock = DockModel.moveToMore("backlog", in: DockState(order: plugins))

        XCTAssertEqual(DockModel.overflow(order: dock.order, more: dock.more, width: 256), ["triggers", "processes", "backlog"])
        XCTAssertEqual(DockModel.plugin(at: 2, dock: dock), "wiki")
        XCTAssertEqual(DockModel.plugin(at: 7, dock: dock), "backlog")
        XCTAssertNil(DockModel.plugin(at: 8, dock: dock))
    }

    func testDefaultOrderPutsFactoryAfterAgents() throws {
        let sections = try ["wiki", "backlog", "terminals", "editor-nvim", "factory", "agents"].map(section)
        let order = DockModel.plugins(sections).map(\.id)

        XCTAssertEqual(order, ["agents", "factory", "editor-nvim", "terminals", "backlog", "wiki"])
        XCTAssertEqual(DockModel.visible(order: order, more: [], width: 200), ["agents", "factory", "editor-nvim"])
        XCTAssertEqual(DockModel.visible(order: order, more: [], width: 200, name: 200), ["agents", "factory"])
        XCTAssertEqual(DockModel.overflow(order: order, more: [], width: 256), ["backlog", "wiki"])
    }

    private func section(_ id: String) throws -> SectionInfo {
        let object: [String: JSONValue] = [
            "id": .string(id), "title": .string(id), "icon": .string("square"), "order": .number(1),
            "scope": .string("workspace"), "plugin": .string(id),
        ]
        return try JSONDecoder().decode(SectionInfo.self, from: JSONEncoder().encode(JSONValue.object(object)))
    }
}
