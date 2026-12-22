import Foundation
import XCTest

import ClubmateKit
import ClubmateProtocol

final class TranscriptItemsTests: XCTestCase {
    func testThePluginsGroupAndSummaryWinOverTheLocalRule() {
        let plugin: JSONValue = .object(["count": .number(2), "text": .string("2 actions: from the plugin"), "failed": .number(1)])
        let cards = [
            SDUINode(type: "toolCard", id: "s/t1", props: ["kind": .string("read"), "group": .string("s/t1/actions"), "groupSummary": plugin]),
            SDUINode(type: "toolCard", id: "s/t2", props: ["kind": .string("read"), "group": .string("s/t1/actions")]),
            SDUINode(type: "toolCard", id: "s/t3", props: ["kind": .string("read"), "group": .string("s/t3/actions")]),
        ]
        let items = SDUINode(type: "transcript", children: cards).transcriptItems()

        XCTAssertEqual(items.map(\.id), ["s/t1/actions", "s/t3"])
        guard case let .actions(_, run, _)? = items.first else { return XCTFail("no actions row") }
        let summary = ToolActionsSummary(run.map(\.node))
        XCTAssertEqual([summary.text, "\(summary.failed)"], ["2 actions: from the plugin", "1"])
    }

    func testAnAnchorInAFoldedGroupNamesTheGroupToOpen() {
        let cards = ["t1", "t2"].map { SDUINode(type: "toolCard", id: "s/" + $0, props: ["kind": .string("read")]) }
        let alone = SDUINode(type: "toolCard", id: "s/t3", props: ["kind": .string("read"), "standalone": .bool(true)])
        let transcript = SDUINode(type: "transcript", children: cards + [alone])
        var tools = ToolExpansionState()

        XCTAssertEqual(transcript.foldedGroup(holding: "s/t2", tools: tools), ["s/t1", "s/t2"])
        XCTAssertNil(transcript.foldedGroup(holding: "s/t3", tools: tools))
        tools.toggle(group: ["s/t1", "s/t2"])
        XCTAssertNil(transcript.foldedGroup(holding: "s/t2", tools: tools))
    }
}
