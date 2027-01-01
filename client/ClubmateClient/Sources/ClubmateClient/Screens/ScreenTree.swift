import ClubmateProtocol

struct PatchProblem: Error, Equatable {
    var text: String

    init(_ text: String) {
        self.text = text
    }
}

final class ScreenNode {
    static let rowProps = ["list": "items", "tree": "items", "table": "rows"]

    let id: String
    let type: String
    var fields: [String: JSONValue]
    var props: [String: JSONValue]
    var children: [ScreenNode] = []
    weak var parent: ScreenNode?
    var start: Bool
    var end = true
    var missing = false
    var drawn: Drawn?

    init(id: String, type: String, fields: [String: JSONValue] = [:], props: [String: JSONValue] = [:]) {
        self.id = id
        self.type = type
        self.fields = fields
        self.props = props
        start = props["above"] == nil
    }

    convenience init(_ value: JSONValue?) throws {
        guard case .object(var fields)? = value, let id = fields.removeValue(forKey: "id")?.stringValue, let type = fields.removeValue(forKey: "type")?.stringValue, !id.isEmpty else {
            throw PatchProblem("a node without id or type")
        }
        let props = fields.removeValue(forKey: "props")?.objectValue ?? [:]
        let children = fields.removeValue(forKey: "children")?.arrayValue ?? []
        self.init(id: id, type: type, fields: fields, props: props)
        self.children = try children.map(ScreenNode.init)
    }

    var isTranscript: Bool { type == "transcript" }
    /// A document with questions. Only its presses carry drafts, and only they go one after another.
    var isAskDoc: Bool { type == "document" && props["ask"] != nil }
    var asksApart: Bool { parent?.type == "button" }
    var isFramed: Bool { props["frame"] != nil }

    /// A form with its own Cancel is a page of its own, that a sent action leaves.
    var cancels: Bool {
        !asksApart && (fields["on"]?["tap"]?["do"]?.stringValue == ActionPlan.dismiss || children.contains(where: \.cancels))
    }

    var rowProp: String? { Self.rowProps[type] }

    var rowIDs: [String]? {
        if isTranscript { return children.map(\.id) }
        guard let rowProp else { return nil }
        return (props[rowProp]?.arrayValue ?? []).compactMap { $0["id"]?.stringValue }
    }

    func index(_ id: String) -> Int? {
        children.firstIndex { $0.id == id }
    }

    func touch() {
        var node: ScreenNode? = self
        while let at = node {
            at.drawn = nil
            node = at.parent
        }
    }

    var json: JSONValue {
        var out = fields
        out["id"] = .string(id)
        out["type"] = .string(type)
        if !props.isEmpty { out["props"] = .object(props) }
        if !children.isEmpty { out["children"] = .array(children.map(\.json)) }
        return .object(out)
    }
}

final class ScreenTree {
    private(set) var root: ScreenNode?
    private(set) var nodes: [String: ScreenNode] = [:]
    private(set) var state: JSONValue?
    private(set) var meta: JSONValue?
    var fetch: [String: [String]] = [:]

    init(reset: JSONValue) throws {
        root = try ScreenNode(reset["tree"])
        state = Self.present(reset["state"])
        meta = Self.present(reset["meta"])
        keep(root!, under: nil)
    }

    private static func present(_ value: JSONValue?) -> JSONValue? {
        value == .null ? nil : value
    }

    func keep(_ node: ScreenNode, under parent: ScreenNode?) {
        node.parent = parent
        nodes[node.id] = node
        for child in node.children { keep(child, under: node) }
    }

    func forget(_ node: ScreenNode) {
        if nodes[node.id] === node { nodes[node.id] = nil }
        for child in node.children { forget(child) }
    }

    func drop(_ node: ScreenNode) {
        node.touch()
        node.parent?.children.removeAll { $0 === node }
        forget(node)
    }

    func want(_ list: String, _ id: String) {
        if fetch[list]?.contains(id) != true { fetch[list, default: []].append(id) }
    }

    func pruneFetch() {
        fetch = fetch.mapValues { $0.filter { nodes[$0] != nil } }.filter { !$0.value.isEmpty }
    }

    func row(of node: ScreenNode) -> (list: ScreenNode, row: ScreenNode)? {
        var at = node
        while let parent = at.parent {
            if parent.isTranscript { return (parent, at) }
            at = parent
        }
        return nil
    }

    func apply(_ ops: [ScreenOp]) throws {
        var tails: [(ScreenNode, String)] = []
        var at = 0
        while at < ops.count {
            let op = ops[at]
            var next = at + 1
            if let parent = op.parent, let list = nodes[parent], list.isTranscript {
                while next < ops.count, ops[next].parent == parent { next += 1 }
                try place(ops[at..<next], in: list)
            } else {
                try apply(op)
            }
            if op.op == "trim", let list = op.id.flatMap({ nodes[$0] }), let first = op.first { tails.append((list, first)) }
            at = next
        }
        for (list, first) in tails { closeGap(list, first: first) }
        guard let root, nodes[root.id] === root else { throw PatchProblem("the patch leaves no root") }
    }

    func apply(_ op: ScreenOp) throws {
        switch op.op {
        case "state":
            state = Self.present(op.node)
            root?.forEach { $0.drawn = nil }
            return
        case "meta":
            meta = Self.present(op.node)
            return
        case "insert", "move":
            return try placeOne(op)
        case "trim": return
        case "set", "append", "remove", "rows", "changed", "gone": break
        default: throw PatchProblem("unknown op \(op.op)")
        }
        guard let node = op.id.flatMap({ nodes[$0] }) else { return }
        node.touch()
        switch op.op {
        case "set": try set(node, op)
        case "append":
            guard let prop = op.prop, let text = node.props[prop]?.stringValue else { throw PatchProblem("append to a prop that is not text in \(node.id)") }
            node.props[prop] = .string(text + (op.tail ?? ""))
        case "remove": drop(node)
        case "rows": try rows(node, op)
        case "changed":
            for id in op.ids ?? [] where nodes[id]?.parent === node { want(node.id, id) }
        default:
            for id in op.ids ?? [] {
                if let row = nodes[id], row.parent === node { drop(row) }
            }
        }
    }

    private func set(_ node: ScreenNode, _ op: ScreenOp) throws {
        if let whole = op.node {
            let next = try ScreenNode(whole)
            guard next.type == node.type else { throw PatchProblem("\(node.id) changed its type") }
            if let rowProp = node.rowProp { next.props[rowProp] = node.props[rowProp] }
            node.fields = next.fields
            node.props = next.props
            return
        }
        for (name, value) in op.props ?? [:] { node.props[name] = Self.present(value) }
        for (name, value) in op.fields ?? [:] { node.fields[name] = Self.present(value) }
    }

    private func rows(_ node: ScreenNode, _ op: ScreenOp) throws {
        guard let prop = op.prop, var rows = node.props[prop]?.arrayValue else { throw PatchProblem("\(node.id) has no rows") }
        for change in op.rows ?? [] { try RowChange.apply(change, to: &rows) }
        if let total = op.total, total != rows.count { throw PatchProblem("\(node.id) has \(rows.count) rows, not \(total)") }
        node.props[prop] = .array(rows)
    }

    private func placeOne(_ op: ScreenOp) throws {
        guard let parentID = op.parent else {
            let next = try ScreenNode(op.node)
            nodes = [:]
            root = next
            return keep(next, under: nil)
        }
        guard let parent = nodes[parentID] else { return }
        let node: ScreenNode
        if op.op == "insert" {
            node = try ScreenNode(op.node)
        } else if let held = op.id.flatMap({ nodes[$0] }) {
            node = held
        } else {
            throw PatchProblem("unknown node \(op.id ?? "")")
        }
        var above: ScreenNode? = parent
        while let at = above {
            guard at !== node else { throw PatchProblem("\(node.id) cannot move into itself") }
            above = at.parent
        }
        if let held = nodes[node.id] { drop(held) }
        var at = parent.children.count
        if let before = op.before {
            guard let index = parent.index(before) else { throw PatchProblem("\(before) is not in \(parentID)") }
            at = index
        }
        parent.children.insert(node, at: at)
        keep(node, under: parent)
        node.touch()
    }
}

extension ScreenNode {
    var form: ScreenNode? {
        type == "form" ? self : parent?.form
    }

    func forEach(_ visit: (ScreenNode) -> Void) {
        visit(self)
        for child in children { child.forEach(visit) }
    }
}

enum RowChange {
    static func apply(_ change: JSONValue, to rows: inout [JSONValue]) throws {
        let row = change["row"]
        guard let id = change["id"]?.stringValue ?? row?["id"]?.stringValue else { throw PatchProblem("a row change without an id") }
        let at = rows.firstIndex { $0["id"]?.stringValue == id }
        func place(_ row: JSONValue) throws {
            guard let before = change["before"]?.stringValue, !before.isEmpty else { return rows.append(row) }
            guard let index = rows.firstIndex(where: { $0["id"]?.stringValue == before }) else { throw PatchProblem("unknown row \(before)") }
            rows.insert(row, at: index)
        }
        switch (change["op"]?.stringValue, at) {
        case ("insert", nil):
            guard let row else { throw PatchProblem("an insert without a row") }
            try place(row)
        case ("insert", let at?):
            rows.remove(at: at)
            try place(row ?? .null)
        case ("remove", let at?): rows.remove(at: at)
        case ("move", let at?): try place(rows.remove(at: at))
        case ("set", let at?):
            guard let row else { throw PatchProblem("a set without a row") }
            rows[at] = row
        case ("patch", let at?):
            guard case .object(var fields) = rows[at] else { throw PatchProblem("row \(id) is not an object") }
            for (name, value) in change["props"]?.objectValue ?? [:] where name != "id" { fields[name] = value == .null ? nil : value }
            rows[at] = .object(fields)
        default: throw PatchProblem("cannot change row \(id)")
        }
    }
}
