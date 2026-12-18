import XCTest

import ClubmateKit

@MainActor
final class TranscriptBlocksTests: XCTestCase {
    private func message(_ id: String, _ role: String, _ text: String, open: Bool = false) -> SDUINode {
        SDUINode(type: "message", id: id, props: ["role": .string(role), "text": .string(text), "open": .bool(open)])
    }

    private func tool(_ id: String, _ title: String, diff: String? = nil, file: Bool = false) -> SDUINode {
        var props: [String: JSONValue] = ["title": .string(title)]
        if let diff { props["body"] = .object(["format": .string("diff"), "text": .string(diff)]) }
        if file { props["actions"] = .array([.object(["action": .string("openLocation"), "label": .string("Open in nvim")])]) }
        return SDUINode(type: "toolCard", id: id, props: props)
    }

    private var transcript: SDUINode {
        SDUINode(type: "transcript", id: "s/transcript", children: [
            SDUINode(type: "button", id: "s/earlier", props: ["label": .string("Show 5 earlier")]),
            message("s/p", "user", "fix it"),
            message("s/t", "thought", "hmm", open: true),
            tool("s/r", "Read `a.go`"),
            tool("s/e", "Edit `a.go`", diff: "@@ -1 +1 @@\n-a\n+b\n", file: true),
            message("s/a", "agent", "Done."),
        ])
    }

    func testBlocksFollowTheFoldsAndEndWithTheDockedCard() {
        let card = SDUINode(type: "stack", children: [transcript, SDUINode(type: "permissionCard", id: "s/permission/1"), SDUINode(type: "composer")])
        let docked = TranscriptBlocks.docked(in: card)
        let closed = TranscriptBlocks.blocks(transcript, folds: TranscriptFolds(), docked: docked)
        XCTAssertEqual(closed.map(\.kind), [.earlier, .prompt, .thought, .actions, .answer, .card])
        XCTAssertEqual(closed[2].expanded, true)

        var tools = ToolExpansionState()
        tools.toggle(group: ["s/r", "s/e"])
        let open = TranscriptBlocks.blocks(transcript, folds: TranscriptFolds(tools: tools, thoughts: ["s/t": false]))
        XCTAssertEqual(open.map(\.id), ["s/earlier", "s/p", "s/t", "s/r/actions", "s/r", "s/e", "s/a"])
        XCTAssertEqual(open[2].expanded, false)
        XCTAssertEqual(open[5], TranscriptBlock(id: "s/e", kind: .action, folds: true, parent: "s/r/actions", file: true))
    }
}
