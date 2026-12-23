import Foundation

import ClubmateProtocol

public struct ListSection: Sendable, Equatable, Identifiable {
    public enum Kind: Sendable, Equatable {
        case needsYou
        case open
        case paused(Date?)
        case worktree(String)
        case runs
        case closed
        case closedGroup(String)
        case service
    }

    public let kind: Kind
    public let title: String?
    public let nodes: [SessionNode]
    public let count: Int
    let closed: ClosedBody?

    public static let inboxPrefix = "inbox"

    public init(kind: Kind, title: String?, nodes: [SessionNode]) {
        self.kind = kind
        self.title = title
        self.nodes = nodes
        count = nodes.count
        closed = nil
    }

    init(_ body: ClosedBody) {
        kind = .closedGroup(body.group.key)
        title = body.group.label
        nodes = []
        count = body.group.count
        closed = body
    }

    public var id: String {
        switch kind {
        case .needsYou: "inbox"
        case .open: "inbox-open"
        case .paused(let until): "paused-\(until.map { Int($0.timeIntervalSince1970) } ?? 0)"
        case .worktree(let key): "wt:" + key
        case .runs: "runs"
        case .closed: "closed"
        case .closedGroup(let key): key
        case .service: "service"
        }
    }

    public var mirrors: Bool {
        kind == .needsYou || kind == .open
    }

    public var folds: Bool {
        kind == .closed || kind == .service || closed != nil
    }

    public var worktree: String? {
        guard case .worktree = kind, nodes.first?.session.listGroupBoard != true else { return nil }
        return nodes.first?.session.worktree.nilIfEmpty
    }

    public func title(now: Date, calendar: Calendar = .autoupdatingCurrent) -> String? {
        guard case .paused(let until) = kind, let until else { return title }
        return "Paused until \(LimitWindow.clock(until, now: now, calendar: calendar))"
    }

    public func rows(expanded: Set<String>, folded: Set<String>, unfolded: Set<String>) -> [ListRow] {
        if folds, !unfolded.contains(id) { return [] }
        if mirrors {
            return nodes.flatMap { node in
                [ListRow(section: id, item: SessionRowItem(node: node, depth: 0, expanded: false, hidden: 0), place: node.place)]
                    + (node.session.isCardEntry ? node.children.map { ListRow(section: id, item: SessionRowItem(node: $0, depth: 1, expanded: false, hidden: 0), place: nil) } : [])
            }
        }
        return nodes.flatMap { $0.rows(expanded: expanded, folded: folded) }.map { ListRow(section: id, item: $0, place: nil) }
    }

    public func lines(expanded: Set<String>, folded: Set<String>, unfolded: Set<String>) -> [ClosedLine] {
        guard unfolded.contains(id) else { return [] }
        return closed?.lines(expanded: expanded, folded: folded, unfolded: unfolded) ?? []
    }
}

public struct ListRow: Sendable, Equatable, Identifiable {
    public let section: String
    public var item: SessionRowItem
    public let place: String?

    public init(section: String, item: SessionRowItem, place: String?) {
        self.section = section
        self.item = item
        self.place = place
    }

    public var id: String { section + "|" + item.id }
    public var session: String { item.node.id }
    public var selects: String {
        section.hasPrefix(ListSection.inboxPrefix) ? item.node.session.inboxTarget ?? item.id : item.id
    }
}

public struct LayoutEntry: Sendable, Hashable {
    public let id: String
    public let session: String?
}

public enum AgentsTree {
    public static func supported(_ sessions: [AgentSession]) -> Bool {
        guard sessions.contains(where: { $0.listGroupKey != nil }) else { return false }
        return sessions.contains { $0.inboxKey != nil } || !sessions.contains { $0.parentSession == nil && ($0.group == .needsInput || $0.group == .open) }
    }

    public static func sections(_ sessions: [AgentSession], closed closedGroups: ClosedGroups = ClosedGroups(), rows: ClosedRows = ClosedRows()) -> [ListSection] {
        let all = AgentSession.trees(sessions)
        var out: [ListSection] = []
        let inbox = all.flatMap(\.inboxed).sorted(by: SessionNode.inboxFirst)
        let needs = inbox.filter(\.session.inNeedsYou)
        let open = inbox.filter { !$0.session.inNeedsYou }
        if !needs.isEmpty { out.append(ListSection(kind: .needsYou, title: "Needs you", nodes: needs)) }
        if !open.isEmpty { out.append(ListSection(kind: .open, title: "Open", nodes: open)) }
        var closed: [SessionNode] = []
        var emptied: [SessionNode] = []
        let emptiedRuns = Set(closedGroups.groups.flatMap { $0.runs ?? [] })
        var service: [SessionNode] = []
        var paused: [Date?: [SessionNode]] = [:]
        var groups: [String: [SessionNode]] = [:]
        for listed in all {
            if emptiedRuns.contains(listed.id) {
                emptied.append(listed)
                continue
            }
            let root = listed.session.isRun ? listed.withoutClosedSteps : listed
            if root.session.isClosed {
                if root.children.count == listed.children.count || !root.children.isEmpty { closed.append(root) }
            } else if root.session.service {
                service.append(root)
            } else if root.session.inboxOnly {
                continue
            } else if root.session.group == .paused {
                paused[root.session.pausedUntil, default: []].append(root)
            } else {
                groups[root.groupKey, default: []].append(root)
            }
        }
        for until in paused.keys.sorted(by: { ($0 ?? .distantFuture) < ($1 ?? .distantFuture) }) {
            out.append(ListSection(kind: .paused(until), title: "Paused", nodes: (paused[until] ?? []).sorted(by: SessionNode.listedFirst)))
        }
        let runs = (groups.removeValue(forKey: runsGroup) ?? []).sorted(by: SessionNode.listedFirst)
        let worktrees = groups.map { key, nodes in (key: key, nodes: nodes.sorted(by: SessionNode.listedFirst)) }.sorted { $0.key < $1.key }
        for (key, nodes) in worktrees {
            let lone = worktrees.count == 1 && key == homeGroup && runs.isEmpty && !out.contains(where: \.mirrors)
            out.append(ListSection(kind: .worktree(key), title: lone ? nil : nodes[0].groupLabel, nodes: nodes))
        }
        if !runs.isEmpty { out.append(ListSection(kind: .runs, title: runs[0].session.listGroupLabel ?? runsTitle, nodes: runs)) }
        if !closedGroups.sent, !closed.isEmpty { out.append(ListSection(kind: .closed, title: SessionGroup.closed.title, nodes: closed.sorted(by: SessionNode.newerFirst))) }
        let latest = closedGroups.groups.isEmpty ? [:] : Dictionary(sessions.map { ($0.id, $0) }, uniquingKeysWith: { $1 })
        for group in closedGroups.groups {
            let own = group.kind == .closed ? closed.filter { $0.session.closedRow ?? group.key == group.key }.sorted(by: SessionNode.closedLater) : []
            out.append(ListSection(ClosedBody(group: group, sent: closedGroups.sent, own: own, emptied: group.runs == nil ? [] : emptied, rows: rows, latest: latest)))
        }
        if !service.isEmpty { out.append(ListSection(kind: .service, title: SessionGroup.service.title, nodes: service.sorted(by: SessionNode.newerFirst))) }
        return out
    }

    public static func layout(_ sections: [ListSection], expanded: Set<String>, folded: Set<String>, unfolded: Set<String>) -> [LayoutEntry] {
        sections.flatMap { section in
            [LayoutEntry(id: "#" + section.id, session: nil)]
                + section.rows(expanded: expanded, folded: folded, unfolded: unfolded).map { LayoutEntry(id: $0.id, session: $0.session) }
                + section.lines(expanded: expanded, folded: folded, unfolded: unfolded).map { LayoutEntry(id: $0.id, session: $0.session) }
        }
    }

    static let homeGroup = "0"
    static let runsGroup = "2"
    static let runsTitle = "Runs"
    public static let olderTitle = "Older"
    public static let olderPage = 30
}

extension AgentSession {
    var inboxOnly: Bool {
        (kind == GateEntry.kind || kind == CardEntry.kind) && inboxKey != nil && listGroupKey == nil
    }
}

extension SessionNode {
    var groupKey: String {
        groupKeyIfSent ?? "~"
    }

    private var groupKeyIfSent: String? {
        session.listGroupKey ?? children.compactMap(\.groupKeyIfSent).min()
    }

    var groupLabel: String {
        session.listGroupLabel ?? children.lazy.compactMap(\.groupLabelIfSent).first ?? session.worktreeName
    }

    private var groupLabelIfSent: String? {
        session.listGroupLabel ?? children.lazy.compactMap(\.groupLabelIfSent).first
    }

    var place: String? {
        if session.isRun, let label = children.lazy.compactMap(\.groupLabelIfSent).first { return label }
        return session.listGroupLabel ?? children.lazy.compactMap(\.groupLabelIfSent).first
    }

    var rowKey: String {
        session.listKey ?? children.compactMap(\.session.listKey).min() ?? ""
    }

    var inboxed: [SessionNode] {
        (session.inboxKey == nil ? [] : [self]) + children.flatMap(\.inboxed)
    }

    var withoutClosedSteps: SessionNode {
        SessionNode(session: session, children: children.filter { $0.session.closedRow == nil }, group: group, updatedAt: updatedAt, needsYouAt: needsYouAt)
    }

    func restyled(_ latest: [String: AgentSession]) -> SessionNode {
        SessionNode(session: latest[id] ?? session, children: children.map { $0.restyled(latest) }, group: group, updatedAt: updatedAt, needsYouAt: needsYouAt)
    }

    static func closedLater(_ a: SessionNode, _ b: SessionNode) -> Bool {
        a.updatedAt != b.updatedAt ? a.updatedAt > b.updatedAt : a.id > b.id
    }

    static func listedFirst(_ a: SessionNode, _ b: SessionNode) -> Bool {
        let (x, y) = (a.rowKey, b.rowKey)
        if x != y { return x < y }
        return a.session.createdAt != b.session.createdAt ? a.session.createdAt < b.session.createdAt : a.id < b.id
    }

    static func inboxFirst(_ a: SessionNode, _ b: SessionNode) -> Bool {
        switch (a.session.inboxKey, b.session.inboxKey) {
        case let (x?, y?) where x != y: x < y
        case (.some, nil): true
        case (nil, .some): false
        default: listedFirst(a, b)
        }
    }
}

public struct ListContent: Sendable, Equatable {
    public var sessions: [AgentSession]
    public var closed = ClosedGroups()
}

public struct ListHold: Sendable, Equatable {
    public private(set) var shown: ListContent?
    public private(set) var pill: String?

    public init() {}

    public var held: Bool { pill != nil }

    public mutating func offer(_ latest: ListContent, layout: (ListContent) -> (sections: [ListSection], entries: [LayoutEntry]), visible: Set<String>, onScreen: Bool) {
        guard let shown, onScreen else { return land(latest) }
        let before = layout(shown)
        let after = layout(latest)
        if before.entries == after.entries { return land(latest) }
        let first = before.entries.indices.first { $0 >= after.entries.count || before.entries[$0] != after.entries[$0] } ?? before.entries.count
        guard let last = before.entries.lastIndex(where: { visible.contains($0.id) }), first <= last else { return land(latest) }
        pill = Self.pill(before: before, after: after, known: Set(shown.sessions.map(\.id)))
    }

    public mutating func land(_ latest: ListContent) {
        shown = latest
        pill = nil
    }

    static func pill(before: (sections: [ListSection], entries: [LayoutEntry]), after: (sections: [ListSection], entries: [LayoutEntry]), known: Set<String>) -> String {
        let inbox = { (sections: [ListSection]) in Set(sections.filter { $0.kind == .needsYou }.flatMap { $0.nodes.map(\.id) }) }
        let needs = inbox(after.sections).subtracting(inbox(before.sections))
        let fresh = Set(after.entries.compactMap(\.session)).subtracting(known)
        let moved = Set(Set(before.entries).symmetricDifference(after.entries).compactMap(\.session)).subtracting(needs).subtracting(fresh)
        let parts = [(needs.count, "needs you"), (fresh.count, "new"), (moved.count, "moved")].filter { $0.0 > 0 }.map { "\($0.0) \($0.1)" }
        return parts.isEmpty ? "Show changes" : parts.joined(separator: " · ")
    }
}
