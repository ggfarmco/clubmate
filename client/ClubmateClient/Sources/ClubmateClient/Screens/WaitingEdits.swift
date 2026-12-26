import ClubmateProtocol

/// What the actions that wait make of the things on a screen, by the id of the thing. Every client shows it the same way.
struct WaitingEdits: Equatable {
    enum Mark: String {
        case queued, sending
    }

    private static let between = " · "

    var changes: [String: [ActionChange]] = [:]
    var marks: [String: Mark] = [:]

    var objects: Set<String> { Set(changes.keys).union(marks.keys) }

    /// An edit made over another value than the present one does not hide it.
    static func fold(_ changes: [ActionChange], over values: [String: JSONValue] = [:], now: (String) -> JSONValue?) -> [String: JSONValue] {
        changes.reduce(into: values) { out, change in
            if out[change.field] ?? now(change.field) == change.base { out[change.field] = change.mine }
        }
    }

    static func fields(of thing: JSONValue?) -> [String: JSONValue] { thing?["fields"]?.objectValue ?? [:] }

    /// The thing that a page or a form of it is about.
    static func object(of node: ScreenNode) -> String? {
        let on = (node.form ?? node).fields["on"]
        return (on?["submit"] ?? on?["menu"]).flatMap(ActionPlan.event(in:))?["target"]?.stringValue
    }

    func shows(_ object: String, on node: ScreenNode) -> Bool {
        switch node.type {
        case "tree": node.props["items"]?.arrayValue?.contains { Self.has(object, $0) } == true
        case "header": Self.object(of: node) == object
        default: false
        }
    }

    private static func has(_ object: String, _ row: JSONValue) -> Bool {
        row["activity"]?.stringValue == object || row["children"]?.arrayValue?.contains { has(object, $0) } == true
    }

    func lay(on node: ScreenNode, _ props: inout [String: JSONValue]) {
        guard !objects.isEmpty else { return }
        switch node.type {
        case "tree": props["items"] = .array((props["items"]?.arrayValue ?? []).map { row($0, props) })
        case "header": header(node, &props)
        default: break
        }
    }

    // MARK: rows

    private func row(_ value: JSONValue, _ tree: [String: JSONValue]) -> JSONValue {
        guard case .object(var row) = value else { return value }
        if let inner = row["children"]?.arrayValue { row["children"] = .array(inner.map { self.row($0, tree) }) }
        guard let object = row["activity"]?.stringValue else { return .object(row) }
        if let changes = changes[object], let field = tree["labelField"]?.stringValue {
            let old = Self.fields(of: value), new = Self.fold(changes, over: old) { $0 == field ? row["label"] : nil }
            for (field, mine) in new.sorted(by: { $0.key < $1.key }) where old[field] != nil && old[field] != mine {
                let looks = tree["looks"]?[field]
                look(looks?[old[field]?.stringValue ?? ""], looks?[mine.stringValue ?? ""], &row)
                row["menuOff"] = .array(Self.off(row["menuOff"]?.arrayValue ?? [], field, mine, in: tree["rowMenu"]?.arrayValue ?? []))
            }
            if !old.isEmpty { row["fields"] = .object(old.merging(new.filter { old[$0.key] != nil }) { $1 }) }
            if let label = new[field] { row["label"] = label }
        }
        if marks[object] == .queued {
            for name in ["detail", "touchDetail"] where name == "detail" || row[name] != nil {
                row[name] = .string([OutboxWords.title, row[name]?.stringValue ?? ""].filter { !$0.isEmpty }.joined(separator: Self.between))
            }
        }
        return .object(row)
    }

    private func look(_ old: JSONValue?, _ new: JSONValue?, _ row: inout [String: JSONValue]) {
        if let icon = new?["icon"] { (row["icon"], row["tone"]) = (icon, new?["tone"]) }
        var words = (row["detail"]?.stringValue ?? "").components(separatedBy: Self.between)
        let number = words.first ?? ""
        Self.swap(old?["word"]?.stringValue, new?["word"]?.stringValue, in: &words, at: 1)
        row["detail"] = .string(words.joined(separator: Self.between))
        guard var touch = row["touchDetail"]?.stringValue?.components(separatedBy: Self.between) else { return }
        Self.swap(old?["touch"]?.stringValue, new?["touch"]?.stringValue, in: &touch, at: touch.firstIndex(of: number) ?? 0)
        row["touchDetail"] = .string(touch.joined(separator: Self.between))
    }

    private static func swap(_ old: String?, _ new: String?, in words: inout [String], at place: Int) {
        if let old, let index = words.firstIndex(of: old) {
            words.remove(at: index)
            if let new { words.insert(new, at: index) }
        } else if let new {
            words.insert(new, at: min(place, words.count))
        }
    }

    /// The menu leaves out the value that the row has now.
    private static func off(_ off: [JSONValue], _ field: String, _ value: JSONValue, in menu: [JSONValue]) -> [JSONValue] {
        let picks = menu.flatMap { $0["children"]?.arrayValue ?? [] }.filter { $0["change"]?["field"]?.stringValue == field }
        let actions = picks.compactMap { $0["action"] }
        return off.filter { !actions.contains($0) } + picks.filter { $0["change"]?["value"] == value }.compactMap { $0["action"] }
    }

    // MARK: page

    private func header(_ node: ScreenNode, _ props: inout [String: JSONValue]) {
        guard let object = Self.object(of: node), case .object(var state)? = props["state"], let field = state["field"]?.stringValue else { return }
        let old = Self.fields(of: .object(node.props)), new = Self.fields(of: .object(props))
        let isNew = old[field] != new[field]
        if isNew, let place = state["places"]?[new[field]?.stringValue ?? ""] { (state["place"], state["tone"]) = (place, nil) }
        if isNew || state["idle"]?.boolValue == true, let mark = marks[object] { state["text"] = .string(mark.rawValue) }
        props["state"] = .object(state)
        props["menu"] = props["menu"].map { menu in
            .array((menu.arrayValue ?? []).map { entry in
                guard case .object(var fields) = entry, let picks = fields["children"]?.arrayValue else { return entry }
                fields["children"] = .array(picks.map { Self.pick($0, new) })
                return .object(fields)
            })
        }
    }

    private static func pick(_ entry: JSONValue, _ values: [String: JSONValue]) -> JSONValue {
        guard case .object(var fields) = entry, let field = entry["change"]?["field"]?.stringValue else { return entry }
        fields["disabled"] = .bool(values[field] == entry["change"]?["value"])
        return .object(fields)
    }
}

extension ActionChange {
    /// The change that a picked menu entry or a button makes.
    init?(_ pick: JSONValue?, over base: JSONValue?) {
        guard let field = pick?["field"]?.stringValue, let mine = pick?["value"], let base, base != mine else { return nil }
        self.init(field: field, label: pick?["label"]?.stringValue ?? field, base: base, mine: mine, names: (pick?["names"]?.objectValue ?? [:]).compactMapValues(\.stringValue))
    }
}
