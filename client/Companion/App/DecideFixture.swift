import Foundation

import CompanionKit

struct DecideFixture {
    static let slot = WorkspaceUI.decideSlot

    static var on: Bool { !names.isEmpty }

    static var delay: Double { FixtureFlags.double(forKey: "decideMoves") }

    private static var names: [String] {
        (FixtureFlags.string(forKey: "decide") ?? "").split(separator: ",").map(String.init)
    }

    static func section(_ section: JSONValue) -> JSONValue {
        guard on, section["id"]?.stringValue == AgentsPluginInfo.id, case .object(var fields) = section else { return section }
        fields["slots"] = .array((fields["slots"]?.arrayValue ?? []) + [.string(WorkspaceUI.decideLocal)])
        return .object(fields)
    }

    private var at = 0
    private var form: String?
    private var heard: String?
    private let trees: [String: JSONValue]

    init(_ trees: [String: JSONValue]) {
        self.trees = trees
    }

    var tree: JSONValue {
        let names = Self.names
        let left = names[at...].filter { $0 != "end" && $0 != "elsewhere" }.count
        return patched(trees[form ?? names[min(at, names.count - 1)]] ?? .null, left: left)
    }

    mutating func next() {
        form = nil
        at = min(at + 1, Self.names.count - 1)
    }

    mutating func answer(_ params: JSONValue) -> JSONValue? {
        let node = params["nodeId"]?.stringValue ?? ""
        let action = params["action"]?.stringValue ?? ""
        if action.hasPrefix("flow"), !Self.holds(node, tree) { return nil }
        switch action {
        case "open", "close":
            (at, form, heard) = (0, nil, nil)
        case "flowForm":
            let name = node.split(separator: "/", omittingEmptySubsequences: false).last.map(String.init) ?? ""
            form = name.isEmpty ? nil : name
        case "flowOpen":
            return .object(["open": .object(["session": .string("agt_0000000000000001")])])
        case DecisionAskDoc.action where !DecisionAskDoc.closes(op(of: params)):
            break
        case "flowItems", "flowRead", "flowReview", "flowDoc", "flowOther":
            break
        default:
            heard = ([action, node.split(separator: "/").last.map(String.init) ?? ""] + said(params["value"])).joined(separator: " ")
            next()
        }
        return .null
    }

    private static func holds(_ id: String, _ node: JSONValue) -> Bool {
        if node["id"]?.stringValue == id { return true }
        if let props = node["props"]?.objectValue, props.values.contains(where: { $0["id"]?.stringValue == id }) { return true }
        return node["children"]?.arrayValue?.contains { holds(id, $0) } == true
    }

    private func op(of params: JSONValue) -> String {
        guard let text = params["value"]?.stringValue, let event = try? JSONDecoder().decode(JSONValue.self, from: Data(text.utf8)) else { return "" }
        return event["op"]?.stringValue ?? ""
    }

    private func said(_ value: JSONValue?) -> [String] {
        switch value {
        case .string(let text): [text]
        case .array(let items): items.flatMap { said($0) }
        case .object(let fields): fields.sorted { $0.key < $1.key }.flatMap { said($0.value) }
        default: []
        }
    }

    private func patched(_ node: JSONValue, left: Int) -> JSONValue {
        guard case .object(var fields) = node else { return node }
        if fields["type"]?.stringValue == "decision", case .object(var props)? = fields["props"] {
            if props["count"] != nil { props["count"] = .string("\(left) request\(left == 1 ? "" : "s") left") }
            if FixtureFlags.bool(forKey: "decideEcho"), let heard { props["place"] = .string(heard) }
            fields["props"] = .object(props)
        }
        if let children = fields["children"]?.arrayValue { fields["children"] = .array(children.map { patched($0, left: left) }) }
        return .object(fields)
    }
}
