import Foundation

import ClubmateProtocol

public struct ClosedGroup: Codable, Sendable, Equatable, Identifiable {
    public enum Kind: String, Codable, Sendable {
        case closed
        case older
        case board
        case jobs
        case other

        public init(from decoder: any Decoder) throws {
            self = Kind(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .other
        }
    }

    public struct Row: Codable, Sendable, Equatable, Identifiable {
        public let key: String
        public let label: String
        public let count: Int
        public var graph: Bool?
        public var changed: String?

        public var id: String { key }
    }

    public let key: String
    public let kind: Kind
    public let label: String
    public let count: Int
    public var rows: [Row]?
    public var runs: [String]?

    public var id: String { key }

    var pageKeys: [String] {
        kind == .older ? [key] : (rows ?? []).map(\.key)
    }

    func stamp(_ key: String) -> ClosedPage.Stamp {
        guard let row = rows?.first(where: { $0.key == key }) else { return ClosedPage.Stamp(count: count) }
        return ClosedPage.Stamp(count: row.count, changed: row.changed)
    }
}

public struct ClosedGroups: Codable, Sendable, Equatable {
    static let olderKey = "older"

    public var groups: [ClosedGroup] = []
    public var sent = false

    public init() {}

    func applying(_ reply: JSONValue) throws -> ClosedGroups {
        var next = ClosedGroups()
        guard let keys = try reply["closedKeys"].flatMap({ $0 == .null ? nil : try $0.decode([String].self) }) else {
            let count = reply["olderCount"]?.numberValue.map { Int($0) } ?? 0
            if count > 0 { next.groups = [ClosedGroup(key: Self.olderKey, kind: .older, label: AgentsTree.olderTitle, count: count)] }
            return next
        }
        let fresh = try reply["closedGroups"].flatMap { $0 == .null ? nil : try $0.decode([ClosedGroup].self) } ?? []
        let known = Dictionary(((sent && reply["delta"]?.boolValue == true ? groups : []) + fresh).map { ($0.key, $0) }, uniquingKeysWith: { $1 })
        next.sent = true
        next.groups = keys.compactMap { known[$0] }
        return next
    }

    func group(of row: String) -> ClosedGroup? {
        groups.first { $0.key == row || $0.rows?.contains { $0.key == row } == true }
    }
}

public struct ClosedPage: Sendable, Equatable {
    struct Stamp: Sendable, Equatable {
        var count: Int
        var changed: String?
    }

    struct Request: Sendable, Equatable {
        let before: String?
        let limit: Int
        let generation: Int
    }

    static let most = 100

    public private(set) var rows: [AgentSession] = []
    public private(set) var total: Int?
    public private(set) var error: String?
    public private(set) var loading = false
    private(set) var wanted: Int
    private(set) var stamp: Stamp
    private var fetched: [AgentSession] = []
    private var next: String?
    private var got = 0
    private var ended = false
    private var generation = 0

    init(wanted: Int, stamp: Stamp) {
        self.wanted = wanted
        self.stamp = stamp
    }

    var waits: Bool { loading && got < wanted && (rows.isEmpty || got > 0) }

    private var full: Bool { ended || got >= wanted }

    mutating func begin() -> Bool {
        guard !loading else { return false }
        loading = true
        error = nil
        return true
    }

    mutating func end(_ error: String? = nil) {
        loading = false
        self.error = error
    }

    func request() -> Request? {
        full ? nil : Request(before: next, limit: min(wanted - got, Self.most), generation: generation)
    }

    mutating func take(_ page: [AgentSession], next: String?, count: Int?, for request: Request) {
        guard request.generation == generation else { return }
        let known = Set(fetched.map(\.id))
        fetched += page.filter { !known.contains($0.id) }
        self.next = next
        got += request.limit
        ended = next == nil
        if full { (rows, total) = (fetched, count) }
    }

    mutating func want(_ more: Int) {
        wanted += more
    }

    mutating func fold(to first: Int) {
        wanted = first
    }

    mutating func reload(_ stamp: Stamp) {
        self.stamp = stamp
        (fetched, next, got, ended) = ([], nil, 0, false)
        generation += 1
    }

    mutating func update(_ row: AgentSession) {
        if let i = rows.firstIndex(where: { $0.id == row.id }) { rows[i] = row }
        if let i = fetched.firstIndex(where: { $0.id == row.id }) { fetched[i] = row }
    }
}

public struct ClosedRows: Sendable, Equatable {
    struct Picked: Sendable, Equatable {
        let id: String
        let row: String
        var rows: [AgentSession] = []
    }

    static let runPrefix = "run:"

    var pages: [String: ClosedPage] = [:]
    var more: [String: Int] = [:]
    var picked: Picked?

    public init() {}

    static func first(_ kind: ClosedGroup.Kind, sent: Bool) -> Int {
        guard sent else { return AgentsTree.olderPage }
        return kind == .board || kind == .other ? .max : 10
    }

    static let cards = 25
    static let batch = 25

    func session(_ id: String) -> AgentSession? {
        pages.values.lazy.compactMap { $0.rows.first { $0.id == id } }.first ?? picked?.rows.first { $0.id == id }
    }
}

public struct ClosedLine: Sendable, Equatable, Identifiable {
    public enum Icon: Sendable, Equatable {
        case card
        case graph
        case job
    }

    public enum Content: Sendable, Equatable {
        case fold(label: String, icon: Icon, count: Int, open: Bool)
        case session(SessionRowItem, label: String?, time: String?, step: Bool)
        case more(left: Int, batch: Int)
        case loading
        case failed(String)
    }

    public let key: String
    public let id: String
    public let depth: Int
    public let content: Content

    var session: String? {
        guard case .session(let item, _, _, _) = content else { return nil }
        return item.node.id
    }
}

struct ClosedEntry {
    let id: String
    let heading: String?
    var nodes: [SessionNode]

    static func list(_ nodes: [SessionNode], kind: ClosedGroup.Kind) -> [ClosedEntry] {
        var out: [ClosedEntry] = []
        var runs: [String: Int] = [:]
        for node in nodes {
            guard kind == .jobs, let run = node.session.run?.id, let time = node.session.closedTime else {
                out.append(ClosedEntry(id: node.id, heading: nil, nodes: [node]))
                continue
            }
            if let i = runs[run] {
                out[i].nodes.append(node)
            } else {
                runs[run] = out.count
                out.append(ClosedEntry(id: ClosedRows.runPrefix + run, heading: time, nodes: [node]))
            }
        }
        return out
    }
}

struct ClosedBody: Sendable, Equatable {
    let group: ClosedGroup
    let sent: Bool
    let own: [SessionNode]
    let emptied: [SessionNode]
    let rows: ClosedRows
    let latest: [String: AgentSession]

    private struct Folds {
        let expanded: Set<String>
        let folded: Set<String>
        let unfolded: Set<String>
    }

    func lines(expanded: Set<String>, folded: Set<String>, unfolded: Set<String>) -> [ClosedLine] {
        let folds = Folds(expanded: expanded, folded: folded, unfolded: unfolded)
        switch group.kind {
        case .closed:
            let shown = ClosedRows.first(.closed, sent: sent) + (rows.more[group.key] ?? 0)
            return cut(ClosedEntry.list(own, kind: .closed), shown: shown, total: own.count, key: group.key, depth: 0, folds: folds)
        case .older:
            return page(group.key, depth: 0, folds: folds)
        case .board, .jobs, .other:
            let all = group.rows ?? []
            let first = group.kind == .board ? ClosedRows.cards + (rows.more[group.key] ?? 0) : all.count
            let shown = all.prefix(first) + all.dropFirst(first).filter { $0.key == rows.picked?.row }
            return shown.flatMap { row in
                let open = unfolded.contains(row.key)
                let icon: ClosedLine.Icon = group.kind == .board ? .card : row.graph == true ? .graph : .job
                return [ClosedLine(key: row.key, id: row.key, depth: 0, content: .fold(label: row.label, icon: icon, count: row.count, open: open))] + (open ? page(row.key, depth: 1, folds: folds) : [])
            } + more(all.count - shown.count, key: group.key, depth: 0) + emptied.map { line($0, key: group.key, depth: 0) }
        }
    }

    private func page(_ key: String, depth: Int, folds: Folds) -> [ClosedLine] {
        guard let page = rows.pages[key] else { return [status(.loading, key: key, depth: depth)] }
        let entries = ClosedEntry.list(nodes(page.rows, key: key), kind: group.kind)
        var out = cut(entries, shown: page.wanted, total: page.wanted == .max ? 0 : page.total ?? 0, key: key, depth: depth, folds: folds)
        guard let wait = page.error.map(ClosedLine.Content.failed) ?? (page.waits ? .loading : nil) else { return out }
        if case .more = out.last?.content { out.removeLast() }
        out.append(status(wait, key: key, depth: depth))
        return out
    }

    private func nodes(_ sessions: [AgentSession], key: String) -> [SessionNode] {
        AgentSession.trees(sessions.filter { !$0.hidden }).filter { node in
            guard let live = latest[node.id] else { return true }
            return sent && live.isClosed && live.closedRow == node.session.closedRow
        }.map { $0.restyled(latest) }
    }

    private func cut(_ entries: [ClosedEntry], shown: Int, total: Int, key: String, depth: Int, folds: Folds) -> [ClosedLine] {
        var list = Array(entries.prefix(shown))
        if let picked = rows.picked, picked.row == key, !list.contains(where: { $0.nodes.contains { $0.id == picked.id } }) {
            let late = entries.dropFirst(shown) + ClosedEntry.list(nodes(picked.rows, key: key), kind: group.kind)
            if let entry = late.first(where: { $0.nodes.contains { $0.id == picked.id } }) { list.append(entry) }
        }
        return list.flatMap { lines($0, key: key, depth: depth, folds: folds) } + more(total - list.count, key: key, depth: depth)
    }

    private func lines(_ entry: ClosedEntry, key: String, depth: Int, folds: Folds) -> [ClosedLine] {
        guard let heading = entry.heading else { return entry.nodes.flatMap { sessions($0, key: key, depth: depth, folds: folds) } }
        let open = folds.unfolded.contains(entry.id)
        return [ClosedLine(key: entry.id, id: entry.id, depth: depth, content: .fold(label: heading, icon: .graph, count: entry.nodes.count, open: open))]
            + (open ? entry.nodes.flatMap { sessions($0, key: key, depth: depth + 1, folds: folds, timed: false) } : [])
    }

    private func sessions(_ node: SessionNode, key: String, depth: Int, folds: Folds, timed: Bool = true) -> [ClosedLine] {
        node.rows(expanded: folds.expanded, folded: folds.folded).map { item in
            let root = item.depth == 0
            return ClosedLine(key: key, id: key + "/" + item.id, depth: depth + item.depth, content: .session(item, label: root ? node.session.closedLabel : nil, time: root && timed ? node.session.closedTime : nil, step: group.kind == .board))
        }
    }

    private func line(_ node: SessionNode, key: String, depth: Int) -> ClosedLine {
        ClosedLine(key: key, id: key + "/" + node.id, depth: depth, content: .session(SessionRowItem(node: node, depth: 0, expanded: false, hidden: 0), label: nil, time: nil, step: false))
    }

    private func more(_ left: Int, key: String, depth: Int) -> [ClosedLine] {
        left > 0 ? [status(.more(left: left, batch: sent ? ClosedRows.batch : AgentsTree.olderPage), key: key, depth: depth)] : []
    }

    private func status(_ content: ClosedLine.Content, key: String, depth: Int) -> ClosedLine {
        ClosedLine(key: key, id: "more:" + key, depth: depth, content: content)
    }
}
