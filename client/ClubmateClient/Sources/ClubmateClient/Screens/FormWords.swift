import Foundation

import ClubmateProtocol

/// The texts of a form that follow what is ticked in it.
enum FormWords {
    static func tally(_ tally: JSONValue, _ field: (String) -> JSONValue?) -> String {
        let count = (tally["fields"]?.arrayValue ?? []).filter { $0.stringValue.flatMap(field)?.boolValue == true }.count
        guard count > 0 else { return tally["none"]?.stringValue ?? "" }
        return (tally["some"]?.stringValue ?? "").replacingOccurrences(of: "{0}", with: String(count))
    }

    static func folded(_ folds: JSONValue, over body: SDUINode?) -> JSONValue {
        var words: [String] = []
        func visit(_ node: SDUINode) {
            if node.type == "toggle", node.bool("value") == true, node.bool("disabled") != true { words.append(node.string("label") ?? "") }
            node.children.forEach(visit)
        }
        body.map(visit)
        guard !words.isEmpty, case .object(var out) = folds else { return folds }
        out["words"] = .string(words.joined(separator: " · "))
        return .object(out)
    }

    /// The changes as one list with an entry for each place, where the first of them stands.
    static func changes(in children: [SDUINode]) -> [SDUINode] {
        guard let at = children.firstIndex(where: isChange) else { return children }
        var places: [String] = []
        var lines: [String: [String]] = [:]
        var turns: [String: [String: [String]]] = [:]
        for child in children where isChange(child) {
            let change = child.props["change"], place = change?["place"]?.stringValue ?? ""
            if !places.contains(place) { places.append(place) }
            if let turn = change?["turn"]?.stringValue {
                turns[place, default: [:]][turn, default: []].append(change?["right"]?.stringValue ?? "")
            } else {
                lines[place, default: []].append(child.string("text") ?? "")
            }
        }
        var list = [text("title", "Permission changes", "strong")]
        for place in places {
            let turned = ["on", "off"].compactMap { turn in turns[place]?[turn].map { "Turn \(turn) \($0.joined(separator: ", "))." } }
            let rows = ((lines[place] ?? []) + turned).enumerated().map { text("\(place)/\($0)", $1, "muted") }
            list.append(divider(place))
            list.append(stack(place, gap: 4, [text("\(place)/place", place, "strong")] + rows))
        }
        return Array(children[..<at]) + [divider("top"), stack("list", gap: 8, list)] + children[at...].filter { !isChange($0) }
    }

    private static func isChange(_ node: SDUINode) -> Bool { node.type == "text" && node.props["change"] != nil }

    private static func stack(_ id: String, gap: Double, _ children: [SDUINode]) -> SDUINode {
        SDUINode(type: "stack", id: "changes/\(id)", props: ["direction": .string("vertical"), "gap": .number(gap)], children: children)
    }

    private static func divider(_ id: String) -> SDUINode { SDUINode(type: "divider", id: "changes/\(id)/rule", props: [:], children: []) }

    private static func text(_ id: String, _ text: String, _ style: String) -> SDUINode {
        SDUINode(type: "text", id: "changes/\(id)", props: ["text": .string(text), "style": .string(style)], children: [])
    }
}
