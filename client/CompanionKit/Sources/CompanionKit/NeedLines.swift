import Foundation

import ClubmateProtocol

public struct NeedLines: Sendable, Equatable {
    public enum Glyph: Sendable, Equatable {
        case gate
        case question
        case permission
        case step
        case attention
        case connect
        case talk
    }

    public let glyph: Glyph
    public let first: String
    public let command: String?
    public let second: String?
    public let deadline: WaitingRow.Deadline?
    public let workspace: String?
    public let symbol: String?
    public let who: String?
    public let since: Date?
    public let word: String?

    public init(_ item: NeedsYouItem, current: WorkspaceKey?) {
        let session = item.session
        let words = item.row.map(\.words).flatMap { $0.isEmpty ? nil : $0 } ?? item.title
        let titleFirst = item.row?.titleFirst == true || session.talk != nil
        let card = item.row?.card
        command = card.map(\.command) ?? item.command
        first = card?.question ?? words
        second = item.sessionTitle == first ? nil : item.sessionTitle
        deadline = card.map(\.deadline) ?? item.row?.deadline
        symbol = card?.icon
        who = card?.who
        since = card.map(\.since) ?? session.talk.map(\.since) ?? item.at
        word = card.map(\.word) ?? (session.talk == nil ? nil : "Chat")
        workspace = item.place == current ? nil : item.workspace.name
        glyph = session.talk != nil ? .talk : titleFirst ? .gate : Self.glyph(session.glyph, key: item.key)
    }

    private static func glyph(_ glyph: SessionGlyph, key: String) -> Glyph {
        if key.hasPrefix("cap/") { return .attention }
        return switch glyph {
        case .question: .question
        case .permission: key.hasPrefix("card/") ? .question : .permission
        case .step: .step
        case .connect: .connect
        case .talk: .talk
        default: .attention
        }
    }
}

extension NeedsYouItem: WaitingItem {
    public var requests: [String] { session.pending }

    public var asker: String? { row?.asker.map { Self.id(computer: computer, session: $0) } }

    public var shortNumber: String? {
        guard CardEntry.matches(session.id), let word = sessionTitle.split(separator: " ").first, word.hasPrefix("#") else { return nil }
        return String(word)
    }
}
