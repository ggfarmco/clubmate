import Foundation

import ClubmateProtocol

public enum TranscriptItem: Sendable, Equatable, Identifiable {
    case node(SDUIChild)
    case action(SDUIChild)
    case actions(id: String, cards: [SDUIChild], open: Bool)
    case member(SDUIChild, group: String, last: Bool)

    public var id: String {
        switch self {
        case let .node(child), let .action(child), let .member(child, _, _): child.id
        case let .actions(id, _, _): id
        }
    }
}

public struct ToolActionsSummary: Sendable, Equatable {
    public let text: String
    public let running: String?
    public let failed: Int

    private static let order: [ToolKind] = [.read, .search, .fetch, .execute, .edit, .delete, .move, .think, .agent, .switchMode, .other]

    public init(_ cards: [SDUINode]) {
        running = cards.last { $0.toolStatus.isOpen }.map { ToolLineTitle($0).text }
        if let summary = cards.first?.props["groupSummary"], summary["count"]?.numberValue == Double(cards.count), let text = summary["text"]?.stringValue {
            self.text = text
            failed = summary["failed"]?.numberValue.map { Int($0) } ?? 0
            return
        }
        var counts: [ToolKind: Int] = [:]
        for card in cards {
            counts[card.toolKind, default: 0] += 1
        }
        let parts = counts
            .sorted { $0.value != $1.value ? $0.value > $1.value : Self.rank($0.key) < Self.rank($1.key) }
            .map { Self.phrase($0.key, $0.value) }
        text = "\(Self.plural(cards.count, "action", "actions")): " + parts.joined(separator: ", ")
        failed = cards.filter { $0.toolStatus == .failed && $0.toolStatusWord == nil }.count
    }

    private static func rank(_ kind: ToolKind) -> Int {
        order.firstIndex(of: kind) ?? order.count
    }

    private static func phrase(_ kind: ToolKind, _ count: Int) -> String {
        switch kind {
        case .read: "read " + plural(count, "file", "files")
        case .search: plural(count, "search", "searches")
        case .fetch: plural(count, "fetch", "fetches")
        case .execute: plural(count, "command", "commands")
        case .edit: "edited " + plural(count, "file", "files")
        case .delete: "deleted " + plural(count, "file", "files")
        case .move: "moved " + plural(count, "file", "files")
        case .think: plural(count, "thought", "thoughts")
        case .agent: plural(count, "agent", "agents")
        case .switchMode: plural(count, "mode switch", "mode switches")
        case .other: plural(count, "other tool", "other tools")
        }
    }

    private static func plural(_ count: Int, _ one: String, _ many: String) -> String {
        "\(count) \(count == 1 ? one : many)"
    }
}

public struct ToolLineTitle: Sendable, Equatable {
    public let text: String
    public let help: String?

    public init(_ card: SDUINode) {
        let title = card.string("title") ?? ""
        let kind = card.toolKind
        let paths = kind.touchesFiles ? Self.paths(in: title) : []
        let shown = Array(paths.prefix(kind == .move ? 2 : 1))
        guard !shown.isEmpty else {
            text = title
            help = nil
            return
        }
        text = shown.map { $0.split(separator: "/").last.map(String.init) ?? $0 }.joined(separator: " → ")
        help = shown.joined(separator: " → ")
    }

    private static func paths(in title: String) -> [String] {
        let quoted = title.split(separator: "`", omittingEmptySubsequences: false).enumerated().filter { $0.offset % 2 == 1 }.map { String($0.element) }
        let candidates = quoted.isEmpty ? title.split(separator: " ").map(String.init).filter { $0.contains("/") } : quoted
        return candidates.map(clean).filter { !$0.isEmpty }
    }

    private static func clean(_ token: String) -> String {
        var token = token.trimmingCharacters(in: CharacterSet(charactersIn: "'\" "))
        while let last = token.last, ":,.'\"".contains(last) {
            token.removeLast()
        }
        return token
    }
}

public struct ToolExpansionState: Sendable, Equatable {
    private var groups: Set<String> = []
    private var cards: Set<String> = []

    public init() {}

    public func isExpanded(card id: String) -> Bool {
        cards.contains(id)
    }

    public func isExpanded(group ids: [String]) -> Bool {
        ids.contains { groups.contains($0) || cards.contains($0) }
    }

    @discardableResult public mutating func toggle(card id: String) -> Bool {
        cards.remove(id) == nil && cards.insert(id).inserted
    }

    @discardableResult public mutating func toggle(group ids: [String]) -> Bool {
        if isExpanded(group: ids) {
            groups.subtract(ids)
            cards.subtract(ids)
            return false
        }
        groups.formUnion(ids)
        return true
    }

    public mutating func prune(_ transcript: SDUINode) {
        guard let id = transcript.id, let slash = id.lastIndex(of: "/") else { return }
        let scope = id[...slash]
        let present = Set(transcript.children.filter { $0.type == "toolCard" }.compactMap(\.id))
        groups = groups.filter { !$0.hasPrefix(scope) || present.contains($0) }
        cards = cards.filter { !$0.hasPrefix(scope) || present.contains($0) }
    }
}

extension SDUIToolBody {
    @MainActor public var changes: (added: Int, removed: Int)? {
        guard format == .diff else { return nil }
        return files.reduce((0, 0)) { ($0.0 + $1.added, $0.1 + $1.removed) }
    }
}

extension SDUINode {
    public static let fileBarActions: Set<String> = ["openLocation", "review"]

    public var fullDiffCard: SDUINode? {
        children.last(where: \.reviewsDiff)
    }

    public func fullDiffCard(focused id: String?) -> SDUINode? {
        guard let id, let node = transcriptChild(id), node.reviewsDiff else { return fullDiffCard }
        return node
    }

    public func transcriptChild(_ id: String) -> SDUINode? {
        identifiedChildren.first { $0.id == id }?.node
    }

    public var reviewsDiff: Bool {
        type == "toolCard" && toolBody()?.format == .diff && cardActions().contains { $0.action == "review" }
    }
}

extension SDUINode {
    public func transcriptItems(tools: ToolExpansionState? = nil) -> [TranscriptItem] {
        var items: [TranscriptItem] = []
        var run: [SDUIChild] = []
        func flush() {
            if run.count == 1 {
                items.append(.action(run[0]))
            } else if let first = run.first {
                let id = first.node.string("group") ?? first.id + "/actions"
                let open = tools?.isExpanded(group: run.map(\.id)) == true
                items.append(.actions(id: id, cards: run, open: open))
                if open { items += run.indices.map { .member(run[$0], group: id, last: $0 == run.count - 1) } }
            }
            run = []
        }
        for child in identifiedChildren {
            guard child.node.type == "toolCard" else {
                flush()
                items.append(.node(child))
                continue
            }
            if let group = child.node.string("group") {
                if run.first?.node.string("group") != group { flush() }
                run.append(child)
            } else if child.node.bool("standalone") == true {
                flush()
                items.append(.action(child))
            } else {
                if run.first?.node.string("group") != nil { flush() }
                run.append(child)
            }
        }
        flush()
        return items
    }
}
