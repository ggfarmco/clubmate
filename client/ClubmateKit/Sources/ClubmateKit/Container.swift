import CoreGraphics
import Foundation

import ClubmateProtocol

public typealias PartID = String

public enum Axis: String, Codable, Sendable {
    case right
    case down
}

public enum Direction: Sendable {
    case left
    case right
    case up
    case down
}

public enum Place: Equatable, Sendable {
    case sidebar
    case part(PartID)
}

public struct Part: Codable, Equatable, Identifiable, Sendable {
    public var id: PartID
    public var activity: String?

    public init(id: PartID, activity: String? = nil) {
        self.id = id
        self.activity = activity
    }
}

public struct Divider: Equatable, Sendable {
    public var index: Int
    public var axis: Axis
    public var ratio: Double
    public var rect: CGRect
}

public indirect enum Node: Codable, Equatable, Sendable {
    case part(Part)
    case split(axis: Axis, ratio: Double, first: Node, second: Node)

    public static let minWidth: CGFloat = 240
    public static let minHeight: CGFloat = 160

    private enum CodingKeys: String, CodingKey {
        case part
        case axis
        case ratio
        case first
        case second
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        if let part = try container.decodeIfPresent(Part.self, forKey: .part) {
            self = .part(part)
            return
        }
        self = .split(
            axis: try container.decode(Axis.self, forKey: .axis),
            ratio: try container.decode(Double.self, forKey: .ratio),
            first: try container.decode(Node.self, forKey: .first),
            second: try container.decode(Node.self, forKey: .second)
        )
    }

    public func encode(to encoder: any Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        switch self {
        case .part(let part):
            try container.encode(part, forKey: .part)
        case .split(let axis, let ratio, let first, let second):
            try container.encode(axis, forKey: .axis)
            try container.encode(ratio, forKey: .ratio)
            try container.encode(first, forKey: .first)
            try container.encode(second, forKey: .second)
        }
    }

    public var parts: [Part] {
        switch self {
        case .part(let part): [part]
        case .split(_, _, let first, let second): first.parts + second.parts
        }
    }

    public func part(_ id: PartID) -> Part? {
        parts.first { $0.id == id }
    }

    public func contains(_ id: PartID) -> Bool {
        part(id) != nil
    }

    func mapping(_ change: (Part) -> Part) -> Node {
        switch self {
        case .part(let part): .part(change(part))
        case .split(let axis, let ratio, let first, let second): .split(axis: axis, ratio: ratio, first: first.mapping(change), second: second.mapping(change))
        }
    }

    func replacing(_ id: PartID, with node: Node) -> Node {
        switch self {
        case .part(let part): part.id == id ? node : self
        case .split(let axis, let ratio, let first, let second): .split(axis: axis, ratio: ratio, first: first.replacing(id, with: node), second: second.replacing(id, with: node))
        }
    }

    func removing(_ id: PartID) -> (node: Node?, near: PartID?) {
        guard case .split(let axis, let ratio, let first, let second) = self else {
            if case .part(let part) = self, part.id == id { return (nil, nil) }
            return (self, nil)
        }
        if case .part(let part) = first, part.id == id { return (second, second.parts.first?.id) }
        if case .part(let part) = second, part.id == id { return (first, first.parts.last?.id) }
        if first.contains(id) {
            let (node, near) = first.removing(id)
            return (node.map { .split(axis: axis, ratio: ratio, first: $0, second: second) }, near)
        }
        let (node, near) = second.removing(id)
        return (node.map { .split(axis: axis, ratio: ratio, first: first, second: $0) }, near)
    }

    var minimum: CGSize {
        switch self {
        case .part: CGSize(width: Self.minWidth, height: Self.minHeight)
        case .split(let axis, _, let first, let second):
            switch axis {
            case .right: CGSize(width: first.minimum.width + second.minimum.width, height: max(first.minimum.height, second.minimum.height))
            case .down: CGSize(width: max(first.minimum.width, second.minimum.width), height: first.minimum.height + second.minimum.height)
            }
        }
    }

    static func cut(_ rect: CGRect, _ axis: Axis, _ ratio: Double) -> (CGRect, CGRect) {
        switch axis {
        case .right:
            let width = rect.width * ratio
            return (CGRect(x: rect.minX, y: rect.minY, width: width, height: rect.height), CGRect(x: rect.minX + width, y: rect.minY, width: rect.width - width, height: rect.height))
        case .down:
            let height = rect.height * ratio
            return (CGRect(x: rect.minX, y: rect.minY, width: rect.width, height: height), CGRect(x: rect.minX, y: rect.minY + height, width: rect.width, height: rect.height - height))
        }
    }

    public func frames(in rect: CGRect) -> [PartID: CGRect] {
        switch self {
        case .part(let part):
            return [part.id: rect]
        case .split(let axis, let ratio, let first, let second):
            let (a, b) = Self.cut(rect, axis, ratio)
            return first.frames(in: a).merging(second.frames(in: b)) { $1 }
        }
    }

    public func dividers(in rect: CGRect) -> [Divider] {
        var found: [Divider] = []
        collectDividers(in: rect, into: &found)
        return found
    }

    private func collectDividers(in rect: CGRect, into found: inout [Divider]) {
        guard case .split(let axis, let ratio, let first, let second) = self else { return }
        found.append(Divider(index: found.count, axis: axis, ratio: ratio, rect: rect))
        let (a, b) = Self.cut(rect, axis, ratio)
        first.collectDividers(in: a, into: &found)
        second.collectDividers(in: b, into: &found)
    }

    func settingRatio(_ wanted: Double, at target: Int, in rect: CGRect, counter: inout Int) -> Node {
        guard case .split(let axis, let ratio, let first, let second) = self else { return self }
        let index = counter
        counter += 1
        if index == target {
            return .split(axis: axis, ratio: Self.clamped(wanted, axis: axis, first: first, second: second, in: rect), first: first, second: second)
        }
        let (a, b) = Self.cut(rect, axis, ratio)
        let nextFirst = first.settingRatio(wanted, at: target, in: a, counter: &counter)
        let nextSecond = second.settingRatio(wanted, at: target, in: b, counter: &counter)
        return .split(axis: axis, ratio: ratio, first: nextFirst, second: nextSecond)
    }

    private static func clamped(_ wanted: Double, axis: Axis, first: Node, second: Node, in rect: CGRect) -> Double {
        let extent = axis == .right ? rect.width : rect.height
        let lower = (axis == .right ? first.minimum.width : first.minimum.height) / extent
        let upper = 1 - (axis == .right ? second.minimum.width : second.minimum.height) / extent
        guard extent > 0, lower <= upper else { return 0.5 }
        return min(max(wanted, lower), upper)
    }
}

public struct PartLayout: Codable, Equatable, Sendable {
    public var root: Node?
    public var keys: PartID?
    public var zoom: PartID?
    public var used: [PartID]

    public init(root: Node? = nil, keys: PartID? = nil, zoom: PartID? = nil, used: [PartID] = []) {
        self.root = root
        self.keys = keys
        self.zoom = zoom
        self.used = used
    }

    private enum CodingKeys: String, CodingKey {
        case root
        case keys
        case zoom
        case used
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        root = try container.decodeIfPresent(Node.self, forKey: .root)
        keys = try container.decodeIfPresent(PartID.self, forKey: .keys)
        zoom = try container.decodeIfPresent(PartID.self, forKey: .zoom)
        used = try container.decodeIfPresent([PartID].self, forKey: .used) ?? []
    }

    public var parts: [Part] {
        root?.parts ?? []
    }

    public var keysPart: Part? {
        keys.flatMap { id in parts.first { $0.id == id } }
    }

    public var activities: [String] {
        var seen: Set<String> = []
        return parts.compactMap(\.activity).filter { seen.insert($0).inserted }
    }

    public func holder(of activity: String) -> Part? {
        parts.first { $0.activity == activity }
    }

    public func frames(in rect: CGRect) -> [PartID: CGRect] {
        root?.frames(in: rect) ?? [:]
    }

    public func dividers(in rect: CGRect) -> [Divider] {
        root?.dividers(in: rect) ?? []
    }

    func normalized() -> PartLayout {
        var layout = self
        let ids = parts.map(\.id)
        if let keys, !ids.contains(keys) { layout.keys = ids.first }
        if layout.keys == nil { layout.keys = ids.first }
        if let zoom, !ids.contains(zoom) { layout.zoom = nil }
        layout.used = used.filter(ids.contains)
        return layout
    }
}

public struct Tab: Codable, Equatable, Identifiable, Sendable {
    public var id: String
    public var layout: PartLayout
    public var pad: PartLayout
    public var padShown: Bool

    public init(id: String, layout: PartLayout, pad: PartLayout = PartLayout(), padShown: Bool = false) {
        self.id = id
        self.layout = layout
        self.pad = pad
        self.padShown = padShown
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case layout
        case pad
        case padShown
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        layout = try container.decode(PartLayout.self, forKey: .layout)
        pad = try container.decodeIfPresent(PartLayout.self, forKey: .pad) ?? PartLayout()
        padShown = try container.decodeIfPresent(Bool.self, forKey: .padShown) ?? false
    }

    public var active: PartLayout {
        padShown ? pad : layout
    }
}

public struct Container: Codable, Equatable, Sendable {
    public static let tabLimit = 9
    public static let partLimit = 4
    public static let recentLimit = 20

    public var tabs: [Tab]
    public var front: Int
    public var recent: [String]
    public var lastNvim: String?
    public var serial: Int

    public init(tabs: [Tab] = [], front: Int = 0, pad: PartLayout = PartLayout(), padShown: Bool = false, recent: [String] = [], lastNvim: String? = nil, serial: Int = 0) {
        self.tabs = tabs
        self.front = front
        self.recent = recent
        self.lastNvim = lastNvim
        self.serial = serial
        if !self.tabs.isEmpty, pad.root != nil || padShown {
            let index = min(max(front, 0), self.tabs.count - 1)
            if self.tabs[index].pad.root == nil, !self.tabs[index].padShown {
                self.tabs[index].pad = pad
                self.tabs[index].padShown = padShown
            }
        }
        self = normalized()
    }

    private enum CodingKeys: String, CodingKey {
        case tabs
        case front
        case pad
        case padShown
        case recent
        case lastNvim
        case serial
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            tabs: try container.decodeIfPresent([Tab].self, forKey: .tabs) ?? [],
            front: try container.decodeIfPresent(Int.self, forKey: .front) ?? 0,
            pad: try container.decodeIfPresent(PartLayout.self, forKey: .pad) ?? PartLayout(),
            padShown: try container.decodeIfPresent(Bool.self, forKey: .padShown) ?? false,
            recent: try container.decodeIfPresent([String].self, forKey: .recent) ?? [],
            lastNvim: try container.decodeIfPresent(String.self, forKey: .lastNvim),
            serial: try container.decodeIfPresent(Int.self, forKey: .serial) ?? 0
        )
    }

    public func encode(to encoder: any Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(tabs, forKey: .tabs)
        try container.encode(front, forKey: .front)
        try container.encode(recent, forKey: .recent)
        try container.encodeIfPresent(lastNvim, forKey: .lastNvim)
        try container.encode(serial, forKey: .serial)
    }

    public var pad: PartLayout {
        get { tabs[front].pad }
        set { tabs[front].pad = newValue }
    }

    public var padShown: Bool {
        get { tabs[front].padShown }
        set { tabs[front].padShown = newValue }
    }

    public var active: PartLayout {
        get { padShown ? pad : tabs[front].layout }
        set {
            if padShown {
                pad = newValue
            } else {
                tabs[front].layout = newValue
            }
        }
    }

    public var layouts: [PartLayout] {
        tabs.flatMap { [$0.layout, $0.pad] }
    }

    mutating func makePartID() -> PartID {
        serial += 1
        return "p\(serial)"
    }

    mutating func makeTab() -> Tab {
        let part = makePartID()
        serial += 1
        return Tab(id: "t\(serial)", layout: PartLayout(root: .part(Part(id: part)), keys: part))
    }

    func normalized() -> Container {
        var container = self
        let ids = tabs.flatMap { [$0.id] + $0.layout.parts.map(\.id) + $0.pad.parts.map(\.id) }
        container.serial = max(serial, ids.compactMap(Self.number).max() ?? 0)
        if container.tabs.isEmpty { container.tabs = [container.makeTab()] }
        for index in container.tabs.indices where container.tabs[index].layout.root == nil {
            container.tabs[index].layout = container.makeTab().layout
        }
        container.front = min(max(front, 0), container.tabs.count - 1)
        for index in container.tabs.indices {
            container.tabs[index].layout = container.tabs[index].layout.normalized()
            if container.tabs[index].pad.root == nil, container.tabs[index].padShown {
                let part = container.makePartID()
                container.tabs[index].pad = PartLayout(root: .part(Part(id: part)), keys: part)
            }
            container.tabs[index].pad = container.tabs[index].pad.normalized()
            let held = Set(container.tabs[index].layout.activities)
            container.tabs[index].pad.root = container.tabs[index].pad.root?.mapping { part in part.activity.map(held.contains) == true ? Part(id: part.id) : part }
        }
        if recent.count > Self.recentLimit { container.recent = Array(recent.prefix(Self.recentLimit)) }
        return container
    }

    private static func number(_ id: String) -> Int? {
        Int(id.drop { !$0.isNumber })
    }
}

public enum ContainerNote: Error, Equatable, Sendable {
    case partLimit
    case tabLimit
    case alreadyInTab(PartID)
    case noWorktree
    case alreadyInThatTab
    case alreadyOnPad
    case tabFull
    case padFull
    case nvimRuns
    case terminalRuns

    public static let partLimitText = "4 parts is the limit · ⌘W closes one"
    public static let tabLimitText = "9 tabs is the limit"
    public static let alreadyInTabText = "Already in this tab"
    public static let alreadyInThatTabText = "Already in that tab"
    public static let alreadyOnPadText = "Already on the scratch pad"
    public static let tabFullText = "That tab has 4 parts"
    public static let padFullText = "The scratch pad has 4 parts"
    public static let nvimRunsText = "nvim keeps running · ⌘K Quit nvim"
    public static let terminalRunsText = "terminal keeps running · ⌘K Close Terminal"

    public var text: String {
        switch self {
        case .partLimit: Self.partLimitText
        case .tabLimit: Self.tabLimitText
        case .alreadyInTab: Self.alreadyInTabText
        case .alreadyInThatTab: Self.alreadyInThatTabText
        case .alreadyOnPad: Self.alreadyOnPadText
        case .tabFull: Self.tabFullText
        case .padFull: Self.padFullText
        case .nvimRuns: Self.nvimRunsText
        case .terminalRuns: Self.terminalRunsText
        case .noWorktree: ShellNote.noWorktreeText
        }
    }
}
