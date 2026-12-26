import ClubmateProtocol

enum RowRules {
    static func tagged(_ props: inout [String: JSONValue]) {
        guard let tag = props["tag"]?.stringValue, !tag.isEmpty, let items = props["items"]?.arrayValue else { return }
        props["items"] = .array(items.compactMap { item in
            guard case .object(var fields) = item, fields["fixed"]?.boolValue != true else { return item }
            guard fields["hasChildren"]?.boolValue == true else { return has(item, tag) ? item : nil }
            let rows = (fields["children"]?.arrayValue ?? []).filter { has($0, tag) }
            guard !rows.isEmpty else { return nil }
            fields["children"] = .array(rows)
            if fields["detail"] != nil { fields["detail"] = .string(String(rows.count)) }
            return .object(fields)
        })
    }

    private static func has(_ row: JSONValue, _ tag: String) -> Bool {
        row["tags"]?.arrayValue?.contains(.string(tag)) == true
    }

    static func tab(_ id: String, in node: ScreenNode) -> [String: JSONValue]? {
        guard node.type == "tabs" else { return nil }
        return node.props["items"]?.arrayValue?.first { $0["id"]?.stringValue == id }?.objectValue
    }

    static func entry(_ press: ScreenPress, of row: JSONValue?, on node: ScreenNode) -> JSONValue? {
        if node.type == "header" { return find(press.action, in: node.props["menu"]?.arrayValue ?? []) }
        guard let row, node.type == "tree" else { return nil }
        return find(press.action, in: row["menu"]?.arrayValue ?? []) ?? find(press.action, in: node.props["rowMenu"]?.arrayValue ?? [])
    }

    /// The thing that a menu entry acts on: the row of a list, or the page of a header.
    static func subject(_ row: JSONValue?, on node: ScreenNode) -> JSONValue {
        row ?? .object(["label": node.props["number"] ?? node.props["title"] ?? .null])
    }

    private static func find(_ action: String, in entries: [JSONValue]) -> JSONValue? {
        for entry in entries {
            if case .object(var found)? = find(action, in: entry["children"]?.arrayValue ?? []) {
                found["label"] = .string("\(entry["label"]?.stringValue ?? "") → \(found["label"]?.stringValue ?? "")")
                return .object(found)
            }
            if entry["action"]?.stringValue == action { return entry }
        }
        return nil
    }

    static func event(_ entry: JSONValue, over declared: JSONValue?, of row: JSONValue) -> JSONValue {
        var event = declared.flatMap(ActionPlan.event(in:))?.objectValue ?? ["do": .string("event")]
        event["action"] = entry["action"]
        if let offline = entry["offline"] { event["offline"] = offline }
        event["change"] = entry["change"]
        // The title of the list or the page names an edit; another entry has its own name.
        if event["title"] == nil || event["change"] == nil { event["title"] = .string([entry["label"], row["label"]].compactMap { $0?.stringValue }.joined(separator: " · ")) }
        if event["target"] == nil { event["target"] = row["activity"] ?? row["label"] }
        if let seen = row["seen"] {
            var value = event["value"]?.objectValue ?? [:]
            value["seen"] = seen
            event["value"] = .object(value)
        }
        return .object(event)
    }
}
