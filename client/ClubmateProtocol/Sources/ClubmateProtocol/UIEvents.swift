import Foundation

public enum UIAction {
    public enum Trigger: Sendable, Equatable {
        case click
        case select(String)
        case expand(String)
        case collapse(String)
        case submit(JSONValue)
        case toggle(Bool)
        case change(String)
        case sort(column: String, desc: Bool)
        case named(String, JSONValue)
        case permission(request: String, option: String)

        public var value: JSONValue {
            switch self {
            case .click: .null
            case .select(let id), .expand(let id), .collapse(let id): .string(id)
            case .submit(let submitted): submitted
            case .toggle(let on): .bool(on)
            case .change(let option): .string(option)
            case .sort(let column, let desc): SDUISort(column: column, desc: desc).value
            case .named(_, let value): value
            case .permission(let request, let option): .object(["request": .string(request), "option": .string(option)])
            }
        }

        public static func attachFile(_ path: String) -> Trigger {
            .named("attachFile", .object(["path": .string(path)]))
        }
    }

    private static func value(of trigger: Trigger, on node: SDUINode) -> JSONValue {
        guard case .permission = trigger, let session = node.string("session"), case .object(var fields) = trigger.value else { return trigger.value }
        fields["session"] = .string(session)
        return .object(fields)
    }

    public static func event(for node: SDUINode, trigger: Trigger, slot: String, workspaceID: String, modifiers: [String]? = nil) -> UIEvent {
        let custom = node.string("action")
        let action: String
        switch trigger {
        case .click: action = custom ?? node.id ?? ""
        case .select, .change: action = custom ?? "select"
        case .expand: action = "expand"
        case .collapse: action = "collapse"
        case .submit: action = custom ?? "submit"
        case .toggle: action = custom ?? "toggle"
        case .sort: action = "sort"
        case .named(let name, _): action = name
        case .permission: action = custom ?? "permission"
        }
        return UIEvent(workspaceId: workspaceID, slot: slot, nodeId: node.id ?? "", action: action, value: value(of: trigger, on: node), modifiers: modifiers)
    }
}

public enum UIForm {
    public static let fieldTypes: Set<String> = ["textField", "toggle", "select", "choice"]

    public static func fieldIDs(in form: SDUINode) -> Set<String> {
        var ids: Set<String> = []
        func visit(_ children: [SDUINode]) {
            for child in children where child.type != "form" {
                if fieldTypes.contains(child.type), let id = child.id { ids.insert(id) }
                if child.type == "choice", let other = child.choiceOther() { ids.insert(other.id) }
                if child.type == "header", let field = child.string("field"), !field.isEmpty { ids.insert(field) }
                if child.type == "decision", let gone = DecisionGone(child.props["gone"]) { ids.formUnion(gone.fields) }
                visit(child.children)
            }
        }
        visit(form.children)
        return ids
    }

    public static func questionIDs(in form: SDUINode) -> [String] {
        var ids: [String] = []
        func visit(_ children: [SDUINode]) {
            for child in children where child.type != "form" {
                if child.type == "choice", child.string("text") != nil, let id = child.id { ids.append(id) }
                visit(child.children)
            }
        }
        visit(form.children)
        return ids
    }

    public static func otherIDs(in form: SDUINode) -> [String: String] {
        var ids: [String: String] = [:]
        func visit(_ children: [SDUINode]) {
            for child in children where child.type != "form" {
                if child.type == "choice", let id = child.id, let other = child.choiceOther() { ids[id] = other.id }
                visit(child.children)
            }
        }
        visit(form.children)
        return ids
    }

    public static func multiIDs(in form: SDUINode) -> Set<String> {
        var ids: Set<String> = []
        func visit(_ children: [SDUINode]) {
            for child in children where child.type != "form" {
                if child.type == "choice", child.string("style") == "check", let id = child.id { ids.insert(id) }
                visit(child.children)
            }
        }
        visit(form.children)
        return ids
    }

    public static func holds(_ value: JSONValue?) -> Bool {
        switch value {
        case nil, .null?: false
        case .string(let text)?: !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        case .array(let items)?: !items.isEmpty
        default: true
        }
    }

    public static func collect(_ values: [String: JSONValue], in form: SDUINode) -> JSONValue {
        let ids = fieldIDs(in: form)
        return .object(values.filter { ids.contains($0.key) }.merging(folded(in: form)) { typed, _ in typed })
    }

    /// The fields under rows that open. A closed row draws none of them, so they are sent as the tree has them.
    private static func folded(in form: SDUINode, under fold: Bool = false) -> [String: JSONValue] {
        form.children.reduce(into: [:]) { out, child in
            if fold, child.type == "toggle", let id = child.id { out[id] = .bool(child.bool("value") ?? false) }
            if child.type != "form" { out.merge(folded(in: child, under: fold || child.fold != nil)) { $1 } }
        }
    }
}

public struct UIFormSave: Sendable, Equatable {
    public static let verb = "Saving"

    public private(set) var dirty = false
    private var inFlight = 0

    public init() {}

    public var saving: Bool { dirty || inFlight > 0 }

    public mutating func edited() {
        dirty = true
    }

    public mutating func sent() {
        dirty = false
        inFlight += 1
    }

    public mutating func answered() {
        inFlight = max(0, inFlight - 1)
    }
}

public struct UIFormHold: Sendable, Equatable {
    public var needsEdit = false
    private var over: Set<String> = []
    private var changed: Set<String> = []

    public init() {}

    public mutating func check(_ id: String, _ text: String, in node: SDUINode) {
        if node.overLimit(text) == nil { over.remove(id) } else { over.insert(id) }
        if text == node.string("value") ?? "" { changed.remove(id) } else { changed.insert(id) }
    }

    public func holds(_ values: [String: JSONValue]) -> Bool {
        let shown = { (id: String) in values[id] != nil }
        return over.contains(where: shown) || needsEdit && !changed.contains(where: shown)
    }
}
