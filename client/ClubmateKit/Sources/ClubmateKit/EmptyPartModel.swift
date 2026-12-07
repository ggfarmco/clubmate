import Foundation

import ClubmateProtocol

public struct EmptyPartRow: Equatable, Identifiable, Sendable {
    public enum Group: Equatable, Sendable {
        case suggested
        case recent
        case other
    }

    public let id: String
    public let title: String
    public let word: String
    public let worktree: String
    public let state: ActivityState
    public let group: Group

    public var starts: Bool {
        state == .notStarted || state == .exited
    }
}

public enum EmptyPartChoice: Equatable, Sendable {
    case show(String)
    case start(String)
    case all
}

public struct EmptyPartModel: Equatable, Sendable {
    public static let allTitle = "All…"
    public static let dragHint = "or drag a row from the sidebar"
    public static let suggestedTitle = "Suggested"
    public static let recentTitle = "Recent"

    public private(set) var query = ""
    public private(set) var cursor = 0
    private var moved = false
    public private(set) var suggestion: ActivitySuggestion
    private var known: [String: Activity]
    private var held: Set<String>
    private var worktrees: [String: String]

    public init(suggestion: ActivitySuggestion = ActivitySuggestion(), known: [String: Activity] = [:], held: [String] = [], worktrees: [String: String] = [:]) {
        self.suggestion = suggestion
        self.known = known
        self.held = Set(held)
        self.worktrees = worktrees
    }

    public mutating func update(suggestion: ActivitySuggestion, known: [String: Activity], held: [String], worktrees: [String: String]) {
        let before = moved ? current?.id : nil
        self.suggestion = suggestion
        self.known = known
        self.held = Set(held)
        self.worktrees = worktrees
        if let before, let at = rows.firstIndex(where: { $0.id == before }) {
            cursor = at
        } else {
            cursor = moved ? min(cursor, max(count - 1, 0)) : 0
        }
    }

    public mutating func type(_ text: String) {
        guard text != query else { return }
        query = text
        cursor = 0
        moved = false
    }

    public mutating func move(_ delta: Int) {
        guard count > 0 else { return }
        cursor = (cursor + delta + count) % count
        moved = true
    }

    public mutating func select(_ index: Int) {
        guard (0..<count).contains(index) else { return }
        cursor = index
        moved = true
    }

    @discardableResult
    public mutating func escape() -> Bool {
        guard !query.isEmpty else { return false }
        query = ""
        cursor = 0
        moved = false
        return true
    }

    public var rows: [EmptyPartRow] {
        let suggested = Set(suggestion.suggested)
        let recent = Set(suggestion.recent)
        let group = { (id: String) -> EmptyPartRow.Group in suggested.contains(id) ? .suggested : recent.contains(id) ? .recent : .other }
        var seen: Set<String> = []
        let ids = (suggestion.suggested + suggestion.recent + known.keys.sorted()).filter { !held.contains($0) && known[$0] != nil && seen.insert($0).inserted }
        let rows = (query.isEmpty ? ids.filter { group($0) != .other } : ids).compactMap { id in known[id].map { row($0, group: group(id)) } }
        guard !query.isEmpty else { return rows }
        return FuzzyRank.rank(rows, query: query) { [$0.title, $0.worktree, $0.word].filter { !$0.isEmpty }.joined(separator: " ") }
    }

    public var count: Int {
        rows.count + (query.isEmpty ? 1 : 0)
    }

    public var showsAll: Bool {
        query.isEmpty
    }

    public var current: EmptyPartRow? {
        let rows = rows
        return rows.indices.contains(cursor) ? rows[cursor] : nil
    }

    public var choice: EmptyPartChoice? {
        if let current { return current.starts ? .start(current.id) : .show(current.id) }
        return showsAll && cursor == rows.count ? .all : nil
    }

    public func header(at index: Int) -> String? {
        let rows = rows
        guard rows.indices.contains(index), query.isEmpty else { return nil }
        let group = rows[index].group
        guard index == 0 || rows[index - 1].group != group else { return nil }
        switch group {
        case .suggested: return Self.suggestedTitle
        case .recent: return Self.recentTitle
        case .other: return nil
        }
    }

    private func row(_ activity: Activity, group: EmptyPartRow.Group) -> EmptyPartRow {
        EmptyPartRow(id: activity.id, title: activity.title, word: activity.word, worktree: activity.root.flatMap { worktrees[$0] } ?? "", state: activity.state, group: group)
    }
}

public enum ActivityPicker {
    public static let placeholder = "Show an activity"

    public static func items(_ activities: [Activity], held: Set<String>, worktrees: [String: String]) -> [PickerItem] {
        activities
            .filter { !held.contains($0.id) }
            .map { activity in
                let word = activity.word.isEmpty ? activity.kind.rawValue : activity.word
                let worktree = activity.root.flatMap { worktrees[$0] } ?? ""
                let start = activity.state == .notStarted || activity.state == .exited
                return PickerItem(
                    id: activity.id,
                    label: "\(word) · \(activity.title)",
                    detail: [worktree, start ? "↩ Start" : ""].filter { !$0.isEmpty }.joined(separator: " · "),
                    faint: activity.state == .notStarted
                )
            }
    }
}
