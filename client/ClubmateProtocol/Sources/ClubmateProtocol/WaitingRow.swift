import Foundation

public struct WaitingRow: Codable, Sendable, Equatable, Hashable {
    public struct Deadline: Sendable, Equatable, Hashable {
        public let at: Date
        public let by: String

        public init(at: Date, by: String) {
            self.at = at
            self.by = by
        }
    }

    public let session: AgentSession
    public let target: NotifyOpen?
    public let key: String
    public let words: String
    public let titleFirst: Bool
    public let deadline: Deadline?
    public let branch: String?
    public let asker: String?
    private let raw: JSONValue

    public init(from decoder: any Decoder) throws {
        let raw = try JSONValue(from: decoder)
        session = try raw.decode(AgentSession.self)
        target = NotifyOpen(raw["target"])
        key = raw["needsKey"]?.stringValue ?? session.id
        words = raw["needWords"]?.stringValue ?? ""
        titleFirst = raw["needTitleFirst"]?.boolValue ?? false
        deadline = raw["needDeadline"].flatMap { value in
            value["at"]?.stringValue.flatMap(Date.parseRFC3339).map { Deadline(at: $0, by: value["by"]?.stringValue ?? "") }
        }
        branch = raw["needBranch"]?.stringValue
        asker = raw["needSession"]?.stringValue
        self.raw = raw
    }

    public var point: String {
        let lead = session.title + ": "
        return words.hasPrefix(lead) ? String(words.dropFirst(lead.count)) : words
    }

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
