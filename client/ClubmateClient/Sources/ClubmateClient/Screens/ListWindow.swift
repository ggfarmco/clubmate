import ClubmateProtocol

extension ScreenTree {
    func place(_ ops: ArraySlice<ScreenOp>, in list: ScreenNode) throws {
        list.touch()
        var rows: [(op: ScreenOp, node: ScreenNode?)] = []
        for op in ops {
            let node: ScreenNode
            if op.op == "insert" {
                node = try ScreenNode(op.node)
                if let held = nodes[node.id] { drop(held) }
            } else {
                guard op.op == "move", let id = op.id else { throw PatchProblem("\(op.op) names a list as its parent") }
                if let held = nodes[id] {
                    drop(held)
                    node = held
                } else {
                    node = ScreenNode(id: id, type: "text")
                    node.missing = true
                }
            }
            rows.append((op, node))
        }
        func put(_ row: Int, at index: Int) {
            guard let node = rows[row].node else { return }
            list.children.insert(node, at: index)
            keep(node, under: list)
            if node.missing { want(list.id, node.id) }
            rows[row].node = nil
        }
        for (row, op) in rows.map(\.op).enumerated() {
            if let before = op.before {
                if let at = list.index(before) { put(row, at: at) }
            } else if list.end {
                put(row, at: list.children.count)
            }
        }
        for row in rows.indices.reversed() where rows[row].node != nil {
            if let after = rows[row].op.after {
                if let at = list.index(after) { put(row, at: at + 1) }
            } else if list.start {
                put(row, at: 0)
            }
        }
    }

    func closeGap(_ list: ScreenNode, first: String) {
        let above = list.props["above"]?.stringValue
        if let at = list.index(first), at > 0, list.children[at - 1].id != above { cut(list, to: at..<list.children.count) }
        if list.children.first?.id == first { list.start = above == nil }
    }

    func cut(_ list: ScreenNode, to kept: Range<Int>) {
        guard kept != list.children.indices else { return }
        for (at, row) in list.children.enumerated() where !kept.contains(at) { forget(row) }
        list.start = list.start && kept.lowerBound == 0
        list.end = list.end && kept.upperBound == list.children.count
        list.children = Array(list.children[kept])
        list.touch()
    }

    func add(_ page: RowsAnswer, to list: ScreenNode, before: Bool) throws {
        let rows = try page.rows.map { try ScreenNode($0) }
        for row in rows {
            if let held = nodes[row.id] { drop(held) }
            keep(row, under: list)
        }
        list.children.insert(contentsOf: rows, at: before ? 0 : list.children.count)
        if before { list.start = page.start ?? false } else { list.end = page.end ?? false }
        list.touch()
    }

    func replace(_ page: RowsAnswer, in list: ScreenNode) throws {
        for row in try page.rows.map({ try ScreenNode($0) }) {
            guard let at = list.index(row.id) else { continue }
            forget(list.children[at])
            list.children[at] = row
            keep(row, under: list)
        }
        let gone = page.gone ?? []
        for id in gone {
            if let row = nodes[id], row.parent === list { drop(row) }
        }
        let answered = Set((page.ids ?? []) + gone)
        fetch[list.id]?.removeAll { answered.contains($0) }
        if fetch[list.id]?.isEmpty == true { fetch[list.id] = nil }
        list.touch()
    }

    func outgrown(_ page: RowsAnswer, by newer: [ScreenOp], in list: ScreenNode) -> Bool {
        let came = Set(page.ids ?? [])
        func near(_ id: String?, atEdge: Bool) -> Bool { id.map { came.contains($0) } ?? atEdge }
        return newer.contains { op in
            guard op.op == "insert" || op.op == "move", op.parent == list.id, let id = op.id ?? op.node?["id"]?.stringValue else { return false }
            if came.contains(id) { return true }
            return nodes[id] == nil && (near(op.before, atEdge: page.end == true) || near(op.after, atEdge: page.start == true))
        }
    }

    func replay(_ newer: [ScreenOp], on page: RowsAnswer, in list: ScreenNode) throws {
        let came = Set(page.rows.compactMap { $0["id"]?.stringValue })
        let named = Set(page.ids ?? [])
        for op in newer {
            if op.op == "changed" || op.op == "gone" {
                guard op.id == list.id else { continue }
                for id in op.ids ?? [] where named.contains(id) && list.index(id) != nil { want(list.id, id) }
                continue
            }
            guard let at = op.op == "insert" || op.op == "move" ? op.parent : op.id, let node = nodes[at], let held = row(of: node), held.list === list, came.contains(held.row.id) else { continue }
            try apply(op)
        }
    }
}
