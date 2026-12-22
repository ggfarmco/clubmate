import Foundation
import XCTest

import ClubmateProtocol

final class SDUITests: XCTestCase {

    func testTableDecodes() throws {
        let json = """
        {"type": "table", "id": "procs", "props": {
          "columns": [{"id": "name", "title": "Name", "truncate": "middle"}, {"id": "cpu", "title": "CPU", "align": "right", "width": 60, "priority": 2}],
          "rows": [{"id": "42", "depth": 1, "hasChildren": true, "expanded": true, "muted": true, "cells": [
            {"text": "nvim", "spark": {"values": [1, 3], "max": 4}},
            {"text": "35%", "bar": 0.35, "tone": "warn", "since": 1730000000, "action": "showLog", "label": "Show log"}
          ]}],
          "sort": {"column": "cpu", "desc": true},
          "selected": "42"
        }}
        """
        let table = try JSONDecoder().decode(SDUINode.self, from: Data(json.utf8))

        XCTAssertEqual(table.columns(), [
            SDUIColumn(id: "name", title: "Name", align: .left, width: nil, truncate: .middle),
            SDUIColumn(id: "cpu", title: "CPU", align: .right, width: 60, priority: 2),
        ])
        XCTAssertEqual(table.tableRows(), [
            SDUITableRow(id: "42", depth: 1, hasChildren: true, expanded: true, muted: true, cells: [
                SDUICell(text: "nvim", bar: nil, tone: nil, spark: SDUISpark(values: [1, 3], max: 4)),
                SDUICell(text: "35%", bar: 0.35, tone: "warn", spark: nil, since: Date(timeIntervalSince1970: 1_730_000_000), link: .init(action: "showLog", label: "Show log")),
            ]),
        ])
        XCTAssertEqual(SDUICell.elapsed(since: Date(timeIntervalSince1970: 0), now: Date(timeIntervalSince1970: 36 * 3600 + 5 * 60 + 7.9)), "36:05:07")
        XCTAssertEqual(SDUICell.elapsed(since: Date(timeIntervalSince1970: -1e300), now: Date(timeIntervalSince1970: 0)), "2777777:46:40")
        XCTAssertEqual(table.tableSort(), SDUISort(column: "cpu", desc: true))
        XCTAssertEqual(table.string("selected"), "42")
    }

    func testTreeTapOpensAPageRowAndFoldsAPlainFolder() throws {
        func item(_ json: String) throws -> SDUITreeItem {
            try XCTUnwrap(SDUITreeItem(JSONDecoder().decode(JSONValue.self, from: Data(json.utf8))))
        }

        XCTAssertEqual(try item(#"{"id": "dir:a/g", "label": "G", "mirrorOf": "a/g/index.md", "hasChildren": true}"#).tap, .open("a/g/index.md", unfold: true))
        XCTAssertEqual(try item(#"{"id": "dir:a/g", "label": "G", "mirrorOf": "a/g/index.md", "hasChildren": true, "expanded": true}"#).tap, .open("a/g/index.md", unfold: false))
        XCTAssertEqual(try item(#"{"id": "dir:a/p", "label": "p", "action": true, "hasChildren": true, "expanded": true}"#).tap, .fold(expand: false))
        XCTAssertEqual(try item(#"{"id": "new:a/x.md", "label": "X", "mirrorOf": "a/x.md"}"#).tap, .select("a/x.md"))
        XCTAssertEqual(try item(#"{"id": "gate-repo:/r", "label": "r", "hasChildren": true, "expanded": true}"#).tap, .select("gate-repo:/r"))
        XCTAssertEqual(try item(#"{"id": "agt_p", "label": "P", "open": "session", "keepFolded": true, "hasChildren": true}"#).tap, .open("agt_p", unfold: false))
        XCTAssertEqual(try item(#"{"id": "wt:/r", "label": "r", "icon": "arrow.triangle.branch", "action": true, "hasChildren": true, "expanded": true, "fixed": true}"#).tap, SDUITreeTap.none)
    }

    func testHeaderKeepsTheWaysApartFromTheEnd() throws {
        let node = try JSONDecoder().decode(SDUINode.self, from: Data(#"""
        {"type": "header", "props": {"title": "T", "state": {"place": "Discussion", "text": "Claude · asks you", "tone": "warning"}}, "children": [
          {"type": "button", "id": "start", "props": {"label": "Start"}},
          {"type": "button", "id": "done", "props": {"label": "Done", "side": "end"}},
          {"type": "button", "id": "delete", "props": {"label": "Delete", "overflow": true}}]}
        """#.utf8))
        XCTAssertEqual(node.headerWays.map(\.id), ["start"])
        XCTAssertEqual(node.headerEnd.map(\.id), ["done"])
        XCTAssertEqual(node.headerState?.place, "Discussion")
        XCTAssertEqual(node.headerState?.tone, "warning")
        XCTAssertNil(SDUIHeaderState(.object(["text": .string("no place")])))
    }
}
