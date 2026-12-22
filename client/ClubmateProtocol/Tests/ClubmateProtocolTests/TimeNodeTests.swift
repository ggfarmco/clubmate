import CoreGraphics
import Foundation
import XCTest

import ClubmateProtocol

final class TimeNodeTests: XCTestCase {
    private func node(_ id: String, of fixture: String = "sdui-times") throws -> SDUINode {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("StoreContract/Fixtures/\(fixture).json")
        let root = try JSONDecoder().decode(SDUINode.self, from: Data(contentsOf: url))
        return try XCTUnwrap((root.children + root.children.flatMap(\.children)).first { $0.id == id }).newest
    }

    private func paths(_ cards: [String]) throws -> SDUICardPaths {
        let steps = (0..<4).map { #"{"id":"s\#($0)","label":"Step \#($0)"}"# }.joined(separator: ",")
        let json = #"{"type":"cardpaths","id":"p","props":{"title":"History","steps":[\#(steps)],"ticks":[{"at":0,"label":"22:34","main":true},{"at":0.13,"label":"23:00"},{"at":0.15,"label":"23:07","main":true},{"at":0.5,"label":"02:00"},{"at":1,"label":"18:04","main":true}],"cuts":[{"from":0.5,"to":0.8,"value":"8 h"}],"cards":[\#(cards.joined(separator: ","))]}}"#
        return try JSONDecoder().decode(SDUINode.self, from: Data(json.utf8)).cardPaths()
    }

    func testTheTimeNodesCarryTheWordsOfThePlugin() throws {
        let bar = try node("time")
        XCTAssertEqual(bar.type, "timebar")
        XCTAssertEqual(bar.timeSegments().map(\.shape), [.waited, .work])
        XCTAssertEqual(bar.timeRows().map(\.value), ["26 min", "46 min"])

        let route = try node("route")
        let dev = try XCTUnwrap(route.routeSteps().first { $0.id == "dev" })
        XCTAssertEqual([dev.time, dev.count, dev.visits.first?.split], ["1 h 24 min", "2 visits", "53 min work · 20 min waited for the limit"])
        XCTAssertEqual(route.routeSteps().first { $0.id == "qa" }?.parts.map(\.label), ["Since 12:25", "Work"])
        XCTAssertEqual(route.routeRows { _ in false }.map(\.id), ["analyst", "route/fold/designer", "dev", "qa", "merge"])
        XCTAssertEqual(route.routeRows { _ in true }.map(\.id), ["analyst", "route/fold/designer", "designer", "plan", "dev", "qa", "merge"])

        let card = try XCTUnwrap(node("paths").cardPaths().cards.first)
        XCTAssertEqual(card.visits.first?.detail, "12:10–18:04 · 5 h 54 min")
        XCTAssertEqual(card.end?.row, 1)
    }

    func testTheSpendReadsWithTheTimeItBelongsTo() throws {
        let bar = try node("spend", of: "sdui-spend")
        XCTAssertEqual(bar.timeRows().map { [$0.value, $0.amount] }, [["3%", "$3.0"]])
        XCTAssertEqual(bar.timeFoot()?.words, "Includes repeat visits · $11.7 · 14%")

        let route = try node("route", of: "sdui-spend")
        XCTAssertEqual(route.routeColumns()?.heads, ["Time", "API ($)", "Share"])
        XCTAssertEqual(route.routeSteps().map(\.spend), ["42.6", "5.3", "8.6"])
        XCTAssertEqual(route.routeSteps().last?.spoken, "Retro, $8.6, 10%, 1 run, After Done · excluded from time")

        let paths = try node("paths", of: "sdui-spend").cardPaths()
        XCTAssertEqual(paths.period?.label, "Last 30 days")
        XCTAssertEqual(paths.table?.lines.map(\.kind), [.card, .total, .open, .note])
        XCTAssertEqual(paths.side(of: nil)?.row(1)?.count, "1 run")
        XCTAssertEqual(paths.side(of: SDUIPathPick(card: "fc_2", visit: 0))?.title, "Share of #2")
        XCTAssertEqual(paths.cards.first?.visits.first?.detail, "23:52–01:14 · 1 h 22 min · $33.8 · 40%")
    }

    func testTheAgentTimesCarryThePreviousPeriodAndTheLinks() throws {
        let time = try node("time", of: "sdui-agent-times")
        XCTAssertEqual(time.timeRows().map(\.was), ["was 61%", "was 0%"])
        XCTAssertFalse(time.timeValues)
        let tokens = try node("tokens", of: "sdui-agent-times")
        XCTAssertTrue(tokens.timeValues)
        XCTAssertEqual(tokens.timeHeads(), ["Last 7 days", "Previous 7 days"])

        let tools = try node("tools", of: "sdui-agent-times")
        XCTAssertTrue(tools.tableColumnLayout)
        XCTAssertEqual(tools.columns().map(\.under), [nil, nil, "total", nil])
        let row = try XCTUnwrap(tools.tableRows().first)
        XCTAssertEqual(row.cells.map(\.textLink), [false, false, false, true])
        XCTAssertEqual(row.before?.cells.map(\.text), ["Previous 7 days", "≈ 19 h", "41 s"])
        XCTAssertEqual(row.before?.cell(3), .empty)

        let step = try XCTUnwrap(node("route", of: "sdui-agent-times").routeSteps().first)
        XCTAssertEqual([step.times, step.visits.first?.times], ["times:agt_1", "times:agt_1"])
    }

    func testAColumnUnderAnotherNamesItsValue() {
        let calls = SDUIColumn(id: "calls", title: "Calls", align: .right, width: 60, under: "tool")
        XCTAssertEqual(calls.underText("1 668", first: true), "1 668 calls")
        XCTAssertEqual(calls.underText("1", first: true), "1 call")
        XCTAssertEqual(calls.underText("1 234 · 56 timed", first: true), "1 234 calls · 56 timed")
        XCTAssertEqual(SDUIColumn(id: "median", title: "Median", align: .right, width: 60, under: "total").underText("13 s", first: false), "Median 13 s")
        XCTAssertEqual(calls.underText("", first: true), "")
    }

    func testATreeWithoutTheAgentTimeFieldsReadsAsBefore() throws {
        XCTAssertEqual(try node("spend", of: "sdui-spend").timeRows().map(\.was), [nil])
        XCTAssertFalse(try XCTUnwrap(node("route").routeSteps().first).links)
        let json = #"{"type":"table","id":"t","props":{"columns":[{"id":"a","title":"A"}],"rows":[{"id":"1","cells":[{"text":"x","action":"go","label":"Open"}]}]}}"#
        let table = try JSONDecoder().decode(SDUINode.self, from: Data(json.utf8))
        XCTAssertFalse(table.tableColumnLayout)
        XCTAssertNil(table.tableRows().first?.before)
        XCTAssertEqual(table.tableRows().first?.cells.first?.textLink, false)
    }

    func testAShapeOrStateOfANewerPluginStillDraws() throws {
        let json = #"{"type":"timebar","id":"t","props":{"segments":[{"from":0,"to":1,"shape":"nap"}],"steps":[{"id":"a","label":"A","state":"paused"}]}}"#
        let node = try JSONDecoder().decode(SDUINode.self, from: Data(json.utf8))
        XCTAssertEqual(node.timeSegments().map(\.shape), [.unknown])
        XCTAssertEqual(node.routeSteps().map(\.state), [.ahead])
    }

    func testAPickFindsTheNearestVisitOfTheRow() throws {
        let paths = try paths([
            #"{"id":"a","tag":"T1","visits":[{"row":0,"from":0,"to":0.2},{"row":2,"from":0.2,"to":0.3},{"row":0,"from":0.3,"to":0.4}]}"#,
            #"{"id":"b","tag":"T2","visits":[{"row":0,"from":0.6,"to":0.8},{"row":3,"from":0.8,"to":1}]}"#,
        ])
        let plot = SDUIPathPlot(paths: paths, width: 1000, rowHeight: 24, k: 1)

        XCTAssertEqual(plot.pick(at: CGPoint(x: 330, y: 12)), SDUIPathPick(card: "a", visit: 2))
        XCTAssertEqual(plot.pick(at: CGPoint(x: 560, y: 12)), SDUIPathPick(card: "b", visit: 0))
        XCTAssertNil(plot.pick(at: CGPoint(x: 560, y: 12), reach: 12))
        XCTAssertNil(plot.pick(at: CGPoint(x: 330, y: 36)))

        let first = paths.moved(nil, visits: 1)
        XCTAssertEqual(first, SDUIPathPick(card: "a", visit: 0))
        XCTAssertEqual(paths.moved(first, rows: 1), SDUIPathPick(card: "a", visit: 1))
        XCTAssertEqual(paths.moved(SDUIPathPick(card: "a", visit: 1), rows: 1), SDUIPathPick(card: "b", visit: 1))
        XCTAssertEqual(paths.moved(SDUIPathPick(card: "a", visit: 2), visits: 1), SDUIPathPick(card: "a", visit: 2))
        XCTAssertEqual(paths.picked(card: "b", row: 2), SDUIPathPick(card: "b", visit: 0))
    }

    func testTheEndsAndTheCutEdgesKeepTheirTicksBeforeTheHours() throws {
        let plot = SDUIPathPlot(paths: try paths([]), width: 400, rowHeight: 24, k: 1)

        let labels = plot.tickLabels(gap: 4) { _ in 30 }

        XCTAssertEqual(labels.sorted { $0.x < $1.x }.map(\.text), ["22:34", "23:07", "02:00", "//", "18:04"])
        XCTAssertEqual(labels.first { $0.text == "18:04" }?.x, 370)
        XCTAssertEqual(labels.first { $0.text == "02:00" }?.x, 170)
    }
}
