import Foundation

public struct DecisionLink: Sendable, Equatable {
    public let id: String
    public let label: String
    public let action: String
    public let key: String?

    public init?(_ value: JSONValue?) {
        guard let id = value?["id"]?.stringValue, let label = value?["label"]?.stringValue, let action = value?["action"]?.stringValue else { return nil }
        self.id = id
        self.label = label
        self.action = action
        key = value?["key"]?.stringValue
    }

    public init?(_ button: SDUINode) {
        guard let id = button.id, let action = button.string("action") else { return nil }
        self.id = id
        self.action = action
        label = button.string("label") ?? ""
        key = button.string("shortcut")
    }

    public var node: SDUINode {
        SDUINode(type: "button", id: id, props: ["label": .string(label), "action": .string(action)])
    }
}

public struct DecisionLeft: Sendable, Equatable {
    public let label: String
    public let detail: String?
    public let node: SDUINode

    public init?(_ value: JSONValue?) {
        guard let id = value?["id"]?.stringValue, let label = value?["label"]?.stringValue, let action = value?["action"]?.stringValue else { return nil }
        self.label = label
        detail = value?["detail"]?.stringValue
        node = SDUINode(type: "button", id: id, props: ["label": .string(label), "detail": .string(detail ?? ""), "icon": .string("info.circle"), "action": .string(action), "fill": .bool(true)])
    }
}

public struct DecisionGone: Sendable, Equatable {
    public let id: String
    public let action: String
    public let after: Double
    public let fields: [String]

    public init?(_ value: JSONValue?) {
        guard let id = value?["id"]?.stringValue, let action = value?["action"]?.stringValue else { return nil }
        self.id = id
        self.action = action
        after = value?["after"]?.numberValue ?? 2
        fields = value?["fields"]?.arrayValue?.compactMap(\.stringValue) ?? []
    }

    public var node: SDUINode {
        SDUINode(type: "button", id: id, props: ["action": .string(action)])
    }
}

public struct DecisionAskDoc: Sendable, Equatable {
    public let id: String
    public let session: String
    public let request: String

    public init?(_ value: JSONValue?) {
        guard let id = value?["id"]?.stringValue, let session = value?["session"]?.stringValue, let request = value?["request"]?.stringValue else { return nil }
        self.id = id
        self.session = session
        self.request = request
    }

    private static let closing: Set<String> = ["send", "sendNow", "reject", "cancelChange", "dismiss"]

    public static let action = "ask"

    public static func closes(_ op: String?) -> Bool {
        op.map(closing.contains) == true
    }
}

public struct DecisionForm: Sendable, Equatable {
    public struct Send: Sendable, Equatable {
        public let button: SDUINode
        public let caption: String?
    }

    public let title: String?
    public let leads: [String]
    public let fields: [SDUINode]
    public let sends: [Send]

    public init?(_ actions: SDUINode) {
        guard !actions.children.allSatisfy({ $0.type == "button" }) else { return nil }
        var title: String?
        var leads: [String] = []
        var fields: [SDUINode] = []
        var sends: [Send] = []
        func visit(_ node: SDUINode) {
            if UIForm.fieldTypes.contains(node.type) { return fields.append(node) }
            if node.type == "button" { return sends.append(Send(button: node, caption: nil)) }
            if node.type == "text", let text = node.string("text") {
                if title == nil, node.string("style") == "strong" { title = text } else { leads.append(text) }
                return
            }
            if node.children.count == 2, node.children[0].type == "button", node.children[1].type == "text" {
                return sends.append(Send(button: node.children[0], caption: node.children[1].string("text")))
            }
            node.children.forEach(visit)
        }
        actions.children.forEach(visit)
        self.title = title
        self.leads = leads
        self.fields = fields
        self.sends = sends
    }

    public var oneLine: Bool { leads.isEmpty && fields.count == 1 && fields[0].type == "textField" && sends.count == 1 && sends[0].caption == nil }
}

public struct FormCounter: Sendable, Equatable {
    public let fields: [String]
    public let send: String?
    public let picked: String?

    public init?(_ value: JSONValue?) {
        guard let fields = value?["fields"]?.arrayValue?.compactMap(\.stringValue), !fields.isEmpty else { return nil }
        self.fields = fields
        send = value?["send"]?.stringValue
        picked = value?["picked"]?.stringValue
    }

    public func sendLabel(_ values: [String: JSONValue], others: [String: String]) -> String? {
        let filled = fields.count { UIForm.holds(values[$0]) || UIForm.holds(others[$0].flatMap { values[$0] }) }
        guard let send, filled > 0, filled < fields.count else { return nil }
        return send.replacingOccurrences(of: "{n}", with: String(filled)).replacingOccurrences(of: "{all}", with: String(fields.count))
    }

    public func pickedLabel(_ values: [String: JSONValue]) -> String? {
        let count = fields.reduce(0) { sum, id in
            guard UIForm.holds(values[id]) else { return sum }
            return sum + (values[id]?.arrayValue?.count ?? 1)
        }
        guard let picked, count > 0 else { return nil }
        return picked.replacingOccurrences(of: "{n}", with: String(count))
    }
}

public struct Decision: Sendable, Equatable {
    public let key: String
    public let title: String
    public let count: String?
    public let back: String
    public let typing: Bool
    public let enter: String?
    public let cancel: DecisionLink?
    public let later: DecisionLink?
    public let open: DecisionLink?
    public let icon: String?
    public let tone: String?
    public let place: String?
    public let crumb: String?
    public let epic: SDUIEpicLink?
    public let heading: String?
    public let notice: String?
    public let error: String?
    public let fill: Bool
    public let gone: DecisionGone?
    public let row: String?
    public let askDoc: DecisionAskDoc?
    public let page: Bool
    public let since: Date?
    public let left: DecisionLeft?
    public let body: SDUINode
    public let actions: SDUINode
    public let foot: SDUINode

    public init?(_ node: SDUINode) {
        guard node.type == "decision", node.children.count == 3, let key = node.string("key") else { return nil }
        let text = { (name: String) in node.string(name).flatMap { $0.isEmpty ? nil : $0 } }
        self.key = key
        title = node.string("title") ?? ""
        count = text("count")
        back = text("back") ?? "Back"
        typing = node.bool("typing") == true
        enter = text("enter")
        cancel = DecisionLink(node.props["cancel"])
        later = DecisionLink(node.props["later"])
        open = DecisionLink(node.props["open"])
        icon = text("icon")
        tone = text("tone")
        place = text("place")
        crumb = text("crumb")
        epic = SDUIEpicLink(node.props["epic"])
        heading = text("heading")
        notice = text("notice")
        error = text("error")
        fill = node.bool("fill") == true
        gone = DecisionGone(node.props["gone"])
        row = text("row")
        askDoc = DecisionAskDoc(node.props["askDoc"])
        page = node.bool("page") == true
        since = node.string("since").flatMap(Date.parseRFC3339)
        left = DecisionLeft(node.props["left"])
        body = node.children[0]
        actions = node.children[1]
        foot = node.children[2]
    }

    public static func find(in tree: SDUINode) -> Decision? {
        Decision(tree) ?? tree.children.lazy.compactMap(find).first
    }

    public var form: DecisionForm? { DecisionForm(actions) }

    public var rests: Bool { !page && later == nil && gone == nil }

    public var freeNodes: Set<String> { Set([later?.id, open?.id, cancel?.id, gone?.id, left?.node.id].compactMap(\.self)) }

    public var choices: [SDUINode] { Self.choices(body) + Self.choices(actions) }

    public func question(from open: String?, by step: Int) -> String? {
        let questions = choices.filter { $0.string("change") != nil && $0.string("openAction") == nil }
        guard let at = questions.firstIndex(where: { open == nil ? $0.bool("open") == true : $0.id == open }), questions.indices.contains(at + step) else { return nil }
        return questions[at + step].id
    }

    public func button(firing: (String) -> Bool) -> SDUINode? {
        (Self.buttons(body) + Self.buttons(actions)).first { [$0.string("shortcut"), $0.string("altShortcut")].compactMap(\.self).contains(where: firing) }
    }

    public var rows: [SDUINode] { Self.buttons(body).filter { $0.bool("fill") == true } }

    public func button(_ id: String?) -> SDUINode? {
        guard let id else { return nil }
        return (Self.buttons(body) + Self.buttons(actions)).first { $0.id == id }
    }

    public var field: String? { Self.fields(actions).first ?? Self.fields(body).first }

    public var answerKeys: [String] { Self.keys(body) + Self.keys(actions) }

    public var freeKeys: [String] { [later?.key, open?.key].compactMap(\.self) }

    private static func buttons(_ node: SDUINode) -> [SDUINode] {
        node.type == "button" ? [node] : node.children.flatMap(buttons)
    }

    private static func choices(_ node: SDUINode) -> [SDUINode] {
        node.type == "choice" ? [node] : node.children.flatMap(choices)
    }

    private static func fields(_ node: SDUINode) -> [String] {
        node.type == "textField" ? [node.id].compactMap(\.self) : node.children.flatMap(fields)
    }

    private static func keys(_ node: SDUINode) -> [String] {
        let own = [node.string("shortcut"), node.string("altShortcut")] + node.choiceOptions().map(\.shortcut) + [node.choiceOther()?.shortcut]
        return own.compactMap(\.self) + node.children.flatMap(keys)
    }
}

public struct DecisionGuard: Sendable, Equatable {
    public enum Press: Sendable, Equatable {
        case answer
        case free
        case other
    }

    public static let hold = Duration.milliseconds(400)

    private var settled: String?

    public init() {}

    public func takes(_ key: String) -> Bool { settled == key }

    public mutating func arrive() {
        settled = nil
    }

    public mutating func settle(_ key: String) {
        settled = key
    }

    public func drops(_ press: Press, repeats: Bool, on key: String) -> Bool {
        switch press {
        case .answer: repeats || !takes(key)
        case .free: repeats
        case .other: false
        }
    }
}

/// Open has one form per session and one submit button above all the forms.
public struct OpenAnswers {
    public struct Row {
        public let session: String
        public let field: String
        public let items: [String]
        fileprivate let answer: JSONValue?
        fileprivate let offers: [JSONValue]
    }

    public private(set) var rows: [Row] = []

    public init(_ tree: SDUINode) {
        func visit(_ node: SDUINode) {
            if node.type == "choice", let id = node.id {
                let parts = id.components(separatedBy: "/")
                guard parts.count == 3, parts[1] == "open" else { return }
                let options = node.props["options"]?.arrayValue ?? []
                let picked = options.filter { $0["on"]?.boolValue == true }.compactMap { $0["value"] }
                let next = parts[2] == "next"
                let other = node.props["other"]?["value"]?.stringValue ?? ""
                var answer: [String: JSONValue] = ["item": .string(parts[2])]
                if node.string("style") == "check" {
                    if !picked.isEmpty { answer["options"] = .array(picked) }
                } else if let value = picked.first ?? node.props["value"], value.stringValue?.isEmpty == false {
                    answer["option"] = value
                }
                if !other.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { answer["other"] = .string(other) }
                let items = next ? options.compactMap { $0["value"]?.stringValue } : [parts[2]]
                rows.append(Row(session: parts[0], field: id, items: items,
                                answer: next || answer.count == 1 ? nil : .object(answer), offers: next ? picked : []))
            }
            node.children.forEach(visit)
        }
        visit(tree)
    }

    public func fields(for session: String) -> JSONValue {
        var fields: [String: JSONValue] = [:]
        for row in rows where row.session == session {
            if !row.offers.isEmpty { fields[row.field] = .array(row.offers) }
            if let answer = row.answer {
                fields[row.field] = answer["option"] ?? answer["options"]
                fields[row.field + "/other"] = answer["other"]
            }
        }
        return .object(fields)
    }

    public var batch: JSONValue {
        let groups = Dictionary(grouping: rows, by: \.session)
        return .object(["sessions": .array(groups.keys.sorted().compactMap { id -> JSONValue? in
            let rows = groups[id] ?? []
            let answers = rows.compactMap(\.answer), offers = rows.flatMap(\.offers)
            guard !answers.isEmpty || !offers.isEmpty else { return nil }
            return .object(["session": .string(id), "answers": .array(answers), "offers": .array(offers)])
        })])
    }
}
