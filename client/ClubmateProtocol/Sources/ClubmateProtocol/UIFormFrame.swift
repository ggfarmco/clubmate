import Foundation

/// The parts of a form with `frame`: its title and its foot stay in sight while the fields scroll.
public struct UIFormFrame {
    public let icon: String?
    public let title: String
    /// Whom the form is about, for the title row once `nameRow` scrolled away.
    public let name: String
    public let nameRow: String?
    /// The form with only the rows that scroll.
    public let body: SDUINode
    public let notes: [SDUINode]
    public let actions: [SDUINode]
    public let problem: String?
    public let cancel: SDUINode
    public let submit: SDUINode

    public init?(_ form: SDUINode) {
        guard form.type == "form", let names = form.props["frame"]?["name"]?.arrayValue?.compactMap(\.stringValue),
              let head = form.children.first, head.children.map(\.type) == ["icon", "text"],
              let row = form.children.last?.children, row.count == 2, row.allSatisfy({ $0.type == "button" }) else { return nil }
        icon = head.children[0].string("name")
        title = head.children[1].string("text") ?? ""
        (cancel, submit) = (row[0], row[1])
        var body = form
        body.children = Array(form.children.dropFirst().dropLast())
        problem = body.children.first { $0.id == SDUINode.formProblem }?.children.last?.string("text")
        let foot = body.children.first(where: Self.isFoot)?.children ?? []
        notes = foot.filter { $0.type == "text" }
        actions = foot.filter { $0.type == "button" }
        body.children.removeAll { $0.id == SDUINode.formProblem || Self.isFoot($0) }
        self.body = body
        let named = body.identifiedChildren.last { row in names.contains { row.node.node($0) != nil } }
        nameRow = named?.id
        name = names.lazy.compactMap { named?.node.node($0) }.first.map(Self.words) ?? ""
    }

    private static func isFoot(_ node: SDUINode) -> Bool { node.type == "stack" && node.string("inset") == "foot" }

    private static func words(of field: SDUINode) -> String {
        let value = field.string("value") ?? ""
        return field.options().first { $0.value == value }?.label ?? value
    }
}

extension SDUINode {
    /// The row in a form that says why the last press was refused.
    public static let formProblem = "form.problem"

    public func node(_ id: String) -> SDUINode? {
        self.id == id ? self : children.lazy.compactMap { $0.node(id) }.first
    }

    /// A row that opens its body, and says closed which rights of the body are on.
    public struct Fold {
        public let row: SDUINode
        public let body: SDUINode
        public let words: String
        /// Nothing in the body is on.
        public let isEmpty: Bool
    }

    public var fold: Fold? {
        guard type == "stack", children.count == 2, let folds = props["folds"] else { return nil }
        let words = folds["words"]?.stringValue
        return Fold(row: children[0], body: children[1], words: words ?? folds["none"]?.stringValue ?? "", isEmpty: words == nil)
    }

    public var toggleColumns: Int? {
        type == "stack" ? props["columns"]?.numberValue.map { Int($0) } : nil
    }

    /// The label, the select and the texts of a row whose select shows all its options.
    public var inlineChoice: (label: SDUINode, select: SDUINode, notes: [SDUINode])? {
        guard type == "stack", string("direction") == "horizontal", children.count > 1, children[0].type == "text",
              children[1].type == "select", children[1].bool("inline") == true else { return nil }
        return (children[0], children[1], Array(children.dropFirst(2)))
    }
}
