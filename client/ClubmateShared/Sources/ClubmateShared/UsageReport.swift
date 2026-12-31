import CryptoKit
import Foundation

/// How near its end a window is. The plugin decides it.
public enum UsageLevel: String, Codable, Sendable {
    case warning
    case exhausted
}

/// A part of a quota: what is used in some minutes.
public struct UsageWindow: Codable, Equatable, Sendable {
    public let minutes: Int
    public let label: String
    /// A percentage. Nil is not known, which is not 0.
    public let used: Int?
    public let resetsAt: Date?
    public let level: UsageLevel?

    public init(minutes: Int, label: String, used: Int?, resetsAt: Date?, level: UsageLevel? = nil) {
        self.minutes = minutes
        self.label = label
        self.used = used
        self.resetsAt = resetsAt
        self.level = level
    }

    private enum CodingKeys: String, CodingKey { case minutes, label, used, resetsAt, level }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        minutes = try c.decodeIfPresent(Int.self, forKey: .minutes) ?? 0
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        used = try c.decodeIfPresent(Int.self, forKey: .used)
        resetsAt = try c.decodeIfPresent(String.self, forKey: .resetsAt).flatMap(UsageTime.read)
        level = try c.decodeIfPresent(String.self, forKey: .level).flatMap(UsageLevel.init)
    }

    public func encode(to encoder: any Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(minutes, forKey: .minutes)
        try c.encode(label, forKey: .label)
        try c.encodeIfPresent(used, forKey: .used)
        try c.encodeIfPresent(resetsAt.map(UsageTime.write), forKey: .resetsAt)
        try c.encodeIfPresent(level, forKey: .level)
    }

    /// A kept copy gets old: the use of a window that ended says nothing about the next one.
    func at(_ now: Date) -> UsageWindow {
        ended(now) ? UsageWindow(minutes: minutes, label: label, used: nil, resetsAt: resetsAt) : self
    }

    func ended(_ now: Date) -> Bool { resetsAt.map { $0 <= now } ?? false }
}

/// What one account of a provider has used.
public struct UsageQuota: Codable, Equatable, Sendable {
    public enum State: String, Codable, Sendable {
        case ok, signedOut, unavailable, none
    }

    public var id: String
    public let provider: String
    public let account: String
    public let email: String
    public let name: String
    public let windows: [UsageWindow]
    public let seenAt: Date?
    public let state: State
    /// The numbers come only with the turns: nobody can ask for them.
    public let byTurn: Bool

    public init(id: String, provider: String, account: String = "", email: String = "", name: String = "", windows: [UsageWindow] = [], seenAt: Date? = nil, state: State = .ok, byTurn: Bool = false) {
        self.id = id
        self.provider = provider
        self.account = account
        self.email = email
        self.name = name
        self.windows = windows
        self.seenAt = seenAt
        self.state = state
        self.byTurn = byTurn
    }

    private enum CodingKeys: String, CodingKey {
        case id, provider, email, name, windows, seenAt, state, byTurn
        case account = "accountId"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        provider = try c.decode(String.self, forKey: .provider)
        account = try c.decodeIfPresent(String.self, forKey: .account) ?? ""
        email = try c.decodeIfPresent(String.self, forKey: .email) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        windows = try c.decodeIfPresent([UsageWindow].self, forKey: .windows) ?? []
        seenAt = try c.decodeIfPresent(String.self, forKey: .seenAt).flatMap(UsageTime.read)
        state = try c.decodeIfPresent(String.self, forKey: .state).flatMap(State.init) ?? .ok
        byTurn = try c.decodeIfPresent(Bool.self, forKey: .byTurn) ?? false
    }

    public func encode(to encoder: any Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(id, forKey: .id)
        try c.encode(provider, forKey: .provider)
        try c.encode(account, forKey: .account)
        try c.encode(email, forKey: .email)
        try c.encode(name, forKey: .name)
        try c.encode(windows, forKey: .windows)
        try c.encodeIfPresent(seenAt.map(UsageTime.write), forKey: .seenAt)
        try c.encode(state, forKey: .state)
        try c.encode(byTurn, forKey: .byTurn)
    }

    public var service: String { provider.capitalized }
}

/// The answer of `agents.usage` of one computer.
public struct UsageReport: Codable, Equatable, Sendable {
    /// The window to call out. The plugin picks it.
    public struct Worst: Codable, Equatable, Sendable {
        public let quota: String
        public let minutes: Int
        public let label: String

        public init(quota: String, minutes: Int, label: String) {
            self.quota = quota
            self.minutes = minutes
            self.label = label
        }
    }

    public let quotas: [UsageQuota]
    public let worst: Worst?

    public init(quotas: [UsageQuota], worst: Worst? = nil) {
        self.quotas = quotas
        self.worst = worst
    }

    private enum CodingKeys: String, CodingKey { case quotas, worst }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        guard c.contains(.quotas) else {
            self = try UsageBefore(from: decoder).report
            return
        }
        quotas = try c.decodeIfPresent([UsageQuota].self, forKey: .quotas) ?? []
        worst = try c.decodeIfPresent(Worst.self, forKey: .worst)
    }

    /// The first time after `now` when a window starts again and the answer says something else.
    public func nextReset(after now: Date) -> Date? {
        quotas.flatMap(\.windows).compactMap(\.resetsAt).filter { $0 > now }.min()
    }
}

/// The answer of a Mac from before the quotas: two windows of Claude. This is the one place that reads it.
private struct UsageBefore: Decodable {
    struct Window: Decodable {
        let used: Double?
        let resetsAt: Double?
        let status: String?
    }

    struct Alert: Decodable {
        let window: String?
    }

    let account: String?
    let accountEmail: String?
    let windows: [String: Window]?
    let alert: Alert?
    let updatedAt: Double?

    private static let provider = "claude"
    private static let known = [("five_hour", 300, "5h"), ("seven_day", 10_080, "7d")]

    var report: UsageReport {
        let windows = Self.known.compactMap { name, minutes, label -> (name: String, window: UsageWindow)? in
            guard let window = windows?[name], let resetsAt = window.resetsAt, resetsAt > 0 else { return nil }
            let used = window.used.map { Int($0) }
            let level: UsageLevel? = window.status == "rejected" || (used ?? 0) >= 100 ? .exhausted : window.status == "allowed_warning" || (used ?? 0) >= 75 ? .warning : nil
            return (name, UsageWindow(minutes: minutes, label: label, used: used, resetsAt: Date(timeIntervalSince1970: resetsAt), level: level))
        }
        let account = account ?? ""
        guard !windows.isEmpty || !account.isEmpty else { return UsageReport(quotas: []) }
        let key = account.isEmpty ? "" : Self.hash(Self.provider, account)
        let quota = UsageQuota(
            id: Self.hash(Self.provider, key, ""), provider: Self.provider, account: key, email: accountEmail ?? "", windows: windows.map(\.window),
            seenAt: updatedAt.flatMap { $0 > 0 ? Date(timeIntervalSince1970: $0) : nil }, state: windows.isEmpty ? .none : .ok, byTurn: true
        )
        let most = windows.first { $0.name == alert?.window } ?? windows.max { ($0.window.used ?? 0) < ($1.window.used ?? 0) }
        return UsageReport(quotas: [quota], worst: most.map { .init(quota: quota.id, minutes: $0.window.minutes, label: $0.window.label) })
    }

    /// The same id as a newer Mac gives (`accountHash` in the agents plugin), so one subscription on an old and a new Mac is there once.
    private static func hash(_ parts: String...) -> String {
        SHA256.hash(data: Data(parts.joined(separator: "\0").utf8)).prefix(8).map { String(format: "%02x", $0) }.joined()
    }
}

/// The plugin writes RFC 3339 with up to nine digits after the second.
enum UsageTime {
    static func read(_ text: String) -> Date? {
        try? Date(text.replacing(/\.\d+/, with: ""), strategy: .iso8601)
    }

    static func write(_ date: Date) -> String { date.formatted(.iso8601) }
}
