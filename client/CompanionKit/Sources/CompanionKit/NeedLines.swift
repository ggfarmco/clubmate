import Foundation

public struct NeedLines: Sendable, Equatable {
    public enum Glyph: Sendable, Equatable {
        case gate
        case question
        case permission
        case step
        case attention
        case connect
    }

    public let glyph: Glyph
    public let first: String
    public let command: String?
    public let second: String
    public let deadline: WaitingRow.Deadline?
    public let workspace: String?

    public init(_ item: NeedsYouItem, current: WorkspaceKey?) {
        let session = item.session
        let words = item.row.map(\.words).flatMap { $0.isEmpty ? nil : $0 } ?? item.title
        let titleFirst = item.row?.titleFirst == true
        command = item.command
        first = titleFirst ? item.sessionTitle : words
        second = titleFirst ? words : item.sessionTitle
        deadline = item.row?.deadline
        workspace = item.place == current ? nil : item.workspace.name
        glyph = titleFirst ? .gate : Self.glyph(session.glyph, key: item.key)
    }

    private static func glyph(_ glyph: SessionGlyph, key: String) -> Glyph {
        if key.hasPrefix("cap/") { return .attention }
        return switch glyph {
        case .question: .question
        case .permission: key.hasPrefix("card/") ? .question : .permission
        case .step: .step
        case .connect: .connect
        default: .attention
        }
    }
}

public struct WaitingTrail: Sendable, Equatable {
    public struct Row: Sendable, Equatable, Identifiable {
        public let item: NeedsYouItem
        public let word: String?

        public var id: String { item.id }
    }

    private struct Answered: Sendable, Equatable {
        let item: NeedsYouItem
        let word: String
        let turn: Int
    }

    private var seen: [String: NeedsYouItem] = [:]
    private var answered: [String: Answered] = [:]
    private var turn = 0

    public init() {}

    public var last: String? {
        answered.values.max { $0.turn < $1.turn }.map { answer in
            [answer.word, Self.number(answer.item)].compactMap { $0 }.joined(separator: " ")
        }
    }

    public mutating func update(_ needs: [NeedsYouItem], listed: (NeedsYouItem) -> Bool, word: (NeedsYouItem) -> String) {
        let now = Dictionary(needs.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        for (id, item) in seen where now[id] == nil && listed(item) {
            seen[id] = nil
            turn += 1
            answered[id] = Answered(item: item, word: word(item), turn: turn)
        }
        for (id, item) in now {
            seen[id] = item
            answered[id] = nil
        }
    }

    public func rows(_ needs: [NeedsYouItem]) -> [Row] {
        let ids = Set(needs.map(\.id))
        let rows = needs.map { Row(item: $0, word: nil) } + answered.values.filter { !ids.contains($0.item.id) }.map { Row(item: $0.item, word: $0.word) }
        return rows.sorted { NeedsYouItem.older($0.item, $1.item) }
    }

    private static func number(_ item: NeedsYouItem) -> String? {
        guard CardEntry.matches(item.session.id), let word = item.sessionTitle.split(separator: " ").first, word.hasPrefix("#") else { return nil }
        return String(word)
    }
}
