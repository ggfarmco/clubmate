import Foundation

import ClubmateProtocol

public struct AgentMode: Decodable, Sendable, Equatable, Identifiable {
    public let id: String
    public let name: String
}

public struct AgentTurn: Decodable, Sendable, Equatable {
    public let turn: Int
    public let stopReason: String?
}

public struct AgentSearchResult: Decodable, Sendable, Equatable, Identifiable {
    public let session: String
    public let title: String
    public let status: AgentSessionStatus
    public let updatedAt: Date

    public var id: String { session }

    public var displayTitle: String {
        title.isEmpty ? "New Session" : title
    }

    public var glyph: SessionGlyph {
        switch status {
        case .closed: .closed
        case .running: .running
        case .error: .stopped
        default: .done
        }
    }

    public func stateLine(now: Date) -> SessionStateLine {
        SessionStateLine(text: status.label, age: ShortAge.since(updatedAt, now: now))
    }
}

public struct AgentConfigOption: Decodable, Sendable, Equatable, Identifiable {
    public struct Choice: Decodable, Sendable, Equatable, Hashable {
        public let value: String
        public let name: String
        let options: [Choice]

        enum CodingKeys: String, CodingKey {
            case value, name, options
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            value = try c.decodeIfPresent(String.self, forKey: .value) ?? ""
            name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
            options = try c.decodeIfPresent([Choice].self, forKey: .options) ?? []
        }

        public var label: String {
            name.isEmpty ? value : name
        }
    }

    public let id: String
    public let name: String
    public let category: String
    public let type: String
    public let currentValue: String
    public let choices: [Choice]

    enum CodingKeys: String, CodingKey {
        case id, name, category, type, currentValue, options
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        category = try c.decodeIfPresent(String.self, forKey: .category) ?? ""
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        if let text = try? c.decodeIfPresent(String.self, forKey: .currentValue) {
            currentValue = text
        } else if let on = try? c.decodeIfPresent(Bool.self, forKey: .currentValue) {
            currentValue = String(on)
        } else {
            currentValue = ""
        }
        choices = (try c.decodeIfPresent([Choice].self, forKey: .options) ?? []).flatMap { $0.options.isEmpty ? [$0] : $0.options }
    }

    public var isToggle: Bool {
        type == "boolean"
    }
}

public struct AgentUsage: Decodable, Sendable, Equatable {
    public struct Cost: Decodable, Sendable, Equatable {
        public let amount: Double
        public let currency: String
    }

    public let used: Int
    public let size: Int
    public let cost: Cost?

    public var percent: Int {
        size > 0 ? Int((Double(used) * 100 / Double(size)).rounded()) : 0
    }

    public var nearlyFull: Bool {
        percent >= 80
    }

    public var contextLabel: String {
        "\(percent)% context"
    }

    public var tokensLabel: String {
        "\(Self.tokens(used)) of \(Self.tokens(size)) tokens"
    }

    public var costLabel: String? {
        guard let cost, cost.amount > 0 else { return nil }
        let amount = String(format: "%.2f", cost.amount)
        return cost.currency.isEmpty || cost.currency == "USD" ? "$" + amount : amount + " " + cost.currency
    }

    static func tokens(_ n: Int) -> String {
        n >= 1000 ? "\(Int((Double(n) / 1000).rounded()))k" : String(n)
    }
}

public struct AgentChoice: Decodable, Sendable, Hashable, Identifiable {
    public let agent: String
    public let label: String
    public let word: String?
    public let isDefault: Bool
    public let blocked: String?
    public let note: String?

    public var id: String { agent }

    public init(agent: String, label: String, word: String? = nil, isDefault: Bool = false, blocked: String? = nil, note: String? = nil) {
        self.agent = agent
        self.label = label
        self.word = word
        self.isDefault = isDefault
        self.blocked = blocked
        self.note = note
    }

    enum CodingKeys: String, CodingKey { case agent, label, word, isDefault, blocked, note }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            agent: try c.decode(String.self, forKey: .agent),
            label: try c.decode(String.self, forKey: .label),
            word: try c.decodeIfPresent(String.self, forKey: .word),
            isDefault: try c.decodeIfPresent(Bool.self, forKey: .isDefault) ?? false,
            blocked: try c.decodeIfPresent(String.self, forKey: .blocked),
            note: try c.decodeIfPresent(String.self, forKey: .note)
        )
    }
}

struct AgentChoiceList: Decodable {
    let agents: [AgentChoice]
}
