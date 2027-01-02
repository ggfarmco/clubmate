import Foundation

public struct WaitingRow: Codable, Sendable, Equatable, Hashable {
    public struct Deadline: Sendable, Equatable, Hashable {
        public let at: Date
        public let by: String

        public init(at: Date, by: String) {
            self.at = at
            self.by = by
        }

        init?(_ value: JSONValue?) {
            guard let value, let at = value["at"]?.stringValue.flatMap(Date.parseRFC3339) else { return nil }
            self.init(at: at, by: value["by"]?.stringValue ?? "")
        }
    }

    /// What the card of the request says. The Mac decides it; nil comes from a Mac of an earlier version.
    public struct Card: Sendable, Equatable, Hashable {
        public let question: String?
        public let command: String?
        public let icon: String
        public let who: String?
        public let since: Date?
        public let deadline: Deadline?
        public let word: String?

        public init?(_ value: JSONValue?) {
            guard let value, let icon = value["icon"]?.stringValue else { return nil }
            self.icon = icon
            question = value["question"]?.stringValue
            command = value["command"]?.stringValue
            who = value["who"]?.stringValue
            since = value["since"]?.stringValue.flatMap(Date.parseRFC3339)
            deadline = Deadline(value["deadline"])
            word = value["word"]?.stringValue
        }
    }

    public let session: AgentSession
    public let target: NotifyOpen?
    /// The page in Agents where the user answers a card.
    public let answer: NotifyOpen?
    public let key: String
    public let words: String
    public let titleFirst: Bool
    public let deadline: Deadline?
    public let card: Card?
    public let branch: String?
    public let asker: String?
    /// The decision flow does not show this request: it opens on its own page.
    public let ownPage: Bool
    /// The thread of a document where the person answers this question. A Mac opens it at once, beside the passage.
    public let passage: String?
    public var isRevocable: Bool { passage != nil }
    private let raw: JSONValue

    public init(from decoder: any Decoder) throws {
        let raw = try JSONValue(from: decoder)
        session = try raw.decode(AgentSession.self)
        target = NotifyOpen(raw["target"])
        answer = NotifyOpen(raw["answer"])
        key = raw["needsKey"]?.stringValue ?? session.id
        words = raw["needWords"]?.stringValue ?? ""
        titleFirst = raw["needTitleFirst"]?.boolValue ?? false
        deadline = Deadline(raw["needDeadline"])
        card = Card(raw["needCard"])
        branch = raw["needBranch"]?.stringValue
        asker = raw["needSession"]?.stringValue
        ownPage = raw["ownPage"]?.boolValue ?? false
        passage = raw["passage"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        self.raw = raw
    }

    public var point: String {
        let lead = session.title + ": "
        return words.hasPrefix(lead) ? String(words.dropFirst(lead.count)) : words
    }

    public static let closeSymbol = "nosign"

    /// The Mac marks a request to close a card with this icon.
    public var closes: Bool { card?.icon == Self.closeSymbol }

    public var kind: NotificationKind {
        switch session.pendingSummary?.kind {
        case .permission where !CardEntry.matches(session.id): .permission
        case .question where !CardEntry.matches(session.id): .question
        default: .needsInput
        }
    }

    public func encode(to encoder: any Encoder) throws {
        try raw.encode(to: encoder)
    }

    public static func rows(_ value: JSONValue?) -> [WaitingRow]? {
        value?.arrayValue?.compactMap { try? $0.decode(WaitingRow.self) }
    }
}
