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

    /// Who works on the card. The name opens the session of `run`; without it the name only reads.
    public struct Agent: Sendable, Equatable {
        public let name: String
        public let run: String?

        public init(name: String, run: String? = nil) {
            self.name = name
            self.run = run
        }

        init?(_ value: JSONValue?) {
            guard let fields = value?.objectValue, let name = fields["name"]?.stringValue, !name.isEmpty else { return nil }
            self.init(name: name, run: fields["opens"]?.boolValue == true ? fields["run"]?.stringValue : nil)
        }
    }

    public let id: String
    public let number: Int?
    public let title: String
    public let state: String
    public let help: String?
    public let tone: Tone
    public let fallback: SDUIBoardFallback?
    public let group: String?
    public let activity: String?
    /// The question that waits for the user: the tile starts with it.
    public let ask: String?
    /// Why the card stands, in red.
    public let stuck: String?
    /// What the card waits for while nothing is wrong.
    public let waits: String?
    public let stage: String?
    public let agent: Agent?
    public let epic: SDUIEpicLink?
    public let into: String?

    public init(id: String, number: Int? = nil, title: String, state: String, help: String? = nil, tone: Tone = .neutral, fallback: SDUIBoardFallback? = nil, group: String? = nil, activity: String? = nil, ask: String? = nil, stuck: String? = nil, waits: String? = nil, stage: String? = nil, agent: Agent? = nil, epic: SDUIEpicLink? = nil, into: String? = nil) {
        self.id = id
        self.number = number
        self.title = title
        self.state = state
        self.help = help
        self.tone = tone
        self.fallback = fallback
        self.group = group
        self.activity = activity
        self.ask = ask
        self.stuck = stuck
        self.waits = waits
        self.stage = stage
        self.agent = agent
        self.epic = epic
        self.into = into
    }

    /// The line under the number: the branch the work lands in, or what the card waits for.
    public var below: String? { waits ?? into.map { "Into \($0)" } }

    public func spoken(now: Date = .now) -> String {
        var words = help.map { $0.components(separatedBy: "\n") } ?? [ask, title, state].compactMap(\.self)
        if let chip = fallback?.chip(now: now) { words.insert(chip, at: ask == nil ? 0 : 1) }
        return words.joined(separator: "\n")
    }
}

/// The pages of epics. The row Epics in the list of Factory stands for all of them.
public enum FactoryEpics {
    public static let list = "factory.epics"
    public static let page = "factory.epic"
    private static let row = "epics"
    private static let ofCard: Set = ["factory.card", "factory.gate", "factory.doc", "factory.changes"]

    /// The row to mark for the open pages, the front one last. A page of a card keeps the mark of the page under it.
    public static func row(over routes: [String]) -> String? {
        guard let place = routes.last(where: { !ofCard.contains($0) }) else { return nil }
        return place == list || place == page ? row : nil
    }
}

public struct SDUIEpicLink: Sendable, Equatable {
    public let id: String
    public let number: Int
    public let title: String?
    public let activity: String

    public var label: String { "Epic #\(number)" }

    public init(id: String, number: Int, title: String? = nil, activity: String) {
        self.id = id
        self.number = number
        self.title = title
        self.activity = activity
    }

    public init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let id = fields["id"]?.stringValue, let activity = fields["activity"]?.stringValue,
              let number = fields["number"]?.numberValue.flatMap({ Int(exactly: $0) }) else { return nil }
        self.init(id: id, number: number, title: fields["title"]?.stringValue, activity: activity)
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
            help: filled("help"),
            tone: fields["tone"]?.stringValue.flatMap(Tone.init(rawValue:)) ?? .neutral,
            fallback: SDUIBoardFallback(fields["fallback"]),
            group: fields["group"]?.stringValue,
            activity: filled("activity"),
            ask: filled("ask"),
            stuck: filled("stuck"),
            waits: filled("waits"),
            stage: filled("stage"),
            agent: Agent(fields["agent"]),
            epic: SDUIEpicLink(fields["epic"]),
            into: filled("into")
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
