import Foundation

public enum SDUITruncate: String, Sendable {
    case tail
    case middle
    case head
}

public struct SDUIItemCell: Sendable, Equatable {
    public let text: String
    public let detail: String?
    public let tone: String?

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let text = fields["text"]?.stringValue else { return nil }
        self.text = text
        detail = fields["detail"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        tone = fields["tone"]?.stringValue
    }
}

public struct SDUIAvatar: Sendable, Equatable {
    public let text: String
    public let colour: String?

    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let text = fields["text"]?.stringValue, !text.isEmpty else { return nil }
        self.text = text
        colour = fields["colour"]?.stringValue
    }
}

public struct SDUIGridNow: Sendable, Equatable {
    public let text: String
    public let detail: String?
    public let icon: String?
    public let tone: String?

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let text = fields["text"]?.stringValue else { return nil }
        self.text = text
        detail = fields["detail"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        icon = fields["icon"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        tone = fields["tone"]?.stringValue
    }
}

public struct SDUIItemGrid: Sendable, Equatable {
    public let column: Int
    public let label: String?
    public let detail: String?
    public let lead: String?
    public let change: String?
    public let still: Bool
    public let wide: Bool
    public let apart: Bool
    public let plain: Bool
    public let now: [SDUIGridNow]

    public var acts: Bool { !still && !plain }
    public var links: Bool { wide && apart }

    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue else { return nil }
        let text = { (key: String) in fields[key]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
        column = fields["column"]?.numberValue.map { Int($0) } ?? 0
        label = text("label")
        detail = text("detail")
        lead = text("lead")
        change = text("change")
        still = fields["still"]?.boolValue ?? false
        wide = fields["wide"]?.boolValue ?? false
        apart = fields["apart"]?.boolValue ?? false
        plain = fields["plain"]?.boolValue ?? false
        now = fields["now"]?.arrayValue?.compactMap(SDUIGridNow.init) ?? []
    }
}

extension SDUINode {
    public func firstNode(type: String) -> SDUINode? {
        if self.type == type { return self }
        return children.lazy.compactMap { $0.firstNode(type: type) }.first
    }

    public var limit: Int? { props["limit"]?.numberValue.flatMap { Int(exactly: $0) } }

    public func overLimit(_ text: String) -> String? {
        guard let limit else { return nil }
        let over = text.trimmingCharacters(in: .whitespacesAndNewlines).unicodeScalars.count - limit
        return over > 0 ? "\(over) character\(over == 1 ? "" : "s") too many. The limit is \(limit)." : nil
    }
}

public struct SDUIGridLine: Sendable, Equatable, Identifiable {
    public let items: [SDUIItem]

    public var id: String { items[0].id }

    public subscript(column: Int) -> SDUIItem? { items.first { $0.grid?.column == column } }

    public static func lines(_ items: [SDUIItem]) -> [SDUIGridLine] {
        var lines: [[SDUIItem]] = []
        for item in items {
            if !item.section, let last = lines.last?.last, !last.section, let after = last.grid?.column, let column = item.grid?.column, column > after {
                lines[lines.count - 1].append(item)
            } else {
                lines.append([item])
            }
        }
        return lines.map(SDUIGridLine.init)
    }

    public static func blocks(_ lines: [SDUIGridLine]) -> [[SDUIGridLine]] {
        var blocks: [[SDUIGridLine]] = []
        for line in lines {
            let first = line.items[0]
            let continues = !first.section && (first.grid.map { $0.column > 0 || $0.still } ?? false)
            let links = first.grid?.links == true && blocks.last?[0].items[0].grid?.change != nil
            if continues || links, let last = blocks.last, last[0].items[0].section == false {
                blocks[blocks.count - 1].append(line)
            } else {
                blocks.append([line])
            }
        }
        return blocks
    }
}

/// A device of the person of a list row, on its own line under the row.
public struct SDUIItemDevice: Sendable, Equatable, Identifiable {
    public let id: String
    public let label: String
    public let icon: String
    public let connected: Bool
    public let lastSeen: Date?
    /// What this line is when it is the computer itself, which takes the connections.
    public let host: String?
    public let opensConnections: Bool

    public init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        self.id = id
        self.label = label
        icon = fields["icon"]?.stringValue ?? "iphone"
        connected = fields["connected"]?.boolValue ?? false
        lastSeen = fields["lastSeen"]?.stringValue.flatMap(Date.parseRFC3339)
        host = fields["host"]?.stringValue
        opensConnections = fields["opens"]?.stringValue == "connections"
    }

    public func presence(now: Date) -> String {
        if let host { return host }
        if connected { return "Connected" }
        return lastSeen.map { "Last seen \(ShortAge.since($0, now: now)) ago" } ?? "Never connected"
    }
}

public struct SDUIItem: Sendable, Equatable, Identifiable {
    public let id: String
    public let label: String
    public let detail: String?
    public let icon: String?
    public let badge: String?
    public let tone: String?
    public let menu: [SDUIMenuEntry]
    public let truncate: SDUITruncate
    public let shortcut: String?
    public let hint: String?
    public let caption: String?
    public let section: Bool
    public let disabled: Bool
    public let faint: Bool
    public let footer: String?
    public let activity: String?
    public let hiddenOn: String?
    public let phoneOnly: Bool
    public let dot: String?
    public let dotHelp: String?
    public let help: String?
    public let lead: String?
    public let excerpt: String?
    public let excerptTone: String?
    /// The start of a longer text that the row opens. A Companion shows it in place of the label and the caption.
    public let preview: String?
    public let strong: Bool
    public let cells: [SDUIItemCell]
    public let under: Bool
    public let grid: SDUIItemGrid?
    public let avatar: SDUIAvatar?
    public let devices: [SDUIItemDevice]

    /// The rows in the order of `ids`, then the new ones: a row does not move while a person reads the list.
    public static func keeping(_ ids: [String], _ items: [SDUIItem]) -> [SDUIItem] {
        let places = Dictionary(ids.enumerated().map { ($1, $0) }, uniquingKeysWith: { first, _ in first })
        return items.enumerated().sorted { (places[$0.element.id] ?? ids.count, $0.offset) < (places[$1.element.id] ?? ids.count, $1.offset) }.map(\.element)
    }

    public static let separator = " · "

    public var spoken: String { [label, detail, caption].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ", ") }

    public static func visible(_ items: [SDUIItem], on page: String?) -> [SDUIItem] {
        guard let page else { return items }
        return items.filter { $0.hiddenOn != page }
    }

    public var isEvent: Bool { lead != nil || excerpt != nil || strong || under }

    public init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        self.id = id
        self.label = label
        lead = fields["lead"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        excerpt = fields["excerpt"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        excerptTone = fields["excerptTone"]?.stringValue
        preview = fields["preview"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        strong = fields["strong"]?.boolValue ?? false
        cells = fields["cells"]?.arrayValue?.compactMap(SDUIItemCell.init) ?? []
        under = fields["under"]?.boolValue ?? false
        grid = SDUIItemGrid(fields["grid"])
        avatar = SDUIAvatar(fields["avatar"])
        devices = fields["devices"]?.arrayValue?.compactMap(SDUIItemDevice.init) ?? []
        detail = Self.detail(fields["detail"]?.stringValue, after: lead)
        icon = fields["icon"]?.stringValue
        badge = fields["badge"]?.stringValue
        tone = fields["tone"]?.stringValue
        menu = fields["menu"]?.arrayValue?.compactMap(SDUIMenuEntry.init) ?? []
        truncate = fields["truncate"]?.stringValue.flatMap(SDUITruncate.init) ?? .tail
        shortcut = fields["shortcut"]?.stringValue
        hint = fields["hint"]?.stringValue
        caption = excerpt == nil ? fields["caption"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } : nil
        section = fields["section"]?.boolValue ?? false
        disabled = fields["disabled"]?.boolValue ?? false
        faint = fields["faint"]?.boolValue ?? false
        activity = fields["activity"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        hiddenOn = fields["hiddenOn"]?.stringValue
        phoneOnly = fields["phoneOnly"]?.boolValue ?? false
        footer = fields["footer"]?.stringValue
        dot = fields["dot"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        dotHelp = fields["dotHelp"]?.stringValue
        help = fields["help"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
    }

    private static func detail(_ detail: String?, after lead: String?) -> String? {
        guard let detail, let lead else { return detail }
        if detail == lead { return nil }
        let older = lead + separator
        return detail.hasPrefix(older) ? String(detail.dropFirst(older.count)) : detail
    }
}

public struct SDUIRouteStep: Sendable, Equatable, Identifiable {
    public enum State: String, Sendable {
        case done, skipped, here, waits, blocked, ahead, unvisited
    }

    public let id: String
    public let label: String
    public let role: String?
    public let state: State
    public let note: String?
    public let back: String?
    public let gate: String?
    public let time: String?
    public let count: String?
    public let split: String?
    public let fold: String?
    public let parts: [SDUITimeLine]
    public let visits: [SDUITimeVisit]
    public let spend: String?
    public let share: String?
    public let usage: String?
    public let plain: Bool
    public let tail: [SDUITimeLine]
    public let times: String?
    public let tag: String?
    public let marks: SDUIStepMarks
    public let opens: SDUIStepSessions

    public init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        let text = fields.text
        opens = SDUIStepSessions(fields)
        self.id = id
        self.label = label
        role = text("role")
        state = text("state").flatMap(State.init) ?? .ahead
        note = text("note")
        back = text("back")
        gate = text("gate")
        time = text("time")
        count = text("count")
        split = text("split")
        fold = text("fold")
        parts = fields["parts"]?.arrayValue?.compactMap(SDUITimeLine.init) ?? []
        visits = fields["visits"]?.arrayValue?.compactMap(SDUITimeVisit.init) ?? []
        spend = text("spend")
        share = text("share")
        usage = text("usage")
        plain = fields["plain"]?.boolValue ?? false
        tail = fields["tail"]?.arrayValue?.compactMap(SDUITimeLine.init) ?? []
        times = text("times")
        tag = text("tag")
        marks = SDUIStepMarks(value)
    }

    public var links: Bool { times != nil || visits.contains { $0.times != nil } }
    public var acts: Bool { !visits.isEmpty || times != nil || opens.any }
    public var visitSelected: Bool { visits.contains { $0.opens.selected } }
    public var selected: Bool { opens.selected || visitSelected }

    public func tail(open: Bool) -> [SDUITimeLine] { visits.isEmpty || open ? tail : [] }

    public var name: String { [label, role].compactMap(\.self).joined(separator: SDUIItem.separator) }

    public var spokenPlan: String {
        [marks.no.map { "Step \($0)" }, label, tag, marks.short ?? note, marks.decides.map { "gate, " + $0 } ?? gate, marks.counts, marks.also, marks.pick == nil ? back : nil].compactMap(\.self).joined(separator: ", ")
    }

    public var spoken: String { ([name, plain ? nil : state == .unvisited ? "not visited" : state.rawValue, time, spend.map { "$" + $0 }, share, count, note, split, usage] + parts.map(\.words) + [back, gate]).compactMap(\.self).joined(separator: ", ") }
}

public struct SDUIHeaderBack: Sendable, Equatable {
    public let id: String
    public let label: String
    public let action: String
    public let shortcut: String?
    public let altShortcut: String?

    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let id = fields["id"]?.stringValue, let label = fields["label"]?.stringValue, let action = fields["action"]?.stringValue else { return nil }
        self.id = id
        self.label = label
        self.action = action
        shortcut = fields["shortcut"]?.stringValue
        altShortcut = fields["altShortcut"]?.stringValue
    }

    public var node: SDUINode {
        let keys = ["shortcut": shortcut, "altShortcut": altShortcut].compactMapValues { $0.map(JSONValue.string) }
        return SDUINode(type: "button", id: id, props: ["label": .string(label), "action": .string(action)].merging(keys) { own, _ in own })
    }
}

public struct SDUIListCreate: Sendable, Equatable {
    public static let placeholder = "{text}"

    public let action: String
    public let label: String
    public let empty: String
    public let hint: String?
    public let footer: String?

    public init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let action = fields["action"]?.stringValue, let label = fields["label"]?.stringValue, let empty = fields["empty"]?.stringValue else { return nil }
        self.action = action
        self.label = label
        self.empty = empty
        hint = fields["hint"]?.stringValue
        footer = fields["footer"]?.stringValue
    }

    public func label(for text: String) -> String {
        let trimmed = text.trimmingCharacters(in: .whitespaces)
        return trimmed.isEmpty ? empty : label.replacingOccurrences(of: Self.placeholder, with: trimmed)
    }
}

public struct SDUIListFilter: Sendable, Equatable {
    public let placeholder: String
    public let minRows: Int
    public let action: String?

    public init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue else { return nil }
        action = fields["action"]?.stringValue
        placeholder = fields["placeholder"]?.stringValue ?? ""
        minRows = fields["minRows"]?.numberValue.map(Int.init) ?? 0
    }

    public func shown(rows: Int) -> Bool { rows >= minRows }

    public static func matches(_ item: SDUIItem, _ query: String) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { return true }
        return [item.label, item.caption, item.excerpt].compactMap { $0 }.contains { $0.localizedCaseInsensitiveContains(q) }
    }
}

public struct SDUIHeaderState: Sendable, Equatable {
    public let place: String
    public let text: String?
    public let tone: String?
    public let idle: Bool
    /// The device holds a text that the computer did not take.
    public let unsaved: Bool

    public init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let place = fields["place"]?.stringValue, !place.isEmpty else { return nil }
        self.place = place
        text = fields["text"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        tone = fields["tone"]?.stringValue
        idle = fields["idle"]?.boolValue ?? false
        unsaved = fields["unsaved"]?.boolValue ?? false
    }
}

public struct SDUIKeyEntry: Sendable, Equatable {
    public let keys: [String]
    public let label: String

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let label = fields["label"]?.stringValue, !label.isEmpty,
              let keys = fields["keys"]?.arrayValue?.compactMap(\.stringValue), !keys.isEmpty else { return nil }
        self.keys = keys
        self.label = label
    }
}

public struct SDUIMenuWords: Sendable, Equatable {
    public let label: String
    public let detail: String?
    public let checked: Bool?
    public let group: String?

    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let label = fields["label"]?.stringValue, !label.isEmpty else { return nil }
        self.label = label
        detail = fields["detail"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        checked = fields["checked"]?.boolValue
        group = fields["group"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
    }
}

extension Sequence {
    public func menuGroups(_ word: (Element) -> String?) -> [[Element]] {
        var order: [String?] = []
        var groups: [String?: [Element]] = [:]
        for entry in self {
            let group = word(entry)
            if groups[group] == nil { order.append(group) }
            groups[group, default: []].append(entry)
        }
        return order.compactMap { groups[$0] }
    }
}

public struct SDUIMenuEntry: Sendable, Equatable, Identifiable {
    public let action: String
    public let label: String
    public let confirm: String?
    public let key: String?
    public private(set) var disabled: Bool
    public let divider: Bool
    public let destructive: Bool
    public let clientAction: String?
    public let item: String?
    public let plain: Bool
    public private(set) var children: [SDUIMenuEntry]
    public let now: String?
    public let detail: String?
    public let swipe: SDUISwipe?
    /// Only a phone and an iPad draw it.
    public let icon: String?
    public let place: Place?

    /// Where a phone and an iPad put an entry of the session menu: after their own settings, or at the very end.
    public enum Place: String, Sendable {
        case end
        case last
    }

    public var id: String { [action, item].compactMap(\.self).joined(separator: ":") }

    public var red: Bool { destructive || asksApart }

    public var ruled: Bool { divider || asksApart }

    private var asksApart: Bool { confirm != nil && !plain }

    public var combo: Bool { key.map { $0.count > 1 } == true }

    public init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let action = fields["action"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        self.action = action
        self.label = label
        confirm = fields["confirm"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        key = fields["key"]?.stringValue.flatMap { key in key.count == 1 || ["cmd+", "opt+", "ctrl+"].contains(where: key.hasPrefix) ? key : nil }
        disabled = fields["disabled"]?.boolValue ?? false
        divider = fields["divider"]?.boolValue ?? false
        destructive = fields["destructive"]?.boolValue ?? false
        clientAction = fields["clientAction"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        item = fields["item"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        plain = fields["plain"]?.boolValue ?? false
        children = fields["children"]?.arrayValue?.compactMap(SDUIMenuEntry.init) ?? []
        now = fields["now"]?.stringValue
        detail = fields["detail"]?.stringValue
        swipe = fields["swipe"].flatMap(SDUISwipe.init)
        icon = fields["icon"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        place = fields["place"]?.stringValue.flatMap(Place.init)
    }

    init(action: String, label: String) {
        self.action = action
        self.label = label
        (confirm, key, clientAction, item, now, detail, swipe, icon, place) = (nil, nil, nil, nil, nil, nil, nil, nil, nil)
        (disabled, divider, destructive, plain) = (false, false, false, false)
        children = []
    }

    func without(_ off: [String]) -> SDUIMenuEntry {
        var entry = self
        for at in entry.children.indices where off.contains(entry.children[at].action) { entry.children[at].disabled = true }
        return entry
    }

    func filled(from submenus: [SDUIMenuEntry]) -> SDUIMenuEntry {
        guard children.isEmpty, let shared = submenus.first(where: { $0.action == action }) else { return self }
        var entry = self
        entry.children = shared.children.map { child in
            var child = child
            child.disabled = child.disabled || child.action == now
            return child
        }
        return entry
    }
}

public struct SDUISwipe: Sendable, Equatable {
    public let leading: Bool
    public let icon: String?
    public let tone: String?
    /// A full swipe does nothing: the button needs its own tap.
    public let tap: Bool

    init?(_ value: JSONValue) {
        guard let edge = value["edge"]?.stringValue else { return nil }
        leading = edge == "leading"
        icon = value["icon"]?.stringValue
        tone = value["tone"]?.stringValue
        tap = value["tap"] == .bool(true)
    }
}

public struct SDUITreeRoot: Sendable, Equatable {
    public let path: String
    public let name: String
    public let asides: [String]

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let path = fields["path"]?.stringValue, let name = fields["name"]?.stringValue else { return nil }
        self.path = path
        self.name = name
        asides = fields["asides"]?.arrayValue?.compactMap(\.stringValue) ?? []
    }
}

public struct SDUITreeItem: Sendable, Equatable, Identifiable {
    public let item: SDUIItem
    public let tone: String?
    public let detailTone: String?
    public let detailFaint: Bool
    public let muted: Bool
    public let faint: Bool
    public let action: Bool
    public let hasChildren: Bool
    public let expanded: Bool
    public let children: [SDUITreeItem]
    public let badges: [SDUIHeaderBadge]
    public let changes: SDUIChanges?
    public let labelIcon: String?
    public let pinned: Bool
    public let open: String?
    public let mirrorOf: String?
    public let keepFolded: Bool
    public let fixed: Bool
    public let help: String?
    public let number: Int?
    public let place: String?
    public let mark: SDUITreeMark?
    public let trail: String?
    public let add: SDUITreeDock.Add?
    public let block: SDUITreeBlock?
    public let offer: String?
    public let thin: Bool
    public let waits: SDUITreeWaits?
    public let second: String?
    public let count: Int?
    public let opensList: Bool
    public let lines: Int
    public let wraps: Bool
    public let keep: String?
    public let menuOff: [String]
    /// The part of the list that has the other children of this row.
    public let part: String?
    /// How many children are only in that part.
    public let left: Int
    public let phoneTone: Bool
    public let touchIcon: String?
    public let touchDetail: String?
    /// The tone of the gradient at the right edge.
    public let edge: String?
    public let unread: Bool

    public var id: String { item.id }

    /// The label as VoiceOver reads it.
    public var spoken: String { unread ? item.label + ", unread" : item.label }

    public var target: String { mirrorOf ?? item.id }

    public var macTone: String? { phoneTone ? nil : tone }

    public var heading: Bool { action && hasChildren && (item.icon ?? "").isEmpty }

    public var opensPage: Bool { mirrorOf != nil || open != nil }

    public var foldable: Bool { hasChildren && !fixed }

    public var runs: Bool { heading && item.activity != nil }

    public var tap: SDUITreeTap {
        guard hasChildren else { return .select(target) }
        if opensPage { return .open(target, unfold: !expanded && !keepFolded && !fixed) }
        guard action else { return .select(target) }
        return fixed ? .none : .fold(expand: !expanded)
    }

    public var shownChildren: [SDUITreeItem] {
        expanded ? children : children.filter(\.pinned)
    }

    public var visibleItems: [SDUIItem] {
        [item] + shownChildren.flatMap(\.visibleItems)
    }

    public init?(_ value: JSONValue) {
        guard let item = SDUIItem(value), let fields = value.objectValue else { return nil }
        self.item = item
        tone = fields["tone"]?.stringValue
        detailTone = fields["detailTone"]?.stringValue
        detailFaint = fields["detailFaint"]?.boolValue ?? false
        muted = fields["muted"]?.boolValue ?? false
        faint = fields["faint"]?.boolValue ?? false
        action = fields["action"]?.boolValue ?? false
        hasChildren = fields["hasChildren"]?.boolValue ?? false
        expanded = fields["expanded"]?.boolValue ?? false
        children = fields["children"]?.arrayValue?.compactMap(SDUITreeItem.init) ?? []
        badges = fields["badges"]?.arrayValue?.compactMap(SDUIHeaderBadge.init) ?? []
        changes = fields["changes"].flatMap(SDUIChanges.init)
        labelIcon = fields["labelIcon"]?.stringValue
        pinned = fields["pinned"]?.boolValue ?? false
        open = fields["open"]?.stringValue
        mirrorOf = fields["mirrorOf"]?.stringValue
        keepFolded = fields["keepFolded"]?.boolValue ?? false
        fixed = fields["fixed"]?.boolValue ?? false
        help = fields["help"]?.stringValue
        number = fields["number"]?.numberValue.map(Int.init)
        place = fields["place"]?.stringValue
        mark = fields["mark"].flatMap(SDUITreeMark.init)
        trail = fields["trail"]?.stringValue
        add = SDUITreeDock.Add(fields["add"])
        block = fields["block"].flatMap(SDUITreeBlock.init)
        offer = fields["offer"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        thin = fields["thin"]?.boolValue ?? false
        waits = fields["waits"].flatMap(SDUITreeWaits.init)
        second = fields["second"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        count = fields["count"]?.numberValue.map(Int.init)
        opensList = fields["opensList"]?.boolValue ?? false
        lines = max(1, Int(fields["lines"]?.numberValue ?? 1))
        wraps = fields["wrap"]?.boolValue ?? false
        keep = fields["keep"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        menuOff = fields["menuOff"]?.arrayValue?.compactMap(\.stringValue) ?? []
        part = fields["part"]?.stringValue
        left = fields["left"]?.numberValue.map(Int.init) ?? 0
        phoneTone = fields["phoneTone"]?.boolValue ?? false
        touchIcon = fields["touchIcon"]?.stringValue
        touchDetail = fields["touchDetail"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        edge = fields["edge"]?.stringValue
        unread = fields["unread"]?.boolValue ?? false
    }
}

public struct SDUITreeWaits: Sendable, Equatable {
    public let count: Int
    public let text: String

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let count = fields["count"]?.numberValue, let text = fields["text"]?.stringValue else { return nil }
        self.count = Int(count)
        self.text = text
    }
}

public struct SDUITreeBlock: Sendable, Equatable {
    public let tone: String
    public let fill: Bool

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let tone = fields["tone"]?.stringValue else { return nil }
        self.tone = tone
        fill = fields["fill"]?.boolValue ?? false
    }
}

public struct SDUITreeMark: Sendable, Equatable {
    public let monogram: String
    public let label: String

    public init(monogram: String, label: String) {
        self.monogram = monogram
        self.label = label
    }

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let monogram = fields["monogram"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        self.init(monogram: monogram, label: label)
    }
}

public struct SDUITreeDock: Sendable, Equatable, Identifiable {
    public struct Add: Sendable, Equatable {
        public let action: String
        public let label: String
        public let help: String?
        public let icon: String?

        public init?(_ value: JSONValue?) {
            guard let fields = value?.objectValue, let action = fields["action"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
            self.action = action
            self.label = label
            help = fields["help"]?.stringValue
            icon = fields["icon"]?.stringValue
        }
    }

    public let id: String
    public let label: String
    public let icon: String?
    public let detail: String?
    public let state: String?
    public let attention: Bool
    public let expanded: Bool
    public let rows: [SDUITreeItem]
    public let depths: [String: Int]
    public let add: Add?
    public let cap: Int
    public let open: String?
    public let activity: String?

    public init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        self.id = id
        self.label = label
        icon = fields["icon"]?.stringValue
        detail = fields["detail"]?.stringValue
        state = fields["state"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        attention = fields["attention"]?.boolValue ?? false
        expanded = fields["expanded"]?.boolValue ?? false
        open = fields["open"]?.stringValue
        activity = fields["activity"]?.stringValue
        var flat: [SDUITreeItem] = []
        var depths: [String: Int] = [:]
        func walk(_ values: [JSONValue], _ depth: Int) {
            for value in values {
                guard var row = value.objectValue else { continue }
                let children = row.removeValue(forKey: "children")?.arrayValue ?? []
                guard let item = SDUITreeItem(.object(row)) else { continue }
                flat.append(item)
                depths[item.id] = depth
                if !item.hasChildren { walk(children, depth + 1) }
            }
        }
        walk(fields["rows"]?.arrayValue ?? [], 0)
        rows = flat
        self.depths = depths
        add = Add(fields["add"])
        cap = max(1, Int(fields["cap"]?.numberValue ?? 6))
    }
}

public struct SDUIChanges: Sendable, Equatable {
    public let added: Int
    public let removed: Int

    public init(added: Int, removed: Int) {
        self.added = added
        self.removed = removed
    }

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let added = fields["added"]?.numberValue, let removed = fields["removed"]?.numberValue else { return nil }
        self.added = Int(added)
        self.removed = Int(removed)
    }
}

public struct SDUIHeaderBadge: Sendable, Equatable {
    public let text: String
    public let tone: String?
    public let outline: Bool
    public let id: String?
    public let action: String?
    public let icon: String?
    public let help: String?
    public let waits: Bool

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let text = fields["text"]?.stringValue else { return nil }
        waits = fields["waits"]?.boolValue ?? false
        self.text = text
        tone = fields["tone"]?.stringValue
        outline = fields["outline"]?.boolValue ?? false
        id = fields["id"]?.stringValue
        action = fields["action"]?.stringValue
        icon = fields["icon"]?.stringValue
        help = fields["help"]?.stringValue
    }
}

public struct SDUIHeaderSession: Sendable, Equatable, Identifiable {
    public let id: String
    public let label: String
    public let icon: String?
    public let tone: String?

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let id = fields["id"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        self.id = id
        self.label = label
        icon = fields["icon"]?.stringValue
        tone = fields["tone"]?.stringValue
    }
}

public struct SDUIHeaderDetail: Sendable, Equatable {
    public let label: String
    public let value: String

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let label = fields["label"]?.stringValue, let value = fields["value"]?.stringValue else { return nil }
        self.label = label
        self.value = value
    }
}

public enum MaterialSection: String, CaseIterable, Sendable {
    case waiting = "Needs you"
    case decisions = "Decisions"
    case documents = "Documents"

    public init(waiting: Bool, decision: Bool) {
        self = waiting ? .waiting : (decision ? .decisions : .documents)
    }

    public var previewCount: Int {
        switch self {
        case .waiting: .max
        case .decisions: 3
        case .documents: 2
        }
    }
}

/// One row of Materials: an answer or a document of a session.
public struct SDUIMaterial: Identifiable, Equatable, Sendable {
    public let id: String
    public let section: MaterialSection
    public let title: String
    public let detail: String
    public let path: String?
    public let at: Date?
    public let waits: Bool
    public let gone: String?
    public let message: Bool

    public init?(_ json: JSONValue) {
        guard let id = json["id"]?.stringValue, let title = json["title"]?.stringValue else { return nil }
        self.id = id
        self.title = title
        detail = json["detail"]?.stringValue ?? ""
        path = json["path"]?.stringValue
        at = json["at"]?.stringValue.flatMap { try? Date($0, strategy: Date.ISO8601FormatStyle(includingFractionalSeconds: $0.contains("."))) }
        waits = json["waits"]?.boolValue == true
        section = MaterialSection(waiting: waits, decision: json["kind"]?.stringValue == "decision")
        gone = json["gone"]?.stringValue
        message = json["message"]?.boolValue == true
    }

    /// The hour of today, else the day.
    public func time(now: Date) -> String? {
        guard let at else { return nil }
        if Calendar.current.isDate(at, inSameDayAs: now) {
            return at.formatted(.verbatim("\(hour: .twoDigits(clock: .twentyFourHour, hourCycle: .zeroBased)):\(minute: .twoDigits)", locale: Locale(identifier: "en_US_POSIX"), timeZone: .current, calendar: .current))
        }
        return at.formatted(.dateTime.month(.abbreviated).day().locale(Locale(identifier: "en_US")))
    }
}

public struct SDUIHeaderMaterials: Sendable, Equatable {
    public let session: String
    public let waiting: Int
    /// The Mac says that the list is empty. False when it does not know, or is too old to say.
    public let none: Bool

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let session = fields["session"]?.stringValue else { return nil }
        self.session = session
        none = fields["none"]?.boolValue ?? false
        waiting = fields["waiting"]?.numberValue.map(Int.init) ?? 0
    }
}

public struct SDUIHeaderContext: Sendable, Equatable {
    public let fill: Int
    public let tone: String?

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let fill = fields["fill"]?.numberValue else { return nil }
        self.fill = Int(fill)
        tone = fields["tone"]?.stringValue
    }
}

public struct SDUIReposSegment: Sendable, Equatable {
    public let text: String
    public let tone: String?

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let text = fields["text"]?.stringValue else { return nil }
        self.text = text
        tone = fields["tone"]?.stringValue
    }
}

public struct SDUIImpactRow: Sendable, Equatable, Identifiable {
    public let id: String
    public let icon: String
    public let tone: String?
    public let title: String
    public let count: String?

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let id = fields["id"]?.stringValue, let icon = fields["icon"]?.stringValue, let title = fields["title"]?.stringValue else { return nil }
        self.id = id
        self.icon = icon
        self.title = title
        tone = fields["tone"]?.stringValue
        count = fields["count"]?.stringValue
    }
}

public struct SDUIReposRow: Sendable, Equatable, Identifiable {
    public let id: String
    public let order: Int
    public let name: String
    public let landsBy: String
    public let landsIcon: String?
    public let source: String?
    public let state: String
    public let tone: String?
    public let icon: String?
    public let opens: Bool
    public let open: Bool
    public let cursor: Bool
    public let tail: String?
    public let note: String?
    public let actions: String?

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let id = fields["id"]?.stringValue, let name = fields["name"]?.stringValue,
              let landsBy = fields["landsBy"]?.stringValue, let state = fields["state"]?.stringValue else { return nil }
        self.id = id
        order = fields["order"]?.numberValue.flatMap { Int(exactly: $0) } ?? 0
        self.name = name
        self.landsBy = landsBy
        landsIcon = fields["landsIcon"]?.stringValue
        source = fields["source"]?.stringValue
        self.state = state
        tone = fields["tone"]?.stringValue
        icon = fields["icon"]?.stringValue
        opens = fields["opens"]?.boolValue ?? false
        open = fields["open"]?.boolValue ?? false
        cursor = fields["cursor"]?.boolValue ?? false
        tail = fields["tail"]?.stringValue
        note = fields["note"]?.stringValue
        actions = fields["actions"]?.stringValue
    }
}

public struct SDUIOption: Sendable, Equatable, Identifiable {
    public let value: String
    public let label: String

    public var id: String { value }

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let value = fields["value"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        self.value = value
        self.label = label
    }
}

public struct SDUIPicker: Sendable, Equatable, Identifiable {
    public let id: String
    public let title: String?
    public let help: String?
    public let value: String
    public let options: [SDUIOption]
    public let toggle: Bool
    public let section: String?

    public var isOn: Bool {
        value == "true"
    }

    public var current: String {
        options.first { $0.value == value }?.label ?? value
    }

    public var label: String {
        guard let title else { return current }
        return "\(title): \(current)"
    }

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let id = fields["id"]?.stringValue, let value = fields["value"]?.stringValue else { return nil }
        self.id = id
        title = fields["title"]?.stringValue
        help = fields["help"]?.stringValue
        self.value = value
        options = fields["options"]?.arrayValue?.compactMap(SDUIOption.init) ?? []
        toggle = fields["toggle"]?.boolValue ?? false
        section = fields["section"]?.stringValue
    }
}

public struct ComposerChipPart: Sendable, Equatable, Identifiable {
    public let text: String
    public let title: String
    public let menu: String?
    public let help: String?
    public let nonDefault: Bool

    public var id: String { menu ?? (title.isEmpty ? "agent" : "text:" + title) }

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let text = fields["text"]?.stringValue else { return nil }
        self.text = text
        title = fields["title"]?.stringValue ?? ""
        menu = fields["menu"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        help = fields["help"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        nonDefault = fields["nonDefault"]?.boolValue ?? false
    }

    public func pickers(in all: [SDUIPicker]) -> [SDUIPicker] {
        guard let menu else { return [] }
        return all.filter { $0.section == menu }
    }
}

public struct SDUIChoiceOption: Sendable, Equatable, Identifiable {
    public let value: String
    public let label: String
    public let description: String?
    public let shortcut: String?
    public let hint: String?
    public let on: Bool
    public let aside: SDUIChoiceAside?
    public let more: Bool

    public var id: String { value }

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let value = fields["value"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        self.value = value
        self.label = label
        description = fields["description"]?.stringValue
        shortcut = fields["shortcut"]?.stringValue
        hint = fields["hint"]?.stringValue
        on = fields["on"]?.boolValue ?? false
        aside = fields["aside"].flatMap(SDUIChoiceAside.init)
        more = fields["more"]?.boolValue ?? false
    }
}

public struct SDUIChoiceAside: Sendable, Equatable {
    public let id: String
    public let state: String

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let id = fields["id"]?.stringValue else { return nil }
        self.id = id
        state = fields["state"]?.stringValue ?? "open"
    }
}

public struct SDUIComposerDraft: Sendable, Equatable {
    public let text: String
    public let rev: Int

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let text = fields["text"]?.stringValue, let rev = fields["rev"]?.numberValue.flatMap({ Int(exactly: $0) }) else { return nil }
        self.text = text
        self.rev = rev
    }
}

public struct SDUIChoiceOther: Sendable, Equatable {
    public let id: String
    public let label: String
    public let placeholder: String?
    public let shortcut: String?
    public let hint: String?
    public let on: Bool
    public let value: String?
    public let focus: Int
    public let aside: SDUIChoiceAside?

    public init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let id = fields["id"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        self.id = id
        self.label = label
        placeholder = fields["placeholder"]?.stringValue
        shortcut = fields["shortcut"]?.stringValue
        hint = fields["hint"]?.stringValue
        on = fields["on"]?.boolValue ?? false
        value = fields["value"]?.stringValue
        focus = fields["focus"]?.numberValue.flatMap { Int(exactly: $0) } ?? 0
        aside = fields["aside"].flatMap(SDUIChoiceAside.init)
    }
}

public struct SDUIColumn: Sendable, Equatable, Identifiable {
    public enum Align: String, Sendable {
        case left
        case right
    }

    public static let minFlexibleWidth: Double = 200

    public let id: String
    public let title: String
    public let align: Align
    public let width: Double?
    public let truncate: SDUITruncate
    public let priority: Int
    public let under: String?

    public init(id: String, title: String, align: Align, width: Double?, truncate: SDUITruncate = .tail, priority: Int = 0, under: String? = nil) {
        self.id = id
        self.title = title
        self.align = align
        self.width = width
        self.truncate = truncate
        self.priority = priority
        self.under = under
    }

    public init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let title = fields["title"]?.stringValue else { return nil }
        let width = fields["width"]?.numberValue ?? 0
        self.init(
            id: id,
            title: title,
            align: fields["align"]?.stringValue.flatMap(Align.init) ?? .left,
            width: width > 0 ? width : nil,
            truncate: fields["truncate"]?.stringValue.flatMap(SDUITruncate.init) ?? .tail,
            priority: max(Int(fields["priority"]?.numberValue ?? 0), 0),
            under: fields["under"]?.stringValue
        )
    }

    public func scaled(_ factor: Double) -> SDUIColumn {
        SDUIColumn(id: id, title: title, align: align, width: width.map { $0 * factor }, truncate: truncate, priority: priority, under: under)
    }

    public func underText(_ text: String, first: Bool) -> String {
        guard !text.isEmpty else { return "" }
        guard first else { return title + " " + text }
        let parts = text.split(separator: SDUIItem.separator, maxSplits: 1).map(String.init)
        let word = title.lowercased()
        return ([parts[0] + " " + (parts[0] == "1" && word.hasSuffix("s") ? String(word.dropLast()) : word)] + parts.dropFirst()).joined(separator: SDUIItem.separator)
    }

    public static func visible(_ columns: [SDUIColumn], width: Double, gutter: Double) -> [Int] {
        var shown = Array(columns.indices)
        guard width > 0 else { return shown }
        func needed() -> Double {
            let spacing = gutter * Double(max(shown.count - 1, 0))
            return shown.reduce(spacing) { $0 + (columns[$1].width ?? minFlexibleWidth) }
        }
        while needed() > width, let drop = shown.filter({ columns[$0].priority > 0 }).max(by: { columns[$0].priority < columns[$1].priority }) {
            shown.removeAll { $0 == drop }
        }
        return shown
    }
}

public struct SDUISpark: Sendable, Equatable {
    public let values: [Double]
    public let max: Double

    public init(values: [Double], max: Double) {
        self.values = values
        self.max = max
    }

    public init?(values: JSONValue?, max: JSONValue?) {
        guard let max = max?.numberValue, max > 0 else { return nil }
        self.init(values: values?.arrayValue?.compactMap(\.numberValue) ?? [], max: max)
    }
}

public struct SDUICell: Sendable, Equatable {
    public struct Link: Sendable, Equatable {
        public let action: String
        public let label: String

        public init(action: String, label: String) {
            self.action = action
            self.label = label
        }
    }

    public let text: String
    public let detail: String?
    public let bar: Double?
    public let tone: String?
    public let spark: SDUISpark?
    public let since: Date?
    public let link: Link?
    public let textLink: Bool
    public let wraps: Bool

    public init(text: String, detail: String? = nil, bar: Double?, tone: String?, spark: SDUISpark?, since: Date? = nil, link: Link? = nil, textLink: Bool = false, wraps: Bool = false) {
        self.text = text
        self.detail = detail
        self.bar = bar
        self.tone = tone
        self.spark = spark
        self.since = since
        self.link = link
        self.textLink = textLink && link != nil
        self.wraps = wraps
    }

    public static let empty = SDUICell(text: "", bar: nil, tone: nil, spark: nil)

    public var quiet: Bool { tone == "muted" }

    public static func elapsed(since start: Date, now: Date) -> String {
        let interval = now.timeIntervalSince(start)
        let seconds = interval > 0 ? Int(Swift.min(interval, 1e10)) : 0
        let two = { (v: Int) in v < 10 ? "0\(v)" : "\(v)" }
        return "\(seconds / 3600):\(two(seconds / 60 % 60)):\(two(seconds % 60))"
    }

    public init(_ value: JSONValue) {
        let fields = value.objectValue ?? [:]
        let spark = fields["spark"]?.objectValue
        let tone = fields["tone"]?.stringValue
        self.init(
            text: fields["text"]?.stringValue ?? "",
            detail: fields.text("detail"),
            bar: fields["bar"]?.numberValue.map { Swift.min(Swift.max($0, 0), 1) },
            tone: tone?.isEmpty == false ? tone : nil,
            spark: spark.flatMap { SDUISpark(values: $0["values"], max: $0["max"]) },
            since: fields["since"]?.numberValue.flatMap { $0 > 0 ? Date(timeIntervalSince1970: $0) : nil },
            link: fields["action"]?.stringValue.flatMap { action in
                guard let label = fields["label"]?.stringValue, !action.isEmpty, !label.isEmpty else { return nil }
                return Link(action: action, label: label)
            },
            textLink: fields["link"]?.boolValue ?? false,
            wraps: fields["wrap"]?.boolValue ?? false
        )
    }
}

public struct SDUITableRow: Sendable, Equatable, Identifiable {
    public let id: String
    public let depth: Int
    public let hasChildren: Bool
    public let expanded: Bool
    public let muted: Bool
    public let group: Bool
    public let cells: [SDUICell]
    public let was: [SDUICell]

    public init(id: String, depth: Int, hasChildren: Bool, expanded: Bool, muted: Bool, group: Bool = false, cells: [SDUICell], was: [SDUICell] = []) {
        self.id = id
        self.depth = depth
        self.hasChildren = hasChildren
        self.expanded = expanded
        self.muted = muted
        self.group = group
        self.cells = cells
        self.was = was
    }

    public func cell(_ index: Int) -> SDUICell { cells.indices.contains(index) ? cells[index] : .empty }

    public var before: SDUITableRow? {
        was.isEmpty ? nil : SDUITableRow(id: id + "/was", depth: depth + 1, hasChildren: false, expanded: false, muted: true, cells: was)
    }

    public init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue else { return nil }
        self.init(
            id: id,
            depth: fields["depth"]?.numberValue.map { Swift.max(Int($0), 0) } ?? 0,
            hasChildren: fields["hasChildren"]?.boolValue ?? false,
            expanded: fields["expanded"]?.boolValue ?? false,
            muted: fields["muted"]?.boolValue ?? false,
            group: fields["group"]?.boolValue ?? false,
            cells: fields["cells"]?.arrayValue?.map(SDUICell.init) ?? [],
            was: fields["was"]?.arrayValue?.map(SDUICell.init) ?? []
        )
    }
}

public struct SDUISort: Sendable, Equatable {
    public let column: String
    public let desc: Bool

    public init(column: String, desc: Bool) {
        self.column = column
        self.desc = desc
    }

    public var value: JSONValue {
        .object(["column": .string(column), "desc": .bool(desc)])
    }

    public static func next(clicking column: SDUIColumn, current: SDUISort?) -> SDUISort {
        if let current, current.column == column.id {
            return SDUISort(column: column.id, desc: !current.desc)
        }
        return SDUISort(column: column.id, desc: column.align == .right)
    }
}

public struct SDUIChild: Sendable, Equatable, Identifiable {
    public let id: String
    public let node: SDUINode
}

extension SDUINode {
    public var identifiedChildren: [SDUIChild] {
        children.enumerated().map { index, child in
            SDUIChild(id: child.id ?? "\(child.type)@\(index)", node: child)
        }
    }

    public func string(_ key: String) -> String? {
        props[key]?.stringValue
    }

    public func bool(_ key: String) -> Bool? {
        props[key]?.boolValue
    }

    public var docLinks: [String: String] {
        props["docLinks"]?.objectValue?.compactMapValues(\.stringValue) ?? [:]
    }

    public var docCards: [DocCard] {
        DocCard.list(props["docCards"])
    }

    public var sentAt: Date? {
        MessageTime.parse(string("at"))
    }

    public var images: [ImageRef] {
        ImageRef.list(props["images"])
    }

    public var flushStack: Bool { type == "stack" && (placesItself || children.contains(where: \.placesItself)) }

    private var placesItself: Bool {
        guard type == "stack" else { return false }
        return bool("wrap") == true || bool("labelled") == true || string("action") != nil || ["quote", "icon", "rule"].contains(string("inset"))
    }

    public var shots: [SDUIShot] {
        props["items"]?.arrayValue?.compactMap(SDUIShot.init) ?? []
    }

    public var imageLinks: [String: String] {
        props["imageLinks"]?.objectValue?.compactMapValues(\.stringValue) ?? [:]
    }

    public var taskLinks: [String: String] {
        props["taskLinks"]?.objectValue?.compactMapValues(\.stringValue) ?? [:]
    }

    public var cardLinks: [String: CardLink] {
        props["cardLinks"]?.objectValue?.compactMapValues { CardLink($0) } ?? [:]
    }

    public var codeLinks: [String: CodeLink] {
        props["codeLinks"]?.objectValue?.compactMapValues { CodeLink($0) } ?? [:]
    }

    public func items() -> [SDUIItem] {
        props["items"]?.arrayValue?.compactMap(SDUIItem.init) ?? []
    }

    public func phoneItems() -> [SDUIPhoneItem]? {
        props["phoneItems"]?.arrayValue?.compactMap(SDUIPhoneItem.init)
    }

    public var pickLocal: Bool { bool("pickLocal") == true }
    public var keepsOrder: Bool { bool("keepOrder") == true }
    public var pageKeys: Bool { bool("pageKeys") == true }

    public func listFilter() -> SDUIListFilter? {
        SDUIListFilter(props["filter"])
    }

    public func listCreate() -> SDUIListCreate? {
        SDUIListCreate(props["create"])
    }

    public func treeItems() -> [SDUITreeItem] {
        props["items"]?.arrayValue?.compactMap(SDUITreeItem.init) ?? []
    }

    public func treeRoots() -> [SDUITreeRoot] {
        props["roots"]?.arrayValue?.compactMap(SDUITreeRoot.init) ?? []
    }

    public static func historyMenu(_ groups: JSONValue?, row: String) -> [JSONValue]? {
        groups?.arrayValue?.first { $0["items"]?.arrayValue?.contains(.string(row)) == true }?["menu"]?.arrayValue
    }

    public func rowMenu(_ item: SDUITreeItem) -> [SDUIMenuEntry] {
        if item.item.menu.isEmpty, let menu = Self.historyMenu(props["historyMenus"], row: item.id) {
            let submenus = props["submenus"]?.arrayValue?.compactMap(SDUIMenuEntry.init) ?? []
            return menu.compactMap(SDUIMenuEntry.init).map { $0.filled(from: submenus) }
        }
        guard item.item.menu.isEmpty, !item.hasChildren || item.mirrorOf != nil else {
            let submenus = props["submenus"]?.arrayValue?.compactMap(SDUIMenuEntry.init) ?? []
            return submenus.isEmpty ? item.item.menu : item.item.menu.map { $0.filled(from: submenus) }
        }
        let shared = props["rowMenu"]?.arrayValue?.compactMap(SDUIMenuEntry.init) ?? []
        return shared.filter { !item.menuOff.contains($0.action) }.map { $0.without(item.menuOff) }
    }

    public var titleMenu: [SDUIMenuEntry] {
        let entries = props["menu"]?.arrayValue?.compactMap(SDUIMenuEntry.init) ?? []
        return askPerson == nil ? entries : [SDUIMenuEntry(action: SDUIAskPerson.action, label: SDUIAskPerson.label)] + entries
    }

    public func headerSegments() -> [String] {
        props["segments"]?.arrayValue?.compactMap(\.stringValue) ?? []
    }

    public var headerMaterials: SDUIHeaderMaterials? { props["materials"].flatMap(SDUIHeaderMaterials.init) }


    public var quiet: Bool { bool("quiet") == true }

    public func treeDock() -> [SDUITreeDock] {
        props["dock"]?.arrayValue?.compactMap(SDUITreeDock.init) ?? []
    }

    public var askForm: SDUINode? {
        type == "ask" ? SDUINode(type: "form", id: id, props: props, children: children) : nil
    }

    public var menuWords: SDUIMenuWords? { SDUIMenuWords(props["menu"]) }

    public func keyEntries() -> [SDUIKeyEntry] {
        props["entries"]?.arrayValue?.compactMap(SDUIKeyEntry.init) ?? []
    }

    public func routeSteps() -> [SDUIRouteStep] {
        props["steps"]?.arrayValue?.compactMap(SDUIRouteStep.init) ?? []
    }

    public var showsStepSession: Bool {
        let node = self
        return node.type == "route" && node.routeSteps().contains(where: \.selected) || node.children.contains(where: \.showsStepSession)
    }

    public var headerEpic: SDUIEpicLink? { SDUIEpicLink(props["epic"]) }

    public var headerBack: SDUIHeaderBack? { SDUIHeaderBack(props["back"]) }

    public func headerBadges() -> [SDUIHeaderBadge] {
        props["badges"]?.arrayValue?.compactMap(SDUIHeaderBadge.init) ?? []
    }

    public func headerSessions() -> [SDUIHeaderSession] {
        props["sessions"]?.arrayValue?.compactMap(SDUIHeaderSession.init) ?? []
    }

    public var headerRest: [SDUIChild] {
        identifiedChildren.filter { $0.node.bool("rest") == true }
    }

    public func headerDetails() -> [SDUIHeaderDetail] {
        props["details"]?.arrayValue?.compactMap(SDUIHeaderDetail.init) ?? []
    }

    public var headerContext: SDUIHeaderContext? {
        props["context"].flatMap(SDUIHeaderContext.init)
    }

    public var headerField: SDUIChild? {
        identifiedChildren.first { $0.node.type == "textField" }
    }

    public var headerTabs: SDUIChild? {
        identifiedChildren.first { $0.node.type == "tabs" }
    }

    public var headerButtons: [SDUIChild] {
        identifiedChildren.filter { !["textField", "tabs"].contains($0.node.type) && $0.id != headerStop?.id && $0.node.bool("pill") != true && $0.node.bool("corner") != true && $0.id != headerFullLog?.id }
    }

    /// The button that shows the full log of the chat on the same page. A client places it by itself.
    public var headerFullLog: SDUIChild? {
        identifiedChildren.first { $0.node.type == "button" && $0.node.string("clientAction") == "fullLog" }
    }

    public var headerCorner: SDUIChild? {
        identifiedChildren.first { $0.node.type == "button" && $0.node.bool("corner") == true }
    }

    public var headerPill: SDUIChild? {
        identifiedChildren.first { $0.node.bool("pill") == true }
    }

    public func reposSummary() -> [SDUIReposSegment] {
        props["summary"]?.arrayValue?.compactMap(SDUIReposSegment.init) ?? []
    }

    public func reposRows() -> [SDUIReposRow] {
        props["rows"]?.arrayValue?.compactMap(SDUIReposRow.init) ?? []
    }

    public func impactRows() -> [SDUIImpactRow] {
        props["rows"]?.arrayValue?.compactMap(SDUIImpactRow.init) ?? []
    }

    public var headerStatusTone: String? {
        if let tone = string("statusTone") { return tone }
        return switch string("status") {
        case "running", "childrenRunning", "review", "asksParent": "accent"
        case "waiting", "asks", "childrenWaiting": "warning"
        case "error": "danger"
        default: nil
        }
    }

    public var headerStop: SDUIChild? {
        guard string("status") != nil else { return nil }
        return identifiedChildren.first { $0.node.type == "button" && $0.node.string("action") == "stop" }
    }

    public var headerBar: [SDUIChild] {
        headerButtons.filter { $0.node.bool("overflow") != true }
    }

    public var headerEnd: [SDUIChild] {
        headerBar.filter { $0.node.string("side") == "end" }
    }

    public var headerWays: [SDUIChild] {
        headerBar.filter { $0.node.string("side") != "end" }
    }

    public var headerState: SDUIHeaderState? {
        props["state"].flatMap(SDUIHeaderState.init)
    }

    public func headerOverflow() -> (shown: [SDUIChild], more: [SDUIChild]) {
        let all = headerButtons
        let shown = Array(headerBar.filter { $0.node.string("variant") != "danger" }.prefix(3))
        let ids = Set(shown.map(\.id))
        return (shown, all.filter { !ids.contains($0.id) })
    }

    public func options() -> [SDUIOption] {
        props["options"]?.arrayValue?.compactMap(SDUIOption.init) ?? []
    }

    public func choiceOptions() -> [SDUIChoiceOption] {
        props["options"]?.arrayValue?.compactMap(SDUIChoiceOption.init) ?? []
    }

    public func composerDraft() -> SDUIComposerDraft? {
        props["draft"].flatMap(SDUIComposerDraft.init)
    }

    public func choiceOther() -> SDUIChoiceOther? {
        props["other"].flatMap(SDUIChoiceOther.init)
    }

    public func columns() -> [SDUIColumn] {
        props["columns"]?.arrayValue?.compactMap(SDUIColumn.init) ?? []
    }

    public func tableRows() -> [SDUITableRow] {
        props["rows"]?.arrayValue?.compactMap(SDUITableRow.init) ?? []
    }

    public var tableColumnLayout: Bool { string("layout") == "columns" }

    public func tableSort() -> SDUISort? {
        guard let fields = props["sort"]?.objectValue, let column = fields["column"]?.stringValue, !column.isEmpty else { return nil }
        return SDUISort(column: column, desc: fields["desc"]?.boolValue ?? false)
    }

    public func spark() -> SDUISpark? {
        SDUISpark(values: props["values"], max: props["max"])
    }

    public func sparklineHeight() -> Double? {
        props["height"]?.numberValue.flatMap { $0 > 0 ? $0 : nil }
    }

    public func confirmation() -> String? {
        string("confirm").flatMap { $0.isEmpty ? nil : $0 }
    }

    public func confirmMessage() -> String? {
        string("confirmMessage").flatMap { $0.isEmpty ? nil : $0 }
    }

    public func diffLines() -> [DiffLine] {
        props["lines"]?.arrayValue?.compactMap { line in
            guard let text = line["text"]?.stringValue else { return nil }
            switch line["sign"]?.stringValue {
            case "+": return DiffLine(text: text, kind: .added)
            case "-": return DiffLine(text: text, kind: .removed)
            default: return DiffLine(text: text, kind: .context)
            }
        } ?? []
    }

    public func diffFolds() -> Bool {
        bool("fold") == true
    }

    public func confirmActionTitle() -> String {
        let label = string("label") ?? ""
        let title = label.hasSuffix("…") ? String(label.dropLast()) : label
        return title.isEmpty ? "OK" : title
    }
}

public enum SDUITreeTap: Equatable, Sendable {
    case select(String)
    case open(String, unfold: Bool)
    case fold(expand: Bool)
    case none
}

public struct SDUIPhoneItem: Sendable, Equatable, Identifiable {
    public struct Deadline: Sendable, Equatable {
        public let at: Date
        public let by: String
    }

    public let id: String
    public let label: String
    public let detail: String?
    public let icon: String?
    public let section: Bool
    public let faint: Bool
    public let since: Date?
    public let deadline: Deadline?

    public init(_ item: SDUIItem) {
        id = item.id
        label = item.label
        detail = item.detail
        icon = item.icon
        section = item.section
        faint = item.faint
        since = nil
        deadline = nil
    }

    public init?(_ value: JSONValue) {
        guard let id = value["id"]?.stringValue, let label = value["label"]?.stringValue else { return nil }
        self.id = id
        self.label = label
        detail = value["detail"]?.stringValue
        icon = value["icon"]?.stringValue
        section = value["section"]?.boolValue ?? false
        faint = value["faint"]?.boolValue ?? false
        since = value["since"]?.stringValue.flatMap(Date.parseRFC3339)
        deadline = value["deadline"].flatMap { value in
            value["at"]?.stringValue.flatMap(Date.parseRFC3339).map { Deadline(at: $0, by: value["by"]?.stringValue ?? "") }
        }
    }
}

extension SDUINode {
    /// A label at the left of a field of several lines: the label stands on the first line of the field, not at its middle.
    public var labelsLines: Bool {
        guard type == "stack", string("direction") == "horizontal", string("align") == nil,
              let label = children.first, label.type == "text", label.string("style") == "muted" else { return false }
        return children.dropFirst().contains { $0.severalLines || $0.type == "form" && $0.children.first?.severalLines == true }
    }

    private var severalLines: Bool { type == "textField" && (props["lines"]?.numberValue ?? 0) >= 2 }
}
