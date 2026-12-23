import Foundation

import ClubmateProtocol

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
        self.raw = raw
    }

    public func encode(to encoder: any Encoder) throws {
        try raw.encode(to: encoder)
    }

    static func rows(_ value: JSONValue?) -> [WaitingRow]? {
        value?.arrayValue?.compactMap { try? $0.decode(WaitingRow.self) }
    }
}

public struct WaitingAnswer: Sendable, Equatable {
    public static let here = "Answered"
    public static let elsewhere = "Answered elsewhere"

    public let word: String
    let at: ContinuousClock.Instant
}

public struct WaitingAnswers: Sendable, Equatable {
    private var answers: [String: WaitingAnswer] = [:]

    public init() {}

    public subscript(key: String) -> WaitingAnswer? {
        answers[key]
    }

    public mutating func add(_ key: String, word: String, at: ContinuousClock.Instant) {
        answers[key] = WaitingAnswer(word: word, at: at)
    }

    public mutating func listed(from start: ContinuousClock.Instant) {
        answers = answers.filter { $0.value.at >= start }
    }

    public mutating func clear() {
        answers.removeAll()
    }
}
