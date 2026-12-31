import Foundation

import ClubmateProtocol

struct LocalState: Sendable, Equatable {
    private static let zero: [String: JSONValue] = ["bool": .bool(false), "number": .number(0), "string": .string(""), "list": .array([]), "object": .object([:])]

    struct Base: Sendable, Equatable {
        var seen: [String: String]
        var fields: [String: JSONValue] = [:]
    }

    var state: [String: JSONValue] = [:]
    var fields: [String: JSONValue] = [:]
    var folds: [String: [String: Bool]] = [:]
    var sort: [String: JSONValue] = [:]
    /// Ids of the texts that came back from the server and are in the fields already.
    var taken: Set<String> = []
    private(set) var bases: [String: Base] = [:]
    /// Fields with a typed secret. Their values stay in memory; an id stays here after its field left the page.
    private var secrets: Set<String> = []

    init() {}

    init(draft: JSONValue) {
        state = draft["state"]?.objectValue ?? [:]
        fields = draft["fields"]?.objectValue ?? [:]
        sort = draft["sort"]?.objectValue ?? [:]
        taken = Set((draft["taken"]?.arrayValue ?? []).compactMap(\.stringValue))
        folds = (draft["folds"]?.objectValue ?? [:]).mapValues { ($0.objectValue ?? [:]).compactMapValues(\.boolValue) }
        bases = (draft["bases"]?.objectValue ?? [:]).mapValues {
            Base(seen: ($0["seen"]?.objectValue ?? [:]).compactMapValues(\.stringValue), fields: $0["fields"]?.objectValue ?? [:])
        }
    }

    /// What may be written down.
    var draft: JSONValue? {
        var out: [String: JSONValue] = [:]
        let fields = fields.filter { !secrets.contains($0.key) }
        if !state.isEmpty { out["state"] = .object(state) }
        if !fields.isEmpty { out["fields"] = .object(fields) }
        if !sort.isEmpty { out["sort"] = .object(sort) }
        if !taken.isEmpty { out["taken"] = .array(taken.sorted().map(JSONValue.string)) }
        if !folds.isEmpty { out["folds"] = .object(folds.mapValues { .object($0.mapValues(JSONValue.bool)) }) }
        if !bases.isEmpty {
            out["bases"] = .object(bases.mapValues { .object(["seen": .object($0.seen.mapValues(JSONValue.string)), "fields": .object($0.fields.filter { !secrets.contains($0.key) })]) })
        }
        return out.isEmpty ? nil : .object(out)
    }

    func over(_ older: LocalState) -> LocalState {
        var out = older
        out.state.merge(state) { $1 }
        out.fields.merge(fields) { $1 }
        out.bases.merge(bases) { older, _ in older }
        out.sort.merge(sort) { $1 }
        out.taken.formUnion(taken)
        out.secrets.formUnion(secrets)
        for (node, folds) in folds { out.folds[node, default: [:]].merge(folds) { $1 } }
        return out
    }

    /// This state after one that another store kept for the same page. The fields of a form belong together, so they come from one of the two.
    func after(_ older: LocalState) -> LocalState {
        var out = over(older)
        if !fields.isEmpty { (out.fields, out.bases) = (fields, bases) }
        return out
    }

    /// No typed text of `older` is lost when this state takes its place.
    func holds(_ older: LocalState) -> Bool {
        fields.isEmpty || older.fields.allSatisfy { fields[$0.key] == $0.value }
    }

    /// What a person typed and picked, in the order of the page.
    func text(on page: ScreenTree?) -> String {
        var lines: [String] = [], left = fields.filter { !secrets.contains($0.key) }
        func add(_ value: JSONValue, _ node: ScreenNode?) {
            guard let node, ["select", "toggle", "choice"].contains(node.type) else { return lines.append(value.stringValue ?? "") }
            let names = ScreenField.names(of: node), label = node.props["label"]?.stringValue ?? node.id
            let picked = (value.arrayValue ?? [value]).compactMap { $0.boolValue.map { $0 ? "On" : "Off" } ?? $0.stringValue.map { names[$0] ?? $0 } }.filter { !$0.isEmpty }
            if !picked.isEmpty { lines.append("\(label): \(picked.joined(separator: ", "))") }
        }
        page?.root?.forEach { node in
            for id in ScreenField.ids(of: node) {
                if let value = left.removeValue(forKey: id) { add(value, node) }
            }
        }
        for (_, value) in left.sorted(by: { $0.key < $1.key }) { add(value, nil) }
        return lines.filter { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }.joined(separator: "\n")
    }

    static func declared(_ defs: JSONValue?) -> [String: JSONValue] {
        (defs?.objectValue ?? [:]).mapValues { def in def["default"] ?? zero[def["type"]?.stringValue ?? ""] ?? .null }
    }

    static func fits(_ value: JSONValue, _ def: JSONValue?) -> Bool {
        switch (def?["type"]?.stringValue, value) {
        case ("bool", .bool), ("number", .number), ("string", .string), ("list", .array), ("object", .object): true
        default: false
        }
    }

    func values(_ defs: JSONValue?) -> [String: JSONValue] {
        let kept = state.filter { Self.fits($0.value, defs?[$0.key]) }
        return Self.declared(defs).merging(kept) { $1 }
    }

    mutating func type(_ field: String, _ value: JSONValue, over base: JSONValue?, in group: String, seen: [String: String]) {
        if fields[field] == nil {
            bases[group, default: Base(seen: seen)].fields[field] = base ?? .null
        }
        fields[field] = value
    }

    mutating func hide(_ field: String) {
        secrets.insert(field)
    }

    mutating func forgetSecrets(in tree: ScreenTree?) {
        guard !secrets.isEmpty else { return }
        let typed = fields.filter { secrets.contains($0.key) }
        for id in typed.keys { tree?.holder(of: id)?.touch() }
        clear(typed)
    }

    mutating func clear(_ sent: [String: JSONValue]) {
        fields = fields.filter { sent[$0.key] != $0.value }
        bases = bases.compactMapValues { base in
            let left = base.fields.filter { fields[$0.key] != nil }
            return left.isEmpty ? nil : Base(seen: base.seen, fields: left)
        }
    }

    func base(of field: String) -> JSONValue? {
        bases.values.lazy.compactMap { $0.fields[field] }.first
    }

    func seen(by action: String, of sent: [String: JSONValue]) -> String? {
        bases.values.first { $0.seen[action] != nil && $0.fields.keys.contains { sent[$0] != nil } }?.seen[action]
    }

    mutating func rebase(_ values: [String: JSONValue], action: String, seen: String?) {
        for (group, base) in bases where base.fields.keys.contains(where: { values[$0] != nil }) {
            bases[group]?.fields.merge(values.filter { base.fields[$0.key] != nil }) { $1 }
            if let seen { bases[group]?.seen[action] = seen }
        }
    }

    mutating func rebase(_ group: String, seen: [String: String]) {
        bases[group]?.seen = seen
    }

    mutating func landed(_ act: ScreenAct, _ answer: ScreenActed) {
        let sent = act.value?.objectValue ?? act.value.map { [act.node: $0] } ?? [:]
        clear(sent)
        rebase(sent, action: act.source, seen: answer.seen)
    }

    mutating func leave(_ defs: JSONValue?) {
        state = state.filter { defs?[$0.key]?["scope"]?.stringValue == "kept" }
    }
}

extension ScreenAct {
    var source: String { "\(node)/\(action)" }
}

extension ScreenActed {
    var seen: String? { current?["seen"]?.stringValue }
}

enum ScreenField {
    static func value(_ id: String, on node: ScreenNode) -> JSONValue? {
        if id == node.id { return value(of: node) }
        if node.type == "header" { return .string(node.props["title"]?.stringValue ?? "") }
        return .string(node.props["other"]?["value"]?.stringValue ?? "")
    }

    static func value(of node: ScreenNode) -> JSONValue? {
        switch node.type {
        case "textField", "select": .string(node.props["value"]?.stringValue ?? "")
        case "composer": .string("")
        case "toggle": .bool(node.props["value"]?.boolValue ?? false)
        case "choice": choice(node)
        default: nil
        }
    }

    private static func choice(_ node: ScreenNode) -> JSONValue {
        let picked = (node.props["options"]?.arrayValue ?? []).filter { $0["on"]?.boolValue == true }.compactMap { $0["value"] }
        if node.props["style"]?.stringValue == "check" { return .array(picked) }
        if let value = node.props["value"]?.stringValue, !value.isEmpty { return .string(value) }
        return picked.first ?? .string("")
    }

    static func answersAtOnce(_ node: ScreenNode) -> Bool {
        ["toggle", "select", "choice"].contains(node.type) && node.form == nil && (node.fields["on"] != nil || node.props["action"] != nil)
    }

    static func names(of node: ScreenNode) -> [String: String] {
        let named = (node.props["options"]?.arrayValue ?? []).compactMap { option in
            option["value"]?.stringValue.flatMap { value in option["label"]?.stringValue.map { (value, $0) } }
        }
        return Dictionary(named) { $1 }
    }

    static func ids(of node: ScreenNode) -> [String] {
        switch node.type {
        case "textField", "select", "toggle": [node.id]
        case "composer": [node.id, ScreenModel.composerFiles(node.id), ScreenModel.composerStart(node.id)]
        case "choice": [node.id, node.props["other"]?["id"]?.stringValue].compactMap { $0 }
        case "header": [node.props["field"]?.stringValue].compactMap { $0 }.filter { !$0.isEmpty }
        default: []
        }
    }

    /// Whether this form holds words that the core did not take yet.
    static func typed(_ fields: [String: JSONValue], in form: ScreenNode) -> Bool {
        !fields.isEmpty && ids(in: form).contains { fields[$0] != nil }
    }

    static func put(_ fields: [String: JSONValue], on node: ScreenNode, into props: inout [String: JSONValue]) {
        switch node.type {
        case "text" where node.id.hasSuffix("/cancelled") && node.id.contains("/elicitation/"):
            // The old request owns its answers even if the agent repeats the exact question.
            let prefix = node.id.dropLast("cancelled".count) + "f/"
            let answers = fields.filter { $0.key.hasPrefix(prefix) }
                .sorted { $0.key.localizedStandardCompare($1.key) == .orderedAscending }
                .flatMap { $0.value.arrayValue ?? [$0.value] }
                .compactMap { $0.stringValue ?? $0.boolValue.map { $0 ? "Yes" : "No" } }
                .filter { !$0.isEmpty }
            if !answers.isEmpty, let summary = props["text"]?.stringValue {
                props["style"] = .string("block")
                props["text"] = .string(summary + "\nDraft on this device\n" + answers.joined(separator: "\n"))
            }
        case "textField", "select", "toggle":
            if let value = fields[node.id] { props["value"] = value }
        case "document":
            let edits = fields.filter { $0.key.hasPrefix(DocumentEdit.prefix(node.id)) }
            let saved = edits.filter { !DocumentEdit.isTyped($0.key) }, typed = edits.filter { DocumentEdit.isTyped($0.key) }
            if !saved.isEmpty { props["draftEdits"] = .object(saved) }
            if !typed.isEmpty { props["typedEdits"] = .object(typed) }
        case "composer":
            if let value = fields[node.id] { props["text"] = value }
            props["draftStart"] = fields[ScreenModel.composerStart(node.id)]
            props["draftFiles"] = fields[ScreenModel.composerFiles(node.id)]
        case "header":
            if let value = props["field"]?.stringValue.flatMap({ fields[$0] }) { props["title"] = value }
        case "choice":
            if let value = fields[node.id] { pick(value, in: &props) }
            if case .object(var other)? = props["other"], let id = other["id"]?.stringValue, let value = fields[id] {
                other["value"] = value == .null ? nil : value
                other["on"] = .bool(value != .null)
                props["other"] = .object(other)
            }
        default: break
        }
    }

    private static func pick(_ value: JSONValue, in props: inout [String: JSONValue]) {
        let picked = value.arrayValue ?? [value]
        props["options"] = .array((props["options"]?.arrayValue ?? []).map { option in
            guard case .object(var fields) = option, let own = fields["value"] else { return option }
            fields["on"] = .bool(picked.contains(own))
            return .object(fields)
        })
        if props["style"]?.stringValue != "check" { props["value"] = value }
    }

    static func ids(in form: ScreenNode) -> Set<String> {
        var out = Set(ids(of: form))
        for child in form.children where child.type != "form" { out.formUnion(ids(in: child)) }
        return out
    }
}

/// Web document edits share one node but each question or block has its own draft.
/// A typed edit is the text of a field that is still open. It has its own draft, and it is no answer before the person saves it.
public struct DocumentEdit {
    public let key: String
    public let isTyped: Bool
    /// The field shows the saved text again, so nothing typed is left.
    public let isDropped: Bool
    public let text: String
    public let event: JSONValue

    static let separator = "/$edit/"
    private static let typed = "typed/"
    static func prefix(_ node: String) -> String { node + separator }
    static func isTyped(_ key: String) -> Bool { key.contains(separator + typed) }
    static func typedKey(_ key: String) -> String { key.replacingOccurrences(of: separator, with: separator + typed) }

    public init?(_ node: String, _ json: String?) {
        guard let json, let event = try? JSONDecoder().decode(JSONValue.self, from: Data(json.utf8)),
              let op = event["op"]?.stringValue, let text = event["text"]?.stringValue else { return nil }
        let target: String
        switch op {
        case "comment": guard let block = event["b"]?.stringValue else { return nil }; target = block
        case "note", "other", "text": guard let question = event["q"]?.stringValue else { return nil }; target = question
        case "docNote": target = ""
        default: return nil
        }
        isTyped = event["typed"]?.boolValue == true
        isDropped = event["dropped"]?.boolValue == true
        key = Self.prefix(node) + (isTyped ? Self.typed : "") + op + "/" + target
        self.text = text
        self.event = event
    }
}

/// Repositories can appear both in a result and in its transcript.
/// The server's fold keys change when the landing state changes.
struct RepoDisclosure {
    let node: ScreenNode
    var choices: [String: Bool]

    private var card: String { "card/" + (node.props["foldKey"]?.stringValue ?? "") }
    private var rows: [JSONValue] { node.props["rows"]?.arrayValue ?? [] }
    private func key(_ row: JSONValue) -> String {
        "row/" + (row["id"]?.stringValue ?? "") + "/" + (row["foldKey"]?.stringValue ?? "")
    }
    private var collapsed: Bool { choices[card] ?? (node.props["collapsed"]?.boolValue == true) }
    private var index: Int {
        rows.firstIndex { choices["cursor/" + ($0["id"]?.stringValue ?? "")] == true }
            ?? rows.firstIndex { $0["cursor"]?.boolValue == true } ?? 0
    }

    func draw(_ props: inout [String: JSONValue]) {
        props["collapsed"] = .bool(collapsed)
        let selected = index
        props["rows"] = .array(rows.enumerated().map { i, row in
            guard case .object(var fields) = row else { return row }
            fields["cursor"] = .bool(i == selected)
            if let open = choices[key(row)] { fields["open"] = .bool(open) }
            return .object(fields)
        })
    }

    mutating func press(_ press: ScreenPress) -> ScreenNode? {
        let value = press.value?.stringValue ?? press.item
        switch press.action {
        case "reposShow": choices[card] = false
        case "reposToggle": choices[card] = !collapsed
        case "reposRow", "reposKey":
            guard !rows.isEmpty else { return nil }
            var i = index
            if press.action == "reposRow" {
                guard let clicked = rows.firstIndex(where: { $0["id"]?.stringValue == value }) else { return nil }
                i = clicked
            } else {
                switch value {
                case "up", "k": i = max(0, i - 1)
                case "down", "j": i = min(rows.count - 1, i + 1)
                case "return":
                    if let bar = node.children.first(where: { $0.id == rows[i]["actions"]?.stringValue }),
                       let fix = bar.children.first(where: { $0.props["action"]?.stringValue == "repoFix" }) { return fix }
                default: return nil
                }
            }
            choices = choices.filter { !$0.key.hasPrefix("cursor/") }
            let row = rows[i]
            if let id = row["id"]?.stringValue { choices["cursor/" + id] = true }
            if row["opens"]?.boolValue == true && (press.action == "reposRow" || value == "return") {
                choices[key(row)] = !(choices[key(row)] ?? (row["open"]?.boolValue == true))
            }
        default: break
        }
        return nil
    }
}
