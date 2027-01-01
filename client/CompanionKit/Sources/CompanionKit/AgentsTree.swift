import Foundation

import ClubmateClient
import ClubmateProtocol
import ClubmateShared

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
    public let fold: String
    let closed: ClosedBody?

    public static let inboxPrefix = "inbox"

    public init(kind: Kind, title: String?, nodes: [SessionNode], fold: String = "") {
        self.kind = kind
        self.fold = fold
        self.title = title
        self.nodes = nodes
        count = nodes.count
        closed = nil
    }

    init(_ body: ClosedBody) {
        kind = .closedGroup(body.group.key)
        fold = ""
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

    public var startsFolded: Bool {
        kind == .closed || kind == .service || closed != nil
    }

    var groupKey: String? {
        switch kind {
        case .worktree(let key): key
        case .runs: AgentsTree.runsGroup
        case .paused(let until): ListFolds.paused + String(until.map { Int($0.timeIntervalSince1970) } ?? 0)
        default: nil
        }
    }

    func path(to id: String) -> [String]? {
        nodes.lazy.compactMap { $0.path(to: id) }.first
    }

    public var worktree: String? {
        guard case .worktree = kind, nodes.first?.session.listGroupBoard != true else { return nil }
        return nodes.first?.session.worktree.nilIfEmpty
    }

    public func title(now: Date, calendar: Calendar = .autoupdatingCurrent) -> String? {
        guard case .paused(let until) = kind, let until else { return title }
        return "Paused until \(UsageWords.clock(until, now: now, calendar: calendar))"
    }

    public func rows(_ folds: ListFolds) -> [ListRow] {
        guard folds.open(self) else { return [] }
        if mirrors {
            return nodes.flatMap { node in
                [ListRow(section: id, item: SessionRowItem(node: node, depth: 0, expanded: false, hidden: 0), place: node.place)]
                    + (node.session.isCardEntry ? node.children.filter { $0.id != node.session.talkSession }.map { ListRow(section: id, item: SessionRowItem(node: $0, depth: 1, expanded: false, hidden: 0), place: nil) } : [])
            }
        }
        return nodes.flatMap { $0.rows(expanded: folds.expanded, folded: folds.folded) }.map { ListRow(section: id, item: $0, place: nil) }
    }

    public func lines(_ folds: ListFolds, words: [String: String] = [:]) -> [ClosedLine] {
        guard folds.open(self) else { return [] }
        return closed?.lines(folds, words: words) ?? []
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
        section.hasPrefix(ListSection.inboxPrefix) ? item.node.session.talkSession ?? item.node.session.inboxTarget ?? item.id : item.id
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

    public static func sections(_ sessions: [AgentSession], closed closedGroups: ClosedGroups = ClosedGroups(), rows: ClosedRows = ClosedRows(), groups sent: [ListGroup] = [], headed: Set<String> = []) -> [ListSection] {
        let all = AgentSession.trees(sessions)
        var out: [ListSection] = []
        let inbox = all.flatMap(\.inboxed).sorted(by: SessionNode.inboxFirst)
        let needs = inbox.filter(\.session.inNeedsYou)
        let open = inbox.filter { !$0.session.inNeedsYou }
        if !needs.isEmpty { out.append(ListSection(kind: .needsYou, title: "Needs you", nodes: needs, fold: ListFolds.needsYou)) }
        if !open.isEmpty { out.append(ListSection(kind: .open, title: "Open", nodes: open, fold: ListFolds.open)) }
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
            out.append(ListSection(kind: .paused(until), title: "Paused", nodes: (paused[until] ?? []).sorted(by: SessionNode.listedFirst), fold: ListFolds.paused))
        }
        let runs = (groups.removeValue(forKey: runsGroup) ?? []).sorted(by: SessionNode.listedFirst)
        let worktrees = groups.map { key, nodes in (key: key, nodes: nodes.sorted(by: SessionNode.listedFirst)) }.sorted { $0.key < $1.key }
        for (key, nodes) in worktrees {
            let fold = sent.first { $0.key == key }?.fold ?? nodes.lazy.compactMap(\.foldKey).first ?? key
            let lone = !headed.contains(fold) && worktrees.count == 1 && key == homeGroup && runs.isEmpty && !out.contains(where: \.mirrors)
            out.append(ListSection(kind: .worktree(key), title: lone ? nil : nodes[0].groupLabel, nodes: nodes, fold: fold))
        }
        if !runs.isEmpty { out.append(ListSection(kind: .runs, title: runs[0].session.listGroupLabel ?? runsTitle, nodes: runs, fold: ListFolds.runs)) }
        if !closedGroups.sent, !closed.isEmpty { out.append(ListSection(kind: .closed, title: SessionGroup.closed.title, nodes: closed.sorted(by: SessionNode.newerFirst))) }
        let latest = closedGroups.groups.isEmpty ? [:] : Dictionary(sessions.map { ($0.id, $0) }, uniquingKeysWith: { $1 })
        for group in closedGroups.groups {
            let own = group.kind == .closed ? closed.filter { $0.session.closedRow ?? group.key == group.key }.sorted(by: SessionNode.closedLater) : []
            out.append(ListSection(ClosedBody(group: group, sent: closedGroups.sent, own: own, emptied: group.runs == nil ? [] : emptied, rows: rows, latest: latest)))
        }
        if !service.isEmpty { out.append(ListSection(kind: .service, title: SessionGroup.service.title, nodes: service.sorted(by: SessionNode.newerFirst))) }
        return out
    }

    public static func layout(_ sections: [ListSection], folds: ListFolds) -> [LayoutEntry] {
        sections.flatMap { section in
            [LayoutEntry(id: "#" + section.id, session: nil)]
                + section.rows(folds).map { LayoutEntry(id: $0.id, session: $0.session) }
                + section.lines(folds).map { LayoutEntry(id: $0.id, session: $0.session) }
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

    var foldKey: String? {
        if session.listGroupBoard, let board = session.card?.board { return ListFolds.board + board }
        if !session.isRun, let worktree = session.worktree.nilIfEmpty { return worktree }
        return children.lazy.compactMap(\.foldKey).first
    }

    func path(to id: String) -> [String]? {
        if self.id == id { return [] }
        return children.lazy.compactMap { $0.path(to: id) }.first.map { [self.id] + $0 }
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

/// IDs in phoneGroups refer to the unfiltered sessions tree. A source
/// can have a different newest run on each update without changing key.
public struct PhoneSessions {
    public struct Group: Decodable, Identifiable {
        public let key, label: String
        /// The group that this one stands in. An older computer sends none.
        public let `in`: String?
        public let count: Int
        public let words, tone: String?
        /// The part of the list with the rows, and what is known about it: `loading`, `missing`.
        public let part, state: String?
        public let rows: [String]?
        public let sources: [Source]?
        /// The words of each request of Needs you, by row. An older computer sends none.
        public let cards: [String: JSONValue]?
        public var id: String { key }

        public func request(_ row: String) -> WaitingRow.Card? { WaitingRow.Card(cards?[row]) }

        /// Only a group that is a row of the shared card has one. A group that this app does not know gets a header.
        public var icon: String? {
            switch key {
            case "closed", "older": "archivebox"
            case "background": "square.3.layers.3d"
            case "scheduled": "clock"
            case "cards": "square.grid.3x2"
            case "otherRuns": "point.3.connected.trianglepath.dotted"
            case "service": "gearshape.2"
            default: nil
            }
        }
    }

    public struct Source: Decodable, Identifiable {
        public let key, label, words, time: String
        public let tone: String?
        public let count: Int?
        public let part, state: String?
        public let runs: [Run]?
        public var id: String { key }
    }

    public struct Run: Decodable, Identifiable {
        public let id, time: String
        public let failed: Bool?
    }

    public enum Section: Identifiable {
        case sessions(Group)
        case openItems(AgentDockRow)

        public var id: String {
            switch self {
            case .sessions(let group): group.key
            case .openItems(let entry): entry.id
            }
        }
    }

    public let sections: [Section]
    public let groups: [Group]
    public let waiting: Set<String>
    public let items: [String: SDUITreeItem]
    public let dock: [AgentDockRow]
    public let menus: [String: [SDUIMenuEntry]]

    public init(_ node: SDUINode) {
        let sent = (node.props["phoneGroups"]?.arrayValue ?? []).compactMap { try? $0.decode(Group.self) }
        let holders = Set(sent.filter { $0.count > 0 }.compactMap(\.in))
        groups = sent.filter { $0.count > 0 || holders.contains($0.key) }
        waiting = Set(groups.first { $0.key == "needsYou" }?.rows ?? [])
        // The computer also sends Land gates and Graphs, for older apps. Here they are rows of More and have no destination.
        let links = (node.props["phoneDock"]?.arrayValue ?? []).compactMap { try? $0.decode(AgentDockRow.self) }.filter { Self.destination($0.id) != nil }
        dock = links.filter { $0.id != "open" }
        var ordered = groups.map(Section.sessions)
        if let open = links.first(where: { $0.id == "open" }) {
            ordered.insert(.openItems(open), at: groups.first?.key == "needsYou" ? 1 : 0)
        }
        sections = ordered
        var index: [String: SDUITreeItem] = [:]
        func visit(_ rows: [SDUITreeItem]) {
            for row in rows {
                index[row.id] = row
                visit(row.children)
            }
        }
        visit(node.treeItems())
        items = index
        var shared: [String: [SDUIMenuEntry]] = [:]
        for group in node.props["historyMenus"]?.arrayValue ?? [] {
            let menu = group["menu"]?.arrayValue?.compactMap(SDUIMenuEntry.init) ?? []
            for key in group["items"]?.arrayValue?.compactMap(\.stringValue) ?? [] { shared[key] = menu }
        }
        menus = shared
    }

    public var order: [String] {
        sections.flatMap { section -> [String] in
            guard case .sessions(let group) = section else { return [section.id] }
            return [group.key] + roots(group).map(\.id) + (group.sources ?? []).map(\.id)
        }
    }

    /// The groups that are rows at the top, or those inside one group.
    public func groups(in parent: String?) -> [Group] { groups.filter { $0.icon != nil && $0.in == parent } }

    public func roots(_ group: Group) -> [SDUITreeItem] {
        if group.key == "cards" { return (items["wt:mac:cards"]?.children ?? []).filter { SDUITreeMore.key($0.id) == nil } }
        return (group.rows ?? []).compactMap { items[$0] }
    }

    /// True when the rows on the screen stay where they are: a part has come or has closed.
    public func continues(_ old: PhoneSessions) -> Bool {
        guard sections.map(\.id) == old.sections.map(\.id) else { return false }
        return zip(groups, old.groups).allSatisfy { now, before in
            let ids = [roots(now).map(\.id) + (now.sources ?? []).map(\.id), old.roots(before).map(\.id) + (before.sources ?? []).map(\.id)]
            return ids[0].starts(with: ids[1]) || now.part != nil && ids[0].isEmpty
        }
    }

    /// The groups, sources and rows whose next rows have not come yet.
    public var loading: Set<String> {
        let states = groups.map { ($0.key, $0.state) } + groups.flatMap { $0.sources ?? [] }.map { ($0.key, $0.state) }
        let rows = items.values.filter { SDUITreeMore.key($0.id) != nil && !$0.action }
        return Set(states.filter { $0.1 == "loading" }.map(\.0)).union(rows.map(\.id))
    }

    /// How many rows of a group or a source the screen shows, and how many it adds.
    public static func page(_ key: String, _ limits: [String: Int]) -> (limit: Int, step: Int) {
        let step = ["closed", "older", "service"].contains(key) || key.hasPrefix("src:") ? 10 : SDUITreeMore.step
        return (limits[key] ?? step, step)
    }

    /// The row of the tree that holds the earlier runs of a source.
    public static let pastRuns = "wt:mac:past:"

    /// The first rows of a group, and below them the one that a jump went to.
    public static func shown<Row: Identifiable>(_ rows: [Row], _ limit: Int, _ reached: Set<String>) -> [Row] where Row.ID == String {
        rows.prefix(limit) + rows.dropFirst(limit).filter { reached.contains($0.id) }
    }

    /// What has to be open to see a session: its group, its source and the rows above it. `reached` has those that a page limit could hide.
    public func path(to session: String) -> (above: [String], reached: Set<String>)? {
        // The tree holds the earlier runs of a source under its newest one. Here each of them has a row of its own.
        func way(_ rows: [SDUITreeItem]) -> [String]? {
            TreePath.above(session, rows).flatMap { path in path.contains { $0.hasPrefix(Self.pastRuns) } ? nil : path }
        }
        for group in groups {
            let outer = [group.in, group.key].compactMap(\.self)
            if let above = way(roots(group)) { return (outer + above, [above.first ?? session]) }
            for source in group.sources ?? [] {
                for run in source.runs ?? [] {
                    guard let above = run.id == session ? [] : items[run.id].flatMap({ way([$0]) }) else { continue }
                    return (outer + [source.key] + above, [source.key, run.id])
                }
            }
        }
        return nil
    }

    /// The length of the part that holds this many rows.
    public static func asked(_ limit: Int) -> Int {
        min(SDUITreeMore.most, (max(limit, 1) + SDUITreeMore.step - 1) / SDUITreeMore.step * SDUITreeMore.step)
    }

    /// The parts that the unfolded groups and rows need. `open` has those of the last time: a row keeps its part when the part shows that it has more.
    public func wishes(expanded: Set<String>, limits: [String: Int], open: Set<String>, reached: Set<String> = []) -> [PartWish] {
        var out: [PartWish] = []
        func visit(_ row: SDUITreeItem, _ above: [String]) {
            guard expanded.contains(row.id) else { return }
            var above = above
            if let key = row.part, row.left == 0 || open.contains(key) {
                out.append(PartWish(key: key, row: row.id, above: above))
                above.append(key)
            }
            for child in row.children { visit(child, above) }
        }
        for group in groups where expanded.contains(group.key) && group.in.map(expanded.contains) != false {
            var above: [String] = []
            let limit = Self.page(group.key, limits).limit
            // The first hundred open sessions are in the list itself.
            if let part = group.part, group.key != "mine" || limit > SDUITreeMore.step {
                out.append(PartWish(key: part, count: Self.asked(limit), row: group.key))
                above = [part]
            }
            for row in Self.shown(roots(group), limit, reached) { visit(row, above) }
            for source in group.sources ?? [] where expanded.contains(source.key) {
                let limit = Self.page(source.key, limits).limit
                if let part = source.part { out.append(PartWish(key: part, count: Self.asked(limit), row: source.key, above: above)) }
                for run in Self.shown(source.runs ?? [], limit, reached) { if let row = items[run.id] { visit(row, above + [source.part].compactMap(\.self)) } }
            }
        }
        return out
    }

    public static func destination(_ key: String) -> Destination? {
        switch key {
        case "open": return .section(id: AgentsPluginInfo.openQueue, item: nil)
        case "times": return .screen(route: ScreenRoute.times, params: [:])
        case "away": return .screen(route: ScreenRoute.away, params: [:])
        default:
            let card = String(key.trimmingPrefix(CardEntry.page))
            if CardEntry.matches(card) { return .of(entry: card) }
            if key.hasPrefix("run:") { return .run(String(key.dropFirst(4))) }
            if key.hasPrefix("gate:") { return .screen(route: ScreenRoute.gate, params: ["gate": String(key.dropFirst(5))]) }
            return key.hasPrefix("agt_") ? .session(key) : nil
        }
    }
}

/// Where a new session starts, as New Session names it. A folder that is gone has a reason.
public struct SessionStartPlace: Equatable, Sendable {
    public let label: String
    /// The key of the agents that can work here.
    public let repo: String
    public let reason: String?
}

/// The checkout and agent options are part of the same draft as the first prompt.
public struct SessionStartChoice: Equatable, Sendable {
    private var values: [String: JSONValue]

    public init(_ node: SDUINode) {
        values = node.props["draftStart"]?.objectValue ?? [:]
        for key in ["root", "agent"] where values[key] == nil {
            values[key] = node.props[key]
        }
    }

    public subscript(_ key: String) -> String {
        get { values[key]?.stringValue ?? "" }
        set {
            guard self[key] != newValue else { return }
            if key == "root" { values["branch"] = nil }
            if key == "agent" || key == "root" {
                for option in ["model", "effort", "mode"] { values[option] = nil }
            }
            values[key] = .string(newValue)
        }
    }

    public var draft: JSONValue { .object(values) }

    public func submit(session: String, text: String, attachments: [JSONValue]) -> JSONValue {
        var fields = ["root", "branch", "agent", "model", "effort", "mode"].reduce(into: [String: JSONValue]()) {
            $0[$1] = .string(self[$1])
        }
        fields["branch"] = .string(self["branch"].trimmingCharacters(in: .whitespacesAndNewlines))
        fields["session"] = .string(session)
        fields["text"] = .string(text)
        fields["attachments"] = .array(attachments)
        return .object(fields)
    }

    public func place(in places: SessionPlaces?, folders: [String]) -> SessionStartPlace {
        let root = self["root"]
        let tree = places?.worktrees.first { $0.path == root }
        // A worktree that git removed is in no list.
        let gone = tree?.missing ?? (places != nil && !root.isEmpty && !folders.contains(root))
        let home = tree?.repo ?? places?.repos.first { root.hasPrefix($0.repo + "/") }?.repo
        let name = home.flatMap { root.hasPrefix($0 + "/") ? String(root.dropFirst($0.count + 1)) : nil } ?? (root as NSString).lastPathComponent
        return SessionStartPlace(
            label: self["branch"].nilIfEmpty ?? tree?.label ?? (root as NSString).lastPathComponent,
            repo: home ?? (gone ? folders.first ?? root : root),
            reason: gone ? "The folder \(name) is gone." : nil
        )
    }

    public func selected(in agents: [JSONValue]) -> JSONValue? {
        agents.first { $0["agent"]?.stringValue == self["agent"] }
    }

    public func restriction(in agents: [JSONValue]) -> String? {
        guard let choice = selected(in: agents) else { return "Choose an available agent." }
        for key in ["blocked", "failure"] {
            if let reason = choice[key]?.stringValue, !reason.isEmpty { return reason }
        }
        return nil
    }
}
