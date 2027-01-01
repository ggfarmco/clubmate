import Foundation

import ClubmateProtocol

/// What a client does with a screen beyond drawing its tree. The plugin names it in its manifest (`behaves`), so a client compares no route with a name.
/// The meaning of each field is in `pkg/sdui/behaviour.go`.
public struct ScreenBehaviour: Codable, Sendable, Equatable {
    public enum Layout: String, Codable, Sendable {
        case sessions, start, chat, decision, rows, tasks, task, home, card
    }

    public enum After: String, Codable, Sendable {
        case tab, over, front
    }

    public enum Queue: String, Codable, Sendable {
        case section, object
    }

    public struct Gone: Codable, Sendable, Equatable {
        public var title: String
        public var icon: String?
        public var text: String?
        public var why: Bool?

        public init(_ title: String, icon: String? = nil, text: String? = nil, why: Bool? = nil) {
            self.title = title
            self.icon = icon
            self.text = text
            self.why = why
        }
    }

    public var layout: Layout?
    public var panel = false
    public var beside = false
    public var within: String?
    public var pushed = false
    public var short = false
    public var after: After?
    public var focus = false
    public var searchHere = false
    public var queue: Queue?
    public var backLeaves = false
    public var copies = false
    public var submits = false
    public var answers: String?
    public var answered = false
    public var picks = false
    public var accents = false
    public var chat: String?
    public var typed: [String] = []
    public var keeps: [String] = []
    public var once: [String] = []
    public var gone: Gone?

    public init() {}

    init(_ change: (inout Self) -> Void) {
        change(&self)
    }

    /// A newer computer can send a word that this app does not know. That word counts as absent, and the rest of the list stays.
    public init(from decoder: any Decoder) throws {
        let fields = try decoder.container(keyedBy: CodingKeys.self)
        func value<T: Decodable>(_ key: CodingKeys) -> T? { try? fields.decodeIfPresent(T.self, forKey: key) }
        layout = value(.layout)
        panel = value(.panel) ?? false
        beside = value(.beside) ?? false
        within = value(.within)
        pushed = value(.pushed) ?? false
        short = value(.short) ?? false
        after = value(.after)
        focus = value(.focus) ?? false
        searchHere = value(.searchHere) ?? false
        queue = value(.queue)
        backLeaves = value(.backLeaves) ?? false
        copies = value(.copies) ?? false
        submits = value(.submits) ?? false
        answers = value(.answers)
        answered = value(.answered) ?? false
        picks = value(.picks) ?? false
        accents = value(.accents) ?? false
        chat = value(.chat)
        typed = value(.typed) ?? []
        keeps = value(.keeps) ?? []
        once = value(.once) ?? []
        gone = value(.gone)
    }
}
