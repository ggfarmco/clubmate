import Foundation

public struct SDUIBoard: Sendable, Equatable {
    public let selected: String?
    public let focusColumn: String?
    public let columns: [SDUIBoardColumn]

    public init(selected: String? = nil, focusColumn: String? = nil, columns: [SDUIBoardColumn]) {
        self.selected = selected
        self.focusColumn = focusColumn
        self.columns = columns
    }
}

public struct SDUIBoardColumn: Sendable, Equatable, Identifiable {
    public let id: String
    public let title: String
    public let kind: String
    public let count: Int
    public let rail: Bool
    public let more: Int
    public let groups: [SDUIBoardGroup]
    public let cards: [SDUIBoardCard]
    public let note: String?
    public let noteTone: SDUIBoardCard.Tone

    public init(id: String, title: String, kind: String, count: Int, rail: Bool = false, more: Int = 0, groups: [SDUIBoardGroup] = [], cards: [SDUIBoardCard] = [], note: String? = nil, noteTone: SDUIBoardCard.Tone = .neutral) {
        self.id = id
        self.title = title
        self.kind = kind
        self.count = count
        self.rail = rail
        self.more = more
        self.groups = groups
        self.cards = cards
        self.note = note
        self.noteTone = noteTone
    }
}

extension SDUIBoardColumn {
    public var displayCards: [SDUIBoardCard] {
        guard !groups.isEmpty else { return cards }
        let known = Set(groups.map(\.id))
        return cards.filter { $0.group.map(known.contains) != true } + groups.flatMap { group in cards.filter { $0.group == group.id } }
    }
}

public struct SDUIBoardGroup: Sendable, Equatable, Identifiable {
    public let id: String
    public let title: String
    public let count: Int
    public let queued: Int

    public init(id: String, title: String, count: Int = 0, queued: Int = 0) {
        self.id = id
        self.title = title
        self.count = count
        self.queued = queued
    }

    public var counts: String { queued > 0 ? "\(count) · \(queued) queued" : "\(count)" }
}

public struct SDUIBoardCard: Sendable, Equatable, Identifiable {
    public enum Tone: String, Sendable {
        case neutral
        case warning
        case danger
    }

    public enum Dot: String, Sendable {
        case done
        case here
        case ahead
        case skipped
    }

    public let id: String
    public let number: Int?
    public let title: String
    public let state: String
    public let who: String?
    public let doing: String?
    public let place: String?
    public let help: String?
    public let tone: Tone
    public let fallback: SDUIBoardFallback?
    public let marks: [String]
    public let dots: [Dot]
    public let group: String?
    public let activity: String?
    public let note: String?
    public let live: Bool
    public let ask: String?
    public let by: String?
    public let rule: String?
    public let act: String?
    public let stuck: String?

    public init(id: String, number: Int? = nil, title: String, state: String, who: String? = nil, doing: String? = nil, place: String? = nil, help: String? = nil, tone: Tone = .neutral, fallback: SDUIBoardFallback? = nil, marks: [String] = [], dots: [Dot] = [], group: String? = nil, activity: String? = nil, note: String? = nil, live: Bool = false, ask: String? = nil, by: String? = nil, rule: String? = nil, act: String? = nil, stuck: String? = nil) {
        self.id = id
        self.number = number
        self.title = title
        self.state = state
        self.who = who
        self.doing = doing
        self.place = place
        self.help = help
        self.tone = tone
        self.fallback = fallback
        self.marks = marks
        self.dots = dots
        self.group = group
        self.activity = activity
        self.note = note
        self.live = live
        self.ask = ask
        self.by = by
        self.rule = rule
        self.act = act
        self.stuck = stuck
    }

    public var parts: (who: String, doing: String)? {
        guard let who, let doing else { return nil }
        return (who, doing)
    }

    public var lead: String? { stuck.map { "Stuck · \($0)" } ?? ask }

    public func spoken(now: Date = .now) -> String {
        var words = help.map { $0.components(separatedBy: "\n") } ?? [title, state] + marks + [note].compactMap(\.self)
        if let chip = fallback?.chip(now: now) { words.insert(chip, at: ask == nil ? 0 : 1) }
        return words.joined(separator: "\n")
    }
}

public struct SDUIBoardFallback: Sendable, Equatable {
    public let who: String
    public let deadline: Date?
    public let paused: Bool
    public let left: Int?
    public let waitsForLimit: Date?

    public init(who: String, deadline: Date? = nil, paused: Bool = false, left: Int? = nil, waitsForLimit: Date? = nil) {
        self.who = who
        self.deadline = deadline
        self.paused = paused
        self.left = left
        self.waitsForLimit = waitsForLimit
    }

    public func chip(now: Date, calendar: Calendar = .current) -> String {
        let parts = chipParts(now: now, calendar: calendar)
        return parts.rest.map { "\(parts.lead) → \($0)" } ?? parts.lead
    }

    public func chipParts(now: Date, calendar: Calendar = .current) -> (lead: String, rest: String?) {
        if let waitsForLimit {
            let formatter = DateFormatter()
            formatter.calendar = calendar
            formatter.timeZone = calendar.timeZone
            formatter.locale = Locale(identifier: "en_US_POSIX")
            formatter.dateFormat = "HH:mm"
            return ("fallback waits for the limit · from \(formatter.string(from: waitsForLimit))", nil)
        }
        if paused, let left {
            return ("\(Self.span(seconds: left)) left, paused", nil)
        }
        guard let deadline else { return (who, nil) }
        let seconds = deadline.timeIntervalSince(now)
        return (seconds <= 0 ? "now" : Self.span(seconds: Int(seconds.rounded(.up))), who)
    }

    private static func span(seconds: Int) -> String {
        let minutes = max(0, (seconds + 59) / 60)
        guard minutes >= 60 else { return "\(minutes) min" }
        let rest = minutes % 60
        return rest == 0 ? "\(minutes / 60) h" : "\(minutes / 60) h \(rest) min"
    }
}

extension SDUIBoardFallback {
    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let who = fields["who"]?.stringValue else { return nil }
        self.init(
            who: who.hasSuffix(" (model)") ? String(who.dropLast(8)) : who,
            deadline: Self.date(fields["deadline"]),
            paused: fields["paused"]?.boolValue ?? false,
            left: fields["left"]?.numberValue.flatMap { Int(exactly: $0.rounded()) },
            waitsForLimit: Self.date(fields["waitsForLimit"])
        )
    }

    private static func date(_ value: JSONValue?) -> Date? {
        guard let text = value?.stringValue else { return nil }
        if let date = ISO8601DateFormatter().date(from: text) { return date }
        let fractional = ISO8601DateFormatter()
        fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return fractional.date(from: text)
    }
}

extension SDUIBoardCard {
    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, !id.isEmpty,
              let title = fields["title"]?.stringValue else { return nil }
        let filled = { (key: String) in fields[key]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
        self.init(
            id: id,
            number: fields["number"]?.numberValue.flatMap { Int(exactly: $0) },
            title: title,
            state: fields["state"]?.stringValue ?? "",
            who: filled("who"),
            doing: filled("doing"),
            place: filled("place"),
            help: filled("help"),
            tone: fields["tone"]?.stringValue.flatMap(Tone.init(rawValue:)) ?? .neutral,
            fallback: SDUIBoardFallback(fields["fallback"]),
            marks: fields["marks"]?.arrayValue?.compactMap(\.stringValue) ?? [],
            dots: fields["dots"]?.arrayValue?.compactMap { $0.stringValue.flatMap(Dot.init(rawValue:)) } ?? [],
            group: fields["group"]?.stringValue,
            activity: filled("activity"),
            note: filled("note"),
            live: fields["live"]?.boolValue ?? false,
            ask: filled("ask"),
            by: filled("by"),
            rule: filled("rule"),
            act: filled("act"),
            stuck: filled("stuck")
        )
    }
}

extension SDUIBoardGroup {
    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let title = fields["title"]?.stringValue else { return nil }
        self.init(
            id: id,
            title: title,
            count: fields["count"]?.numberValue.flatMap { Int(exactly: $0) } ?? 0,
            queued: fields["queued"]?.numberValue.flatMap { Int(exactly: $0) } ?? 0
        )
    }
}

extension SDUINode {
    public func board() -> SDUIBoard? {
        guard type == "board" else { return nil }
        return SDUIBoard(
            selected: string("selected"),
            focusColumn: string("focusColumn"),
            columns: children.compactMap { $0.boardColumn() }
        )
    }

    public func boardColumn() -> SDUIBoardColumn? {
        guard type == "boardColumn", let id, let title = string("title"), let kind = string("kind") else { return nil }
        let count = props["count"]?.numberValue.flatMap { Int(exactly: $0) } ?? 0
        let more = props["more"]?.numberValue.flatMap { Int(exactly: $0) } ?? 0
        return SDUIBoardColumn(
            id: id,
            title: title,
            kind: kind,
            count: count,
            rail: bool("rail") ?? false,
            more: more,
            groups: props["groups"]?.arrayValue?.compactMap(SDUIBoardGroup.init) ?? [],
            cards: props["cards"]?.arrayValue?.compactMap(SDUIBoardCard.init) ?? [],
            note: string("note").flatMap { $0.isEmpty ? nil : $0 },
            noteTone: string("noteTone").flatMap(SDUIBoardCard.Tone.init(rawValue:)) ?? .neutral
        )
    }
}
