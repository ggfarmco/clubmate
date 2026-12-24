import Foundation

import ClubmateProtocol

public enum TalkCommand {
    public static let answer = "factory.discussion-answer"
}

public struct TalkDecision: Sendable, Equatable {
    public let way: String
    public let rev: Int
    public let step: String?
    public let notes: String?

    public init(way: String, rev: Int, step: String? = nil, notes: String? = nil) {
        self.way = way
        self.rev = rev
        self.step = step
        self.notes = notes
    }
}

extension CardDiscussion {
    public static let noteLines = 4

    public var longNote: Bool {
        note.count > 260 || note.split(separator: "\n", omittingEmptySubsequences: false).count > Self.noteLines
    }

    public var hold: String {
        wait.components(separatedBy: " · ").last ?? wait
    }
}
