import Foundation

import ClubmateProtocol

struct Drawn {
    var node: SDUINode?
    var moves = false
    var ticks = false
}

struct Materialiser {
    private static let numbers: Set<String> = ["progress.value", "progress.total"]
    private static let switches: Set<String> = ["toggle.value"]
    private static let confirming: Set<String> = ["button", "request.land"]
    private static let offlineMarked: Set<String> = ["button", "form", "toggle", "select", "choice", "textField"]
    static let folding = ["items", "rows", "dock", "stops", "days", "children"]

    let tree: ScreenTree
    let local: LocalState
    /// Adds the parts of a long tree to its rows.
    let assemble: (inout [String: JSONValue]) -> Void
    let overlay: [String: [JSONValue]]
    let problems: [String: String]
    /// The forms whose text is on its way to the core.
    let sending: Set<String>
    var scope: ExpressionScope

    init(tree: ScreenTree, local: LocalState, assemble: @escaping (inout [String: JSONValue]) -> Void = { _ in }, overlay: [String: [JSONValue]] = [:], problems: [String: String] = [:], sending: Set<String> = [], env: ScreenEnv, now: Date) {
        self.tree = tree
        self.local = local
        self.assemble = assemble
        self.overlay = overlay
        self.problems = problems
        self.sending = sending
        scope = ExpressionScope(state: local.values(tree.state), env: env, now: now)
        scope.fields = { id in local.fields[id] ?? tree.holder(of: id).flatMap { ScreenField.value(id, on: $0) } }
    }

    func draw() -> SDUINode? {
        tree.root.flatMap { draw($0, root: true).node }
    }

    static func refresh(_ node: ScreenNode, ticking: Bool = false) {
        // A node with nothing drawn was touched: what is under it can still be drawn from the old values.
        if let drawn = node.drawn, !(ticking ? drawn.ticks : drawn.moves) { return }
        node.drawn = nil
        for child in node.children { refresh(child, ticking: ticking) }
    }

    static func forget(_ node: ScreenNode) {
        node.drawn = nil
        node.children.forEach(forget)
    }

    private func draw(_ node: ScreenNode, root: Bool = false) -> Drawn {
        if let drawn = node.drawn { return drawn }
        var out = Drawn()
        defer { node.drawn = out }
        guard !node.missing else { return out }
        func value(_ ast: JSONValue) -> JSONValue {
            out.moves = true
            guard let expression = Expression(ast) else { return .null }
            out.ticks = out.ticks || expression.ticks
            return expression.value(in: scope)
        }
        if !root, let shown = node.fields["showIf"], value(shown).boolValue != true { return out }
        var props = node.props
        for (prop, ast) in node.fields["bind"]?.objectValue ?? [:] {
            let bound = value(ast)
            if Self.fits(bound, prop, of: node.type) { props[prop] = bound }
        }
        ScreenField.put(local.fields, on: node, into: &props)
        if node.type == "tree", node.id == TreePart.tree { assemble(&props) }
        overlay[node.id]?.forEach { Self.lay($0, over: &props) }
        fold(node, &props)
        if node.type == "tree" { RowRules.tagged(&props) }
        if let sort = local.sort[node.id], node.type == "table" { TableSort.apply(sort, to: &props) }
        act(node, &props, value)
        if let tally = props["tally"] {
            out.moves = true
            props["text"] = .string(FormWords.tally(tally) { scope.fields($0) })
        }
        if node.type == "screen", let fallback = node.fields["fallback"] { props["fallback"] = fallback }
        if node.type == "header", let form = node.form, case .object(var state)? = props["state"], state["idle"]?.boolValue == true {
            out.moves = true
            if ScreenField.typed(local.fields, in: form) {
                let goes = sending.contains(form.id)
                state.merge(["text": .string(goes ? UIFormSave.verb : "not saved"), "idle": .bool(false), "unsaved": .bool(!goes)]) { $1 }
                props["state"] = .object(state)
            }
        }
        if node.isTranscript {
            if !node.start { props["hasBefore"] = .bool(true) }
            if !node.end { props["hasAfter"] = .bool(true) }
        }
        var children: [SDUINode] = []
        children.reserveCapacity(node.children.count)
        for child in node.children {
            let drawn = draw(child)
            out.moves = out.moves || drawn.moves
            out.ticks = out.ticks || drawn.ticks
            if let node = drawn.node { children.append(node) }
        }
        if let folds = props["folds"] { props["folds"] = FormWords.folded(folds, over: children.last) }
        if node.type == "form" { children = FormWords.changes(in: children) }
        if let problem = problems[node.id], node.type != "form" {
            props["error"] = .string(problem)
        } else if let problem = problems[node.id] {
            // The buttons stay the last row: a sheet keeps that row in sight.
            let buttons = children.last.map { $0.type == "stack" && $0.children.contains { $0.type == "button" } } == true
            children.insert(Self.row(of: problem), at: children.count - (buttons ? 1 : 0))
        }
        out.node = SDUINode(type: node.type, id: node.id, props: props, children: children)
        return out
    }

    private static func row(of problem: String) -> SDUINode {
        SDUINode(type: "stack", id: SDUINode.formProblem, props: ["direction": .string("horizontal")], children: [
            SDUINode(type: "text", id: "form.problem/key", props: ["text": .string(""), "style": .string("muted")]),
            SDUINode(type: "text", id: "form.problem/text", props: ["text": .string(problem), "tone": .string("danger")]),
        ])
    }

    static func fits(_ value: JSONValue, _ prop: String, of type: String) -> Bool {
        switch value {
        case .bool: prop == "disabled" || switches.contains("\(type).\(prop)")
        case .number: numbers.contains("\(type).\(prop)")
        case .string: prop != "disabled" && !switches.contains("\(type).\(prop)") && !numbers.contains("\(type).\(prop)")
        default: false
        }
    }

    private static func lay(_ op: JSONValue, over props: inout [String: JSONValue]) {
        if op["op"]?.stringValue == "set" {
            for (name, value) in op["props"]?.objectValue ?? [:] { props[name] = value == .null ? nil : value }
            return
        }
        guard let prop = op["prop"]?.stringValue, var rows = props[prop]?.arrayValue else { return }
        for change in op["rows"]?.arrayValue ?? [] { try? RowChange.apply(change, to: &rows) }
        props[prop] = .array(rows)
    }

    private func act(_ node: ScreenNode, _ props: inout [String: JSONValue], _ value: (JSONValue) -> JSONValue) {
        guard let on = node.fields["on"]?.objectValue else {
            if node.type == "button" || node.type == "form" || node.type == "choice", let action = props["action"]?.stringValue, action != ActionPlan.dismiss, props["offline"] == nil { props["offline"] = .string("refuse") }
            return
        }
        let keys = ScreenNode.rowProps[node.type] == nil ? ["tap", "submit", "change"] : ["select"]
        guard let key = keys.first(where: { on[$0] != nil }), let action = on[key] else { return }
        let event = ActionPlan.event(in: action)
        if Self.offlineMarked.contains(node.type), let offline = action["offline"] ?? event.map({ $0["offline"] ?? .string("refuse") }) { props["offline"] = offline }
        if props["action"] == nil { props["action"] = .string(event?["action"]?.stringValue ?? (action["do"]?.stringValue == ActionPlan.dismiss ? ActionPlan.dismiss : key)) }
        guard Self.confirming.contains(node.type), let confirm = event?["confirm"] else { return }
        if let text = ActionPlan.place(confirm, value).stringValue, !text.isEmpty { props["confirm"] = .string(text) }
    }

    static func asks(_ type: String) -> Bool {
        confirming.contains(type)
    }

    private func fold(_ node: ScreenNode, _ props: inout [String: JSONValue]) {
        if node.type == "repos" {
            RepoDisclosure(node: node, choices: local.folds[node.id] ?? [:]).draw(&props)
            return
        }
        if let folds = local.folds[node.id] {
            for name in Self.folding {
                if let rows = props[name]?.arrayValue { props[name] = .array(rows.map { Self.fold($0, folds) }) }
            }
        }
        guard node.type == "table", let rows = props["rows"]?.arrayValue, rows.contains(where: { $0["hasChildren"]?.boolValue == true }) else { return }
        var hidden: Double?
        props["rows"] = .array(rows.compactMap { row in
            let depth = row["depth"]?.numberValue ?? 0
            if let above = hidden, depth > above { return nil }
            guard row["hasChildren"]?.boolValue == true, row["expanded"]?.boolValue != true else {
                hidden = nil
                return row
            }
            hidden = depth
            guard case .object(var closed) = row, let cells = closed["closed"] else { return row }
            closed["cells"] = cells
            return .object(closed)
        })
    }

    private static func fold(_ row: JSONValue, _ folds: [String: Bool]) -> JSONValue {
        guard case .object(var fields) = row else { return row }
        if let open = fields["id"]?.stringValue.flatMap({ folds[$0] }) { fields["expanded"] = .bool(open) }
        for name in folding {
            if let inner = fields[name]?.arrayValue { fields[name] = .array(inner.map { fold($0, folds) }) }
        }
        return .object(fields)
    }
}

enum TableSort {
    private enum Key {
        case number(Double)
        case text(String)
        case none
    }

    private final class Branch {
        let row: JSONValue
        let depth: Double
        let key: Key
        var children: [Branch] = []

        init(row: JSONValue, depth: Double, key: Key) {
            self.row = row
            self.depth = depth
            self.key = key
        }
    }

    private static let units: [String: Double] = ["kb": 1e3, "mb": 1e6, "gb": 1e9, "tb": 1e12, "k": 1e3, "m": 1e6, "g": 1e9]

    static func apply(_ sort: JSONValue, to props: inout [String: JSONValue]) {
        guard let column = sort["column"]?.stringValue, let rows = props["rows"]?.arrayValue,
              let at = props["columns"]?.arrayValue?.firstIndex(where: { $0["id"]?.stringValue == column }) else { return }
        let descending = sort["desc"]?.boolValue ?? false
        let top = Branch(row: .null, depth: -1, key: .none)
        var path = [top]
        for row in rows {
            let cells = row["cells"]?.arrayValue ?? []
            let branch = Branch(row: row, depth: row["depth"]?.numberValue ?? 0, key: cells.indices.contains(at) ? key(cells[at]) : .none)
            while path.count > 1, path[path.count - 1].depth >= branch.depth { path.removeLast() }
            path[path.count - 1].children.append(branch)
            path.append(branch)
        }
        var out: [JSONValue] = []
        func add(_ branches: [Branch]) {
            let grouped = branches.contains { $0.row["group"]?.boolValue == true }
            let sorted = grouped ? branches : branches.enumerated().sorted { left, right in
                let order = compare(left.element.key, right.element.key)
                return order == 0 ? left.offset < right.offset : descending ? order > 0 : order < 0
            }.map(\.element)
            for branch in sorted {
                out.append(branch.row)
                add(branch.children)
            }
        }
        add(top.children)
        props["rows"] = .array(out)
        props["sort"] = sort
    }

    private static func key(_ cell: JSONValue) -> Key {
        if let since = cell["since"]?.numberValue, since > 0 { return .number(-since) }
        if let values = cell["spark"]?["values"]?.arrayValue?.compactMap(\.numberValue), !values.isEmpty { return .number(values.reduce(0, +) / Double(values.count)) }
        guard let text = cell["text"]?.stringValue, !text.isEmpty else { return .none }
        let digits = text.prefix { $0.isASCII && ($0.isNumber || $0 == "." || $0 == "-") }
        guard let number = Double(digits) else { return .text(text) }
        let unit = text.dropFirst(digits.count).trimmingCharacters(in: .whitespaces).lowercased()
        if unit.isEmpty || unit == "%" { return .number(number) }
        return units[unit].map { .number(number * $0) } ?? .text(text)
    }

    private static func compare(_ left: Key, _ right: Key) -> Int {
        switch (left, right) {
        case (.number(let left), .number(let right)): left < right ? -1 : left > right ? 1 : 0
        case (.text(let left), .text(let right)): left.localizedStandardCompare(right).rawValue
        case (.none, .none): 0
        case (.none, _), (.number, .text): -1
        case (_, .none), (.text, .number): 1
        }
    }
}
