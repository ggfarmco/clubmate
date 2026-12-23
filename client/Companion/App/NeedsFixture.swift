import Foundation

import CompanionKit

struct NeedsFixture {
    static let sidebar = FactoryPluginInfo.id + ".sidebar"
    static let main = FactoryPluginInfo.id + ".main"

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

    private let home: JSONValue
    private let pages: [String: JSONValue]
    private let needs: [Need]
    private var left: Set<String> = []
    private var selected = "needs"
    private var form: String?

    init(_ data: JSONValue) {
        home = data["home"] ?? .null
        pages = Dictionary((data["pages"]?.arrayValue ?? []).compactMap { page in page["page"]?.stringValue.map { ($0, page["tree"] ?? .null) } }, uniquingKeysWith: { first, _ in first })
        needs = (data["needs"]?.arrayValue ?? []).enumerated().filter { Self.picks.contains(String($0.offset + 1)) }.map { _, need in
            func text(_ key: String) -> String { need[key]?.stringValue ?? "" }
            return Need(id: text("id"), title: text("title"), page: text("page"), question: text("question"), gate: text("kind") == "gate", key: "card/" + (text("waits").isEmpty ? text("id") : text("waits")))
        }
    }

    private var open: [Need] { needs.filter { !left.contains($0.id) } }

    static func ago(_ index: Int) -> TimeInterval { [5 * 3_600, 2 * 3_600, 40 * 60, 60][index % 4] }

    func rows(_ stamp: (TimeInterval) -> JSONValue) -> [JSONValue] {
        needs.enumerated().filter { !left.contains($0.element.id) }.map { index, need in
            var row: [String: JSONValue] = [
                "id": .string(need.id), "kind": .string("card"), "title": .string(need.title), "status": .string("waiting"), "home": .string(FactoryPluginInfo.id), "label": .string("Dev"),
                "needsYou": .bool(true), "needsYouSince": stamp(Self.ago(index)), "pending": .array([]),
                "target": .object(["section": .string(FactoryPluginInfo.id), "page": .string(need.page)]), "needsKey": .string(need.key), "needWords": .string(need.question),
            ]
            if need.gate { row["needTitleFirst"] = .bool(true) }
            if need.gate, FixtureFlags.bool(forKey: "needsDeadline") { row["needDeadline"] = .object(["at": stamp(-1_800), "by": .string("Fable")]) }
            return .object(row)
        }
    }

    var homeTree: JSONValue {
        guard case .object(var tree) = home, case .object(var props) = tree["props"] ?? .null else { return home }
        let pages = Set(open.map(\.page))
        let all = Set(needs.map(\.page))
        func kept(_ item: JSONValue) -> Bool {
            guard let id = item["id"]?.stringValue else { return false }
            if id == "phone/needs" { return !open.isEmpty }
            return id.hasPrefix("gate:") || id.hasPrefix("card:") ? pages.contains(id) && all.contains(id) : true
        }
        func counted(_ item: JSONValue) -> JSONValue {
            guard item["id"] == .string("phone/needs"), case .object(var fields) = item else { return item }
            fields["detail"] = .string(String(open.count))
            return .object(fields)
        }
        props["items"] = .array((props["items"]?.arrayValue ?? []).filter(kept))
        props["phoneItems"] = .array((props["phoneItems"]?.arrayValue ?? []).filter { kept($0) && ($0["id"] != .string("needs") || open.count > 3) }.map(counted))
        props["selected"] = .string(selected)
        tree["props"] = .object(props)
        return .object(tree)
    }

    var mainTree: JSONValue {
        if let index = needs.firstIndex(where: { $0.page == selected }), needs[index].gate {
            return Self.dated(tree, Date(timeIntervalSinceNow: -Self.ago(index)))
        }
        return tree
    }

    private static func dated(_ tree: JSONValue, _ date: Date) -> JSONValue {
        guard case .object(var root) = tree, case .object(var props) = root["props"] ?? .null, case .object(var newer) = props["newer"] ?? .null, case .object(var fields) = newer["props"] ?? .null, fields["since"] != nil else { return tree }
        fields["since"] = .string(ISO8601DateFormatter().string(from: date))
        newer["props"] = .object(fields)
        props["newer"] = .object(newer)
        root["props"] = .object(props)
        return .object(root)
    }

    private var tree: JSONValue {
        if let need = needs.first(where: { $0.page == selected }), left.contains(need.id), let tree = pages[selected + "#left"] { return tree }
        return form.flatMap { pages[selected + "#" + $0] } ?? pages[selected] ?? .object(["type": .string("empty"), "props": .object(["text": .string("Page " + selected)])])
    }

    mutating func select(_ page: String) {
        selected = page
        form = nil
    }

    mutating func act(_ params: JSONValue) -> JSONValue? {
        let node = params["nodeId"]?.stringValue ?? ""
        switch params["action"]?.stringValue {
        case "askOpen": form = "ask"
        case "backOpen": form = "back"
        case "closeForm": form = nil
        case "approve": return decided(node, "Approved")
        case "ask": form = nil
        case "gateCard": return .object(["open": .object(["page": .string("card:" + (needs.first { $0.page == selected }?.id ?? ""))])])
        case "revise": return decided(node, "Sent for a new round")
        case "sendBack": return decided(node, "Sent back to Analyst")
        case "open": return params["value"]?.stringValue.map { .object(["open": .object(["page": .string($0)])]) }
        default: break
        }
        return nil
    }

    private mutating func decided(_ node: String, _ word: String) -> JSONValue? {
        guard let need = open.first(where: { node.hasPrefix($0.page) }) else { return nil }
        left.insert(need.id)
        form = nil
        return .object(["answered": .object(["key": .string(need.key), "word": .string(word)])])
    }
}
