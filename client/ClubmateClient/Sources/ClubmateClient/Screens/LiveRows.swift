import ClubmateProtocol

extension LiveScreen {
    private static let page = 50
    private static let maxAsked = 500
    private static let maxHeld = 1000

    private struct Outdated: Error {}

    func more(_ id: String, _ edge: PageEdge) async {
        guard paging.insert(id).inserted else { return }
        defer { paging.remove(id) }
        let older = edge == .older
        while let list = copy?.tree.nodes[id], list.isTranscript, !(older ? list.start : list.end), let from = (older ? list.children.first : list.children.last)?.id {
            var placed = false
            do {
                try await page(id, before: older ? from : nil, after: older ? nil : from, count: Self.page) { tree, page, newer in
                    guard let list = tree.nodes[id], (older ? list.children.first : list.children.last)?.id == from, !tree.outgrown(page, by: newer, in: list) else { return false }
                    try tree.add(page, to: list, before: older)
                    placed = true
                    return true
                }
            } catch {
                return
            }
            guard placed else { continue }
            if let list = copy?.tree.nodes[id], list.children.count > Self.maxHeld {
                let extra = list.children.count - Self.maxHeld
                copy?.tree.cut(list, to: older ? 0..<Self.maxHeld : extra..<list.children.count)
                copy?.prune()
            }
            keep()
            return draw()
        }
    }

    func fetchMissing(all: Bool) {
        guard let tree = copy?.tree else { return }
        if all {
            for list in tree.nodes.values where list.isTranscript {
                guard let above = list.props["above"]?.stringValue, let last = list.index(above) else { continue }
                unchecked[list.id] = list.children[...last].map(\.id)
            }
        }
        guard !refreshing, nextMissing() != nil else { return }
        refreshing = true
        Task {
            defer { refreshing = false }
            while let copy, let sub, let (id, ids) = nextMissing() {
                let marks = copy.marks.rows[id] ?? [:]
                let asked = Array(ids.prefix(Self.maxAsked))
                let have = marks.filter { mark in asked.contains(mark.key) && copy.tree.nodes[mark.key]?.missing == false }
                do {
                    try await page(id, ids: asked, have: have) { tree, page, _ in
                        let answered = Set((page.ids ?? []) + (page.gone ?? []))
                        guard !answered.isEmpty, let list = tree.nodes[id] else { throw Outdated() }
                        unchecked[id]?.removeAll { answered.contains($0) }
                        try tree.replace(page, in: list)
                        return true
                    }
                } catch {
                    if self.sub == sub || self.sub == nil { return }
                    continue
                }
                keep()
                draw()
            }
        }
    }

    private func nextMissing() -> (String, [String])? {
        for lists in [copy?.tree.fetch ?? [:], unchecked] {
            if let (id, ids) = lists.first(where: { !$0.value.isEmpty && copy?.tree.nodes[$0.key] != nil }) { return (id, ids) }
        }
        return nil
    }

    private func page(_ list: String, before: String? = nil, after: String? = nil, ids: [String]? = nil, have: [String: String]? = nil, count: Int? = nil, put: (ScreenTree, RowsAnswer, [ScreenOp]) throws -> Bool) async throws {
        guard let line = workspace.line, let sub else { throw Outdated() }
        asking += 1
        defer {
            asking -= 1
            if asking == 0 { late = [] }
        }
        let page: RowsAnswer = try await line.call("ui.rows", RowsRequest(sub: sub, list: list, before: before, after: after, ids: ids, have: have, count: count))
        guard await reached(page.rev, on: sub), var copy else { throw Outdated() }
        let newer = late.filter { $0.rev > page.rev }
        let ops = newer.flatMap { $0.ops ?? [] }
        guard try put(copy.tree, page, ops), let node = copy.tree.nodes[list] else { return }
        try copy.tree.replay(ops, on: page, in: node)
        copy.marks.rows[list, default: [:]].merge(page.marks ?? [:]) { $1 }
        for frame in newer { copy.marks.learn(frame.marks) }
        copy.prune()
        self.copy = copy
    }
}
