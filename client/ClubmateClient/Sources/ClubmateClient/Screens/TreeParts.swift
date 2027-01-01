import Foundation

import ClubmateProtocol

/// A tree that is too long for one screen comes as a short base and parts: the same route with `part` and `count`.
/// A row with children that are not here names its part.
struct TreeReply {
    var items: [JSONValue] = []
    var menus: [JSONValue] = []
    var groups: [JSONValue] = []

    init(_ props: [String: JSONValue]) {
        items = props["items"]?.arrayValue ?? []
        menus = props["historyMenus"]?.arrayValue ?? []
        groups = props["phoneGroups"]?.arrayValue ?? []
    }
}

struct TreePart {
    static let path = "at:"
    /// The screen can have other trees, such as that of the folders. Only this one comes in parts.
    static let tree = "sessions"

    var key: String
    var count: Int
    /// Nil until the part has come. The rows that did come stay while a longer one loads.
    var reply: TreeReply?
    var isLoading = false
}

/// The children of a row that a person unfolded.
public struct PartWish: Equatable, Sendable {
    public var key: String
    public var count: Int
    /// The row or the group that folds when the part has to close.
    public var row: String
    /// The parts that hold the rows above this one.
    public var above: [String]

    public init(key: String, count: Int = SDUITreeMore.step, row: String, above: [String] = []) {
        (self.key, self.count, self.row, self.above) = (key, count, row, above)
    }
}

/// The base and its parts as one tree.
struct TreeAssembly {
    private final class Row {
        var fields: [String: JSONValue]
        let source: Int
        var hasChildren = false
        var kids: [Int: [String]] = [:]
        var marks: [(reply: Int, part: String?, left: Int)] = []

        init(_ fields: [String: JSONValue], from source: Int) {
            self.fields = fields
            self.source = source
        }
    }

    private(set) var items: [JSONValue] = []
    private(set) var menus: [JSONValue] = []
    private(set) var groups: [JSONValue] = []
    /// The part that a row came from. A row of the base has none.
    private(set) var source: [String: String] = [:]
    /// The rows that are here without a path to one session.
    private(set) var known: Set<String> = []

    private let parts: [TreePart]
    private var rows: [String: Row] = [:]

    init(base: TreeReply, parts given: [TreePart]) {
        parts = given.filter { !$0.key.hasPrefix(TreePart.path) } + given.filter { $0.key.hasPrefix(TreePart.path) }
        read(base.items, 0)
        for (at, part) in parts.enumerated() { read(part.reply?.items ?? [], at + 1) }
        var seen: Set<String> = []
        items = base.items.compactMap { $0["id"]?.stringValue }.compactMap { build($0, &seen) }
        menus = base.menus
        for (at, part) in parts.enumerated() {
            for case .object(var menu) in part.reply?.menus ?? [] {
                let own = (menu["items"]?.arrayValue ?? []).filter { $0.stringValue.flatMap { rows[$0]?.source } == at + 1 }
                guard !own.isEmpty else { continue }
                menu["items"] = .array(own)
                menus.append(.object(menu))
            }
        }
        groups = base.groups.map(filled)
        for (id, row) in rows where row.source > 0 { source[id] = parts[row.source - 1].key }
        for (id, row) in rows where row.source == 0 || !parts[row.source - 1].key.hasPrefix(TreePart.path) { known.insert(id) }
    }

    /// The first reply with a row gives its words: the base, then the parts in the order in which they opened.
    @discardableResult
    private mutating func read(_ items: [JSONValue], _ reply: Int) -> [String] {
        var ids: [String] = []
        for case .object(var fields) in items {
            guard let id = fields["id"]?.stringValue else { continue }
            ids.append(id)
            let children = fields.removeValue(forKey: "children")?.arrayValue ?? []
            let mark = (reply, fields.removeValue(forKey: "part")?.stringValue, Int(fields.removeValue(forKey: "left")?.numberValue ?? 0))
            let row = rows[id] ?? Row(fields, from: reply)
            rows[id] = row
            row.hasChildren = row.hasChildren || fields["hasChildren"]?.boolValue == true
            row.marks.append(mark)
            row.kids[reply, default: []] += read(children, reply)
        }
        return ids
    }

    private func build(_ id: String, _ seen: inout Set<String>) -> JSONValue? {
        guard let row = rows[id], seen.insert(id).inserted else { return nil }
        var fields = row.fields
        // One reply with all the children is enough.
        let key = row.marks.contains { $0.part == nil } ? nil : row.marks.first?.part
        let own = key.flatMap { key in parts.firstIndex { $0.key == key } }
        let ordered = [own.map { $0 + 1 }, 0].compactMap(\.self) + (1..<(parts.count + 1)).filter { $0 != own.map { $0 + 1 } }
        var children: [JSONValue] = []
        for reply in ordered {
            for kid in row.kids[reply] ?? [] { if let built = build(kid, &seen) { children.append(built) } }
        }
        // A list inside the group stands under all its rows, also under those that come later.
        let lists = children.filter { $0["opensList"]?.boolValue == true }
        if !lists.isEmpty { children.removeAll { $0["opensList"]?.boolValue == true } }
        if let key {
            let part = own.map { parts[$0] }
            let left = part?.reply == nil ? row.marks.map(\.left).max() ?? 0 : own.flatMap { at in row.marks.first { $0.reply == at + 1 }?.left } ?? 0
            fields["part"] = .string(key)
            if left > 0 { fields["left"] = .number(Double(left)) }
            if let last = Self.last(key, left: left, part) { children.append(last) }
        }
        children += lists
        if row.hasChildren || !children.isEmpty { fields["hasChildren"] = .bool(true) }
        if !children.isEmpty { fields["children"] = .array(children) }
        return .object(fields)
    }

    private static func last(_ key: String, left: Int, _ part: TreePart?) -> JSONValue? {
        var fields: [String: JSONValue] = ["id": .string(SDUITreeMore.id(key)), "faint": .bool(true)]
        switch part {
        case let part? where part.isLoading: fields["label"] = .string("Loading")
        case let part? where part.reply == nil:
            fields["label"] = .string("Not loaded")
            fields["action"] = .bool(true)
        case _ where left <= 0: return nil
        case let part? where part.count >= SDUITreeMore.most: fields["label"] = .string(SDUITreeMore.searchLabel(left: left))
        default:
            fields["label"] = .string(SDUITreeMore.label(left: left))
            fields["action"] = .bool(true)
        }
        return .object(fields)
    }

    /// The name, the count and the words of a phone group stay those of the base. A part gives its rows.
    private func filled(_ group: JSONValue) -> JSONValue {
        guard case .object(var group) = group else { return group }
        func mark(_ fields: inout [String: JSONValue]) {
            guard let part = parts.first(where: { $0.key == fields["part"]?.stringValue }), part.isLoading || part.reply == nil else { return }
            fields["state"] = .string(part.isLoading ? "loading" : "missing")
        }
        func sent(_ part: TreePart) -> JSONValue? { part.reply?.groups.first { $0["key"] == group["key"] } }
        if let own = parts.first(where: { $0.key == group["part"]?.stringValue }).flatMap(sent) {
            for field in ["rows", "sources"] { if let value = own[field] { group[field] = value } }
        }
        mark(&group)
        group["sources"] = group["sources"]?.arrayValue.map { sources in
            .array(sources.map { source in
                guard case .object(var fields) = source else { return source }
                let own = parts.first { $0.key == fields["part"]?.stringValue }.flatMap(sent)?["sources"]?.arrayValue?.first { $0["key"] == fields["key"] }
                if let runs = own?["runs"] { fields["runs"] = runs }
                mark(&fields)
                return .object(fields)
            })
        }
        for part in parts where part.key.hasPrefix(TreePart.path) {
            if let path = sent(part) { Self.add(path, to: &group) }
        }
        return .object(group)
    }

    /// The path to one session gives its group the row that the group does not have yet.
    private static func add(_ path: JSONValue, to group: inout [String: JSONValue]) {
        func joined(_ old: JSONValue?, _ new: JSONValue?, _ key: (JSONValue) -> JSONValue?) -> JSONValue? {
            let old = old?.arrayValue ?? [], known = old.compactMap(key)
            let all = old + (new?.arrayValue ?? []).filter { one in key(one).map { !known.contains($0) } ?? false }
            return all.isEmpty ? nil : .array(all)
        }
        group["rows"] = joined(group["rows"], path["rows"]) { $0 }
        let given = path["sources"]?.arrayValue ?? []
        let sources = group["sources"]?.arrayValue?.map { source -> JSONValue in
            guard case .object(var fields) = source, let one = given.first(where: { $0["key"] == fields["key"] }) else { return source }
            fields["runs"] = joined(fields["runs"], one["runs"]) { $0["id"] }
            return .object(fields)
        }
        group["sources"] = joined(sources.map(JSONValue.array), path["sources"]) { $0["key"] }
    }

    /// The parts that the unfolded rows need, from the top down, and those that lead to the picked rows.
    static func wishes(in items: [JSONValue], counts: [String: Int], open: Set<String>, loaded: Set<String>, picked: Set<String>) -> (wishes: [PartWish], selected: Set<String>) {
        var out: [PartWish] = [], selected: Set<String> = []
        func visit(_ items: [JSONValue], _ above: [String], shown: Bool) {
            for item in items {
                guard let id = item["id"]?.stringValue else { continue }
                if picked.contains(id) { selected.formUnion(above) }
                var above = above, shown = shown && item["expanded"]?.boolValue == true
                if let key = item["part"]?.stringValue {
                    // A row that has its first children here opens its part only for more.
                    let isAsked = (item["left"]?.numberValue ?? 0) == 0 || open.contains(key) || counts[key] != nil
                    if shown, isAsked {
                        out.append(PartWish(key: key, count: counts[key] ?? SDUITreeMore.step, row: id, above: above))
                        shown = loaded.contains(key)
                    }
                    above.append(key)
                }
                visit(item["children"]?.arrayValue ?? [], above, shown: shown)
            }
        }
        visit(items, [], shown: true)
        return (out, selected)
    }
}

/// The open parts of all lists of one computer. A connection holds 32 screens for all windows, and the parts take at most 12 of them.
/// It stays when a connection ends: the order in which the person opened the rows is not lost.
@MainActor
public final class TreeParts {
    static let limit = 12

    struct ID: Hashable {
        var ref: ScreenRef
        var key: String
    }

    fileprivate struct Claim {
        weak var screen: LiveScreen?
        var wishes: [PartWish]
        var selected: Set<String>
        var dropped: (Set<String>) -> Void
    }

    fileprivate struct Owner: Hashable {
        var ref: ScreenRef
        var name: String
    }

    fileprivate var claims: [Owner: Claim] = [:]
    private var order: [ID: Int] = [:]
    private var newest = 0
    private var oldest = 0
    private var isSettling = false
    private var isChanged = false

    public init() {}

    func claim(_ wishes: [PartWish], selected: Set<String> = [], by name: String, for screen: LiveScreen, dropped: @escaping (Set<String>) -> Void) {
        let owner = Owner(ref: screen.ref, name: name)
        let old = claims[owner]
        guard (old?.wishes ?? []) != wishes || old.map({ $0.selected != selected || $0.screen !== screen }) == true else { return }
        claims[owner] = wishes.isEmpty ? nil : Claim(screen: screen, wishes: wishes, selected: selected, dropped: dropped)
        settle(screen)
    }

    func release(_ screen: LiveScreen) {
        claims = claims.filter { $0.key.ref != screen.ref }
        settle(screen)
    }

    /// A list that folds a row or draws a part claims again: that waits for the end of this round.
    fileprivate func settle(_ screen: LiveScreen) {
        isChanged = true
        guard !isSettling else { return }
        isSettling = true
        while isChanged {
            isChanged = false
            divide(screen)
        }
        isSettling = false
    }

    private func divide(_ screen: LiveScreen) {
        claims = claims.filter { $0.value.screen != nil }
        var open: [ID: PartWish] = [:], listed: [ID] = [], selected: Set<ID> = []
        for (owner, claim) in claims {
            for wish in claim.wishes {
                let id = ID(ref: owner.ref, key: wish.key)
                if let other = open[id] { open[id]!.count = max(other.count, wish.count) } else {
                    open[id] = wish
                    listed.append(id)
                }
            }
            selected.formUnion(claim.selected.map { ID(ref: owner.ref, key: $0) })
        }
        order = order.filter { open[$0.key] != nil }
        let added = listed.filter { order[$0] == nil }
        // One new part is a row that the person has just opened. Many at once are the folds of the last time: they come after all others, from the top down.
        for id in added {
            if added.count == 1 { newest += 1 } else { oldest -= 1 }
            order[id] = added.count == 1 ? newest : oldest
        }
        let kept = Self.partsToKeep(open, order: order, selected: selected, limit: Self.limit)
        var drops: [() -> Void] = []
        for (owner, claim) in claims {
            let gone = claim.wishes.filter { !kept.contains(ID(ref: owner.ref, key: $0.key)) }
            guard !gone.isEmpty else { continue }
            claims[owner]?.wishes.removeAll { gone.contains($0) }
            drops.append { claim.dropped(Set(gone.map(\.row))) }
        }
        order = order.filter { kept.contains($0.key) }
        drops.forEach { $0() }
        var screens = [ObjectIdentifier(screen): screen]
        for case let screen? in claims.values.map(\.screen) { screens[ObjectIdentifier(screen)] = screen }
        for screen in screens.values {
            screen.open(listed.filter { $0.ref == screen.ref && kept.contains($0) }.sorted { order[$0]! < order[$1]! }.compactMap { open[$0] })
        }
    }

    /// The parts that stay open: those that lead to the selected session, then the last opened. A part stays only with those above it.
    static func partsToKeep(_ open: [ID: PartWish], order: [ID: Int], selected: Set<ID>, limit: Int) -> Set<ID> {
        var kept: Set<ID> = []
        for id in open.keys.sorted(by: { (selected.contains($0) ? 1 : 0, order[$0] ?? 0) > (selected.contains($1) ? 1 : 0, order[$1] ?? 0) }) {
            let need = Set([id] + open[id]!.above.map { ID(ref: id.ref, key: $0) }.filter { open[$0] != nil }).subtracting(kept)
            if kept.count + need.count <= limit { kept.formUnion(need) }
        }
        return kept
    }
}

struct OpenPart {
    var count: Int
    var screen: LiveScreen
    /// The shorter one, until the longer one has come.
    var before: LiveScreen?
}

extension LiveScreen {
    var isPart: Bool { ref.params["part"] != nil }

    var treeNode: ScreenNode? {
        copy?.tree.nodes[TreePart.tree].flatMap { $0.type == "tree" ? $0 : nil }
    }

    private func reply(of screen: LiveScreen) -> TreeReply? { screen.treeNode.map { TreeReply($0.props) } }

    var openParts: [TreePart] {
        parts.sorted { $0.value.order < $1.value.order }.map { key, part in
            let reply = reply(of: part.open.screen) ?? part.open.before.flatMap(reply(of:))
            let isShort = part.open.screen.copy == nil && part.open.screen.model.status != .missing
            return TreePart(key: key, count: part.open.count, reply: reply, isLoading: isShort)
        }
    }

    /// Lays the parts into the rows of the base, before the folds: those are kept with the base.
    func assemble(_ props: inout [String: JSONValue]) {
        guard !isPart else { return }
        let made = TreeAssembly(base: TreeReply(props), parts: openParts)
        rowSource = made.source
        knownRows = made.known
        props["items"] = .array(made.items)
        props["historyMenus"] = made.menus.isEmpty ? nil : .array(made.menus)
        if props["phoneGroups"] != nil { props["phoneGroups"] = .array(made.groups) }
    }

    /// After a draw: the unfolded rows tell which parts are needed.
    func claimParts() {
        guard !isPart, uses > 0, let node = treeNode, let items = node.drawn?.node?.props["items"]?.arrayValue else { return }
        let picked = Set(picks.values)
        let loaded = Set(parts.filter { reply(of: $0.value.open.screen) != nil }.keys)
        var (wishes, selected) = TreeAssembly.wishes(in: items, counts: partCounts, open: Set(parts.keys), loaded: loaded, picked: picked)
        for id in picked.sorted() where !knownRows.contains(id) && !lostRows.contains(id) {
            wishes.append(PartWish(key: TreePart.path + id, row: ""))
            selected.insert(TreePart.path + id)
        }
        workspace.parts.claim(wishes, selected: selected, by: "tree", for: self) { [weak self] in self?.fold($0) }
    }

    private func fold(_ rows: Set<String>) {
        guard let node = treeNode else { return }
        for row in rows where !row.isEmpty { local.folds[node.id, default: [:]][row] = false }
        saveDraft()
        partsMoved()
    }

    func partsMoved() {
        treeNode?.touch()
        settleTree()
    }

    /// Opens and closes the screens of the parts. A longer part opens before the shorter one closes.
    func open(_ wishes: [PartWish]) {
        var moved = false
        for (key, part) in parts where !wishes.contains(where: { $0.key == key }) {
            parts[key] = nil
            shut(part.open.screen)
            part.open.before.map(shut)
            moved = true
        }
        for wish in wishes {
            let old = parts[wish.key]
            guard old?.open.count != wish.count else { continue }
            var params = ref.params
            (params["part"], params["count"]) = (wish.key, String(wish.count))
            let screen = workspace.part(ScreenRef(workspace: ref.workspace, route: ref.route, params: params), of: self)
            let shown = old.flatMap { reply(of: $0.open.screen) == nil ? $0.open.before : $0.open.screen }
            if let old { for one in [old.open.screen, old.open.before].compactMap(\.self) where one !== shown { shut(one) } }
            partOrder += 1
            parts[wish.key] = (OpenPart(count: wish.count, screen: screen, before: shown), old?.order ?? partOrder)
            moved = true
        }
        if moved, uses > 0 { partsMoved() }
    }

    private func shut(_ screen: LiveScreen) {
        screen.base = nil
        workspace.close(screen.ref)
    }

    /// The core has no such part, or it does not send it: the row folds.
    func partLost(_ screen: LiveScreen) {
        guard let key = parts.first(where: { $0.value.open.screen === screen })?.key else { return }
        if key.hasPrefix(TreePart.path) { lostRows.insert(String(key.dropFirst(TreePart.path.count))) }
        partCounts[key] = nil
        workspace.parts.lost(key, of: self)
    }

    /// A part has a new frame or a new status.
    func partChanged(_ screen: LiveScreen) {
        if screen.model.status == .gone { return partLost(screen) }
        guard let (key, part) = parts.first(where: { $0.value.open.screen === screen }) else { return }
        if reply(of: screen) != nil, let before = part.open.before {
            parts[key]?.open.before = nil
            shut(before)
        }
        partsMoved()
    }

    /// The person asked for the next rows of a part.
    func grow(_ key: String) {
        if let part = parts[key]?.open, reply(of: part.screen) == nil {
            if part.screen.model.status == .missing { part.screen.retry() }
            return
        }
        let shown = parts[key]?.open.count ?? SDUITreeMore.step
        guard shown < SDUITreeMore.most, parts[key]?.open.before == nil else { return }
        partCounts[key] = shown + SDUITreeMore.step
        for (owner, wanted) in wantedParts where wanted.wishes.contains(where: { $0.key == key }) { want(wanted.wishes, by: owner, dropped: wanted.dropped) }
        partsMoved()
    }

    /// A list with folds of its own, such as that of the phone, names the parts itself.
    func want(_ wishes: [PartWish], by owner: String, dropped: @escaping (Set<String>) -> Void) {
        wantedParts[owner] = wishes.isEmpty ? nil : (wishes, dropped)
        let grown = wishes.map { wish in
            var wish = wish
            wish.count = min(SDUITreeMore.most, max(wish.count, partCounts[wish.key] ?? 0))
            return wish
        }
        workspace.parts.claim(grown, by: owner, for: self) { [weak self] rows in
            self?.wantedParts[owner]?.wishes.removeAll { rows.contains($0.row) }
            dropped(rows)
        }
    }

    func pick(_ id: String?, by owner: String) {
        guard picks[owner] != id else { return }
        picks[owner] = id
        lostRows = []
        partsMoved()
    }

    func part(of row: String) -> String? {
        func find(_ items: [JSONValue]) -> String? {
            for item in items {
                if item["id"]?.stringValue == row { return item["part"]?.stringValue }
                if let found = find(item["children"]?.arrayValue ?? []) { return found }
            }
            return nil
        }
        return treeNode.flatMap { find($0.drawn?.node?.props["items"]?.arrayValue ?? []) }
    }

    /// The screen that gave a row its menu: an action of that menu goes there.
    func supplier(of row: String) -> LiveScreen? {
        rowSource[row].flatMap { parts[$0]?.open }.map { reply(of: $0.screen) == nil ? $0.before ?? $0.screen : $0.screen }
    }
}

extension TreeParts {
    func lost(_ key: String, of screen: LiveScreen) {
        var drops: [() -> Void] = []
        for (owner, claim) in claims where owner.ref == screen.ref {
            let gone = claim.wishes.filter { $0.key == key || $0.above.contains(key) }
            guard !gone.isEmpty else { continue }
            claims[owner]?.wishes.removeAll { gone.contains($0) }
            drops.append { claim.dropped(Set(gone.map(\.row))) }
        }
        drops.forEach { $0() }
        settle(screen)
    }
}
