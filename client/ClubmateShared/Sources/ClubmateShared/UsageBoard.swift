import Foundation

/// What is known about the limits of one computer.
public struct UsageSource: Equatable, Sendable {
    public let id: String
    public let name: String
    public let report: UsageReport?
    public let online: Bool
    /// The person here is not the owner of the computer: its accounts are not theirs.
    public let guest: Bool

    public init(id: String, name: String, report: UsageReport?, online: Bool, guest: Bool = false) {
        self.id = id
        self.name = name
        self.report = guest ? nil : report
        self.online = online
        self.guest = guest
    }
}

/// One quota with its newest report. Several computers can have the same one.
public struct UsageEntry: Equatable, Sendable, Identifiable {
    public let id: String
    public let quota: UsageQuota
    /// The computer that the report is from.
    public let source: UsageSource
    public let computers: [String]

    public var hasWindows: Bool { !quota.windows.isEmpty }
}

public struct UsageGroup: Equatable, Sendable, Identifiable {
    public let source: UsageSource
    public let entries: [UsageEntry]

    public var id: String { source.id }
}

/// The limits of all computers. The first one is the computer that the person looks at.
public struct UsageBoard: Equatable, Sendable {
    /// A quota stands once, in the group of the first computer that has it.
    public let groups: [UsageGroup]

    public init(_ sources: [UsageSource]) {
        var newest: [String: (quota: UsageQuota, source: UsageSource)] = [:]
        var names: [String: [String]] = [:]
        // A row with no account is of its computer: nothing proves that two of them are the same.
        let key = { (quota: UsageQuota, source: UsageSource) in quota.account.isEmpty ? quota.id + "@" + source.id : quota.id }
        for source in sources {
            for quota in source.report?.quotas ?? [] {
                let key = key(quota, source)
                names[key, default: []].append(source.name)
                if let known = newest[key], known.quota.seenAt ?? .distantPast >= quota.seenAt ?? .distantPast { continue }
                newest[key] = (quota, source)
            }
        }
        var shown: Set<String> = []
        groups = sources.map { source in
            let entries = (source.report?.quotas ?? []).compactMap { quota -> UsageEntry? in
                let key = key(quota, source)
                guard let best = newest[key], shown.insert(key).inserted else { return nil }
                return UsageEntry(id: key, quota: best.quota, source: best.source, computers: names[key] ?? [])
            }
            return UsageGroup(source: source, entries: entries)
        }
    }

    /// The window to call out for the first computer. Nil when nothing current is known.
    public func line(now: Date) -> UsageLine? {
        guard let first = groups.first, first.source.online, let worst = first.source.report?.worst,
              let entry = first.entries.first(where: { $0.quota.id == worst.quota }),
              let window = entry.quota.windows.first(where: { $0.minutes == worst.minutes && $0.label == worst.label }),
              !window.ended(now), window.used != nil || window.level != nil else { return nil }
        let rivals = Set(first.entries.map(\.quota).filter { $0.provider == entry.quota.provider && !$0.account.isEmpty }.map(\.account))
        return UsageLine(entry: entry, window: window, account: rivals.count > 1 && !entry.quota.email.isEmpty ? UsageWords.short(entry.quota.email) : nil)
    }

    /// The services whose numbers come only with their turns.
    public var byTurn: [String] {
        var out: [String] = []
        for quota in groups.flatMap(\.entries).map(\.quota) where quota.byTurn && !quota.windows.isEmpty && !out.contains(quota.service) { out.append(quota.service) }
        return out
    }
}

/// The one window that the button of the Mac and the row of the phone show.
public struct UsageLine: Equatable, Sendable {
    public let entry: UsageEntry
    public let window: UsageWindow
    public let account: String?

    public var level: UsageLevel? { window.level }

    private var lead: String { ([entry.quota.service] + [account].compactMap(\.self)).joined(separator: " · ") + " · " }

    /// "Claude · 7d 100%"
    public var text: String { lead + window.label + " " + (window.used.map { "\($0)%" } ?? "limit reached") }

    /// "100%", for a place that has no room. Empty when the share is not known.
    public var brief: String { window.used.map { "\($0)%" } ?? "" }

    /// "Claude · 7d limit reached · resets Thu"
    public func sentence(now: Date, calendar: Calendar = .autoupdatingCurrent) -> String {
        guard let level else { return text }
        let reset = window.resetsAt.map { " · resets " + UsageWords.clock($0, now: now, calendar: calendar) } ?? ""
        return (level == .exhausted ? lead + window.label + " limit reached" : text) + reset
    }

    /// All that the button leaves out, for the tooltip and VoiceOver.
    public func detail(now: Date, calendar: Calendar = .autoupdatingCurrent) -> String {
        let row = UsageRow(window, online: true, now: now, calendar: calendar)
        let head = [entry.title, entry.quota.email, window.label].filter { !$0.isEmpty }.joined(separator: " · ")
        return [head + ": " + row.value, row.note, entry.status(now: now, calendar: calendar)].filter { !$0.isEmpty }.joined(separator: "\n")
    }
}

extension UsageEntry {
    /// "Codex · Extended"
    public var title: String { ([quota.service] + (quota.name.isEmpty ? [] : [quota.name])).joined(separator: " · ") }

    /// When the numbers are from, or why there are none.
    public func status(now: Date, calendar: Calendar = .autoupdatingCurrent) -> String {
        switch quota.state {
        case .signedOut: return quota.email.isEmpty ? "" : UsageWords.signedOut
        case .none: return "Signed in"
        case .unavailable where !hasWindows: return "Unavailable"
        default: return quota.seenAt.map { "Seen " + UsageWords.seen($0, now: now, calendar: calendar) } ?? ""
        }
    }

    public var account: String { quota.email.isEmpty && quota.state == .signedOut ? UsageWords.signedOut : quota.email }

    public var message: String? {
        switch quota.state {
        case .ok: nil
        case .none: "No data yet." + (quota.byTurn ? " It appears after \(quota.service)'s next turn." : "")
        case .signedOut: "Sign in on \(source.name == UsageWords.here ? "this Mac" : source.name) to see your limits."
        case .unavailable: "Couldn't refresh." + (source.online ? "" : " \(source.name) is offline.")
        }
    }

    public func rows(now: Date, calendar: Calendar = .autoupdatingCurrent) -> [UsageRow] {
        quota.windows.enumerated().map { UsageRow($1, id: $0, online: source.online, now: now, calendar: calendar) }
    }
}

/// The words of one window.
public struct UsageRow: Equatable, Sendable, Identifiable {
    public let id: Int
    public let label: String
    public let level: UsageLevel?
    /// "42%", "Limit reached" or "—".
    public let share: String
    /// " used" after a percentage.
    public let unit: String
    /// "Resets Thu at 09:00"
    public let note: String

    public init(_ raw: UsageWindow, id: Int = 0, online: Bool, now: Date, calendar: Calendar = .autoupdatingCurrent) {
        let window = raw.at(now)
        self.id = id
        label = window.label.isEmpty ? "Limit" : window.label
        level = window.level
        share = window.used.map { "\($0)%" } ?? (window.level == .exhausted ? "Limit reached" : "—")
        unit = window.used == nil ? "" : " used"
        note = if raw.ended(now) {
            online ? "Reset passed · Awaiting update" : "Reset passed"
        } else if let reset = window.resetsAt {
            online ? "Resets " + UsageWords.moment(reset, now: now, calendar: calendar) : "Last report · resets " + UsageWords.clock(reset, now: now, calendar: calendar)
        } else {
            ""
        }
    }

    public var value: String { share + unit }

    /// "42% used · resets at 16:00", in one piece for the phone.
    public var sentence: String {
        guard !note.isEmpty else { return value }
        return value + " · " + (note.hasPrefix("Resets") ? note.prefix(1).lowercased() + note.dropFirst() : note)
    }
}

public enum UsageWords {
    public static let title = "Usage limits"
    public static let here = "This Mac"
    public static let icon = "gauge.with.needle"
    static let signedOut = "Not signed in"

    /// "Claude updates after each turn."
    public static func byTurn(_ services: [String]) -> String? {
        guard let last = services.last else { return nil }
        guard services.count > 1 else { return last + " updates after each turn." }
        return services.dropLast().joined(separator: ", ") + " and " + last + " update after each turn."
    }

    /// The time in the next 24 hours, then the day.
    public static func clock(_ date: Date, now: Date, calendar: Calendar = .autoupdatingCurrent) -> String {
        date.timeIntervalSince(now) < 24 * 3600 ? time(date, calendar) : day(date, now: now, calendar: calendar)
    }

    /// "at 16:00", "Thu at 09:00"
    static func moment(_ date: Date, now: Date, calendar: Calendar) -> String {
        (calendar.isDate(date, inSameDayAs: now) ? "" : day(date, now: now, calendar: calendar) + " ") + "at " + time(date, calendar)
    }

    static func seen(_ date: Date, now: Date, calendar: Calendar) -> String {
        let seconds = max(0, now.timeIntervalSince(date))
        if seconds < 60 { return "just now" }
        if seconds < 3600 { return "\(Int(seconds) / 60) min ago" }
        if calendar.isDate(date, inSameDayAs: now) { return "\(Int(seconds) / 3600) h ago" }
        if let before = calendar.date(byAdding: .day, value: -1, to: now), calendar.isDate(date, inSameDayAs: before) { return "yesterday at " + time(date, calendar) }
        return moment(date, now: now, calendar: calendar)
    }

    /// "alexandria…1": the name before the @, also when it is long.
    static func short(_ email: String) -> String {
        let name = String(email.prefix { $0 != "@" })
        return name.count <= 12 ? name : name.prefix(10) + "…" + name.suffix(1)
    }

    /// A weekday names one day only within a week.
    private static func day(_ date: Date, now: Date, calendar: Calendar) -> String {
        let days = calendar.dateComponents([.day], from: calendar.startOfDay(for: now), to: calendar.startOfDay(for: date)).day ?? 0
        let style = style(calendar)
        return date.formatted(abs(days) < 7 ? style.weekday(.abbreviated) : style.day().month(.abbreviated))
    }

    private static func time(_ date: Date, _ calendar: Calendar) -> String {
        date.formatted(style(calendar).hour().minute())
    }

    private static func style(_ calendar: Calendar) -> Date.FormatStyle {
        Date.FormatStyle(locale: calendar.locale ?? .autoupdatingCurrent, calendar: calendar, timeZone: calendar.timeZone)
    }
}
