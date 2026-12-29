import ClubmateProtocol

struct Fingerprints: Sendable, Equatable {
    static let state = "state"
    static let meta = "meta"

    var parts: [String: String] = [:]
    var rows: [String: [String: String]] = [:]

    mutating func learn(_ marks: ScreenMarks?) {
        guard let marks else { return }
        parts.merge(marks.parts ?? [:]) { $1 }
        for (list, marks) in marks.rows ?? [:] { rows[list, default: [:]].merge(marks) { $1 } }
    }

    func have(_ tree: ScreenTree) -> ScreenHave? {
        guard let root = tree.root, parts[root.id] != nil else { return nil }
        let held = parts.filter { id, _ in
            tree.nodes[id] != nil || id == Self.meta || id == Self.state && tree.state != nil
        }
        var lists: [String: ScreenHave.List] = [:]
        for (id, node) in tree.nodes where held[id] != nil {
            guard let ids = node.rowIDs else { continue }
            let marks = rows[id] ?? [:]
            let stale = tree.fetch[id] ?? []
            let held = ids.map { ScreenHave.Row(id: $0, mark: stale.contains($0) ? "" : marks[$0] ?? "") }
            lists[id] = ScreenHave.List(rows: held, start: !node.isTranscript || node.start, end: !node.isTranscript || node.end)
        }
        return ScreenHave(parts: held, lists: lists)
    }

    mutating func prune(_ tree: ScreenTree) {
        parts = parts.filter { tree.nodes[$0.key] != nil || $0.key == Self.state || $0.key == Self.meta }
        rows = rows.filter { tree.nodes[$0.key] != nil }
        for (list, marks) in rows {
            guard let ids = tree.nodes[list]?.rowIDs, marks.count > ids.count else { continue }
            let held = Set(ids)
            rows[list] = marks.filter { held.contains($0.key) }
        }
    }
}
