import Foundation

import ClubmateKit

struct ListDressing: Equatable {
    static let more = "more:group:"
    static let page = 100
    private static let paged = "group:"

    var picked: String?
    var shown: [String: Int] = [:]

    func dress(_ tree: SDUINode) -> SDUINode {
        var node = tree
        switch node.type {
        case "tree": dressTree(&node)
        case "list": if let picked { node.props["selected"] = .string(picked) }
        default: node.children = node.children.map(dress)
        }
        return node
    }

    private func dressTree(_ node: inout SDUINode) {
        let items = node.props["items"]?.arrayValue ?? []
        if let picked {
            node.props["selected"] = .string(picked)
            if let folded = Self.folded(over: picked, in: items) { node.props["selectedIn"] = .string(folded) }
        }
        node.props["items"] = .array(items.map(heading))
    }

    private func heading(_ item: JSONValue) -> JSONValue {
        guard case .object(var group) = item, let id = group["id"]?.stringValue, id.hasPrefix(Self.paged) else { return item }
        group["action"] = .bool(true)
        group["children"] = group["children"]?.arrayValue.map { rows in .array(cut(rows.map(plain), of: id)) }
        return .object(group)
    }

    private func plain(_ item: JSONValue) -> JSONValue {
        guard case .object(var row) = item else { return item }
        row["icon"] = nil
        return .object(row)
    }

    private func cut(_ rows: [JSONValue], of id: String) -> [JSONValue] {
        let limit = shown[id] ?? Self.page
        guard rows.count > limit else { return rows }
        var kept = Array(rows.prefix(limit))
        if let picked, let row = rows[limit...].first(where: { $0["id"]?.stringValue == picked }) { kept.append(row) }
        let left = rows.count - kept.count
        guard left > 0 else { return kept }
        let label = left > Self.page ? "Show \(Self.page) more · \(left) left" : "Show \(left) more"
        kept.append(.object(["id": .string("more:" + id), "label": .string(label), "faint": .bool(true), "action": .bool(true)]))
        return kept
    }

    private static func folded(over id: String, in items: [JSONValue]) -> String? {
        for item in items {
            guard let rows = item["children"]?.arrayValue, let group = item["id"]?.stringValue else { continue }
            if item["expanded"]?.boolValue == true {
                if let found = folded(over: id, in: rows) { return found }
            } else if holds(id, in: rows) {
                return group
            }
        }
        return nil
    }

    private static func holds(_ id: String, in items: [JSONValue]) -> Bool {
        items.contains { ($0["id"]?.stringValue == id && $0["pinned"]?.boolValue != true) || holds(id, in: $0["children"]?.arrayValue ?? []) }
    }
}
