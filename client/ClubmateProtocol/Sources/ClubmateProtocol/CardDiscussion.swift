import Foundation

public struct NeedTalk: Sendable, Hashable, Codable {
    public let session: String
    public let state: String
    public let since: Date?

    public init(session: String, state: String, since: Date?) {
        self.session = session
        self.state = state
        self.since = since
    }

    private enum CodingKeys: String, CodingKey {
        case session, state, since
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            session: try c.decodeIfPresent(String.self, forKey: .session) ?? "",
            state: try c.decodeIfPresent(String.self, forKey: .state) ?? "",
            since: try c.decodeIfPresent(String.self, forKey: .since).flatMap(Date.parseRFC3339)
        )
    }

    public func encode(to encoder: any Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(session, forKey: .session)
        try c.encode(state, forKey: .state)
        try c.encodeIfPresent(since.map { ISO8601DateFormatter().string(from: $0) }, forKey: .since)
    }
}

public struct CardDiscussion: Sendable, Hashable, Codable {
    public struct Step: Sendable, Hashable, Codable, Identifiable {
        public let id: String
        public let title: String
        public let worker: String?
        public let route: String?
        public let rounds: String?

        public var label: String {
            guard let worker, !worker.isEmpty, worker != title else { return title }
            return title + " · " + worker
        }
    }

    public struct Line: Sendable, Hashable, Codable {
        public let text: String
        public let tone: String?
    }

    public struct Way: Sendable, Hashable, Codable, Identifiable {
        public static let approve = "approve"
        public static let sendBack = "return"
        public static let end = "end"

        public let id: String
        public let label: String
    }

    public let card: SessionCard
    public let request: String
    public let rev: Int
    public let note: String
    public let next: String
    public let shown: String
    public let wait: String
    public let after: String
    public let lines: [Line]
    public let ways: [Way]
    public let places: [Step]
    public let earlier: [Step]
    public let over: String

    private enum CodingKeys: String, CodingKey {
        case card, request, rev, note, next, shown, wait, after, lines, ways, places, earlier, over
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        func text(_ key: CodingKeys) throws -> String { try c.decodeIfPresent(String.self, forKey: key) ?? "" }
        card = try c.decode(SessionCard.self, forKey: .card)
        request = try text(.request)
        rev = try c.decodeIfPresent(Int.self, forKey: .rev) ?? 0
        note = try text(.note)
        next = try text(.next)
        shown = try text(.shown)
        wait = try text(.wait)
        after = try text(.after)
        lines = try c.decodeIfPresent([Line].self, forKey: .lines) ?? []
        ways = try c.decodeIfPresent([Way].self, forKey: .ways) ?? []
        places = try c.decodeIfPresent([Step].self, forKey: .places) ?? []
        earlier = try c.decodeIfPresent([Step].self, forKey: .earlier) ?? []
        over = try text(.over)
    }

    public var number: String {
        card.ref ?? card.title ?? ""
    }

    public var steps: [Step] { places + earlier }

    public func step(_ id: String) -> Step? {
        steps.first { $0.id == id }
    }

    public var ending: Way? {
        ways.first { $0.id == Way.end }
    }

    public var choices: [Way] {
        ways.filter { [Way.approve, Way.sendBack].contains($0.id) }
    }
}
