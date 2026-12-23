import Foundation

import CompanionKit

enum CaptureFixture {
    static var on: Bool { FixtureFlags.bool(forKey: "captureFixture") }

    static let commands = [CaptureAsk.look, CaptureAsk.propose, "factory.idea"]

    static func owns(_ command: String) -> Bool {
        on && commands.contains(command)
    }

    static func reply(_ command: String, _ args: JSONValue) -> JSONValue {
        switch command {
        case CaptureAsk.look: look
        case CaptureAsk.propose: propose(args)
        default: .object(["id": .string(FactoryFixture.entry), "number": .number(25), "title": args["text"] ?? .null])
        }
    }

    private static var look: JSONValue {
        .object(["rows": .array(card + [
            .object(["kind": .string("task"), "label": .string("Add to backlog"), "icon": .string("checklist"), "words": .string("Waits in Todo")]),
            .object(["kind": .string("session"), "label": .string("Start agent"), "icon": .string("play.fill"), "words": .string("Claude in main · starts now")]),
        ]), "silent": .array([])])
    }

    private static var card: [JSONValue] {
        let titles = Array(["Checkout", "Marketing site", "Release train"].prefix(FixtureFlags.object(forKey: "captureBoards") == nil ? 1 : FixtureFlags.integer(forKey: "captureBoards")))
        guard !titles.isEmpty else { return [] }
        let boards = titles.enumerated().map { index, title in
            JSONValue.object(["id": .string("fb_\(index + 1)"), "title": .string(title), "before": .string(index == 1 ? "on" : "Analyst on"), "after": .string(index == 1 ? "· waits for you" : "· starts now")])
        }
        return [.object(["kind": .string("card"), "label": .string("Send to board"), "icon": .string("rectangle.split.3x1"), "board": .string("fb_1"), "boards": .array(boards)])]
    }

    private static func propose(_ args: JSONValue) -> JSONValue {
        let kinds = args["kinds"]?.arrayValue?.compactMap(\.stringValue) ?? []
        let asks = args["text"]?.stringValue?.contains("?") == true
        let kind = asks ? "session" : kinds.contains("card") ? "card" : "task"
        return .object(["kind": .string(kind)])
    }
}
