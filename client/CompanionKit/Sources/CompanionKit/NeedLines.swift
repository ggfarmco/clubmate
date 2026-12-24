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
    public let second: String
    public let deadline: WaitingRow.Deadline?
    public let workspace: String?
    public let talk: NeedTalk?

    public init(_ item: NeedsYouItem, current: WorkspaceKey?) {
        let session = item.session
        let words = item.row.map(\.words).flatMap { $0.isEmpty ? nil : $0 } ?? item.title
        let titleFirst = item.row?.titleFirst == true || session.talk != nil
        command = item.command
        first = titleFirst ? item.sessionTitle : words
        second = titleFirst ? words : item.sessionTitle
        deadline = item.row?.deadline
        workspace = item.place == current ? nil : item.workspace.name
        talk = session.talk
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
