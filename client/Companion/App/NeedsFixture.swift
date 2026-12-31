import Foundation

import CompanionKit

struct NeedsFixture {

    static var picks: [String] {
        (FixtureFlags.string(forKey: "needs") ?? "").split(separator: ",").map(String.init)
    }

    static var on: Bool { FixtureFlags.string(forKey: "needs") != nil }

    private struct Need {
        let id: String
        let title: String
        let page: String
        let question: String
        let gate: Bool
        let key: String
    }

    private let needs: [Need]

    init(_ data: JSONValue) {
        needs = (data["needs"]?.arrayValue ?? []).enumerated().filter { Self.picks.contains(String($0.offset + 1)) }.map { _, need in
            func text(_ key: String) -> String { need[key]?.stringValue ?? "" }
            return Need(id: text("id"), title: text("title"), page: text("page"), question: text("question"), gate: text("kind") == "gate", key: "card/" + (text("waits").isEmpty ? text("id") : text("waits")))
        }
    }


    static func ago(_ index: Int) -> TimeInterval { [5 * 3_600, 2 * 3_600, 40 * 60, 60][index % 4] }

    func rows(_ stamp: (TimeInterval) -> JSONValue) -> [JSONValue] {
        needs.enumerated().map { index, need in
            var row: [String: JSONValue] = [
                "id": .string(need.id), "kind": .string("card"), "title": .string(need.title), "status": .string("waiting"), "home": .string(FactoryPluginInfo.id), "label": .string("Dev"),
                "needsYou": .bool(true), "needsYouSince": stamp(Self.ago(index)), "pending": .array([]),
                "target": .object(["section": .string(FactoryPluginInfo.id), "page": .string(need.page)]), "needsKey": .string(need.key), "needWords": .string(need.question),
            ]
            if need.gate { row["needTitleFirst"] = .bool(true) }
            if need.gate, FixtureFlags.bool(forKey: "needsDeadline") { row["needDeadline"] = .object(["at": stamp(-1_800), "by": .string("Fable")]) }
            var card: [String: JSONValue] = ["question": .string(need.question), "icon": .string(need.gate ? "checkmark.seal" : "questionmark.bubble"), "since": stamp(Self.ago(index))]
            card["deadline"] = row["needDeadline"]
            row["needCard"] = .object(card)
            return .object(row)
        }
    }
}
