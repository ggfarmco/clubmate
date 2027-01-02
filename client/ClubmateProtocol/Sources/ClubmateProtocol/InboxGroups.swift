import Foundation

public protocol WaitingItem: Sendable, Equatable {
    var id: String { get }
    var at: Date { get }
    var requests: [String] { get }
    var shortNumber: String? { get }
    var asker: String? { get }
    /// Its words can be taken back at any time, so nothing that stays after the row has them.
    var isRevocable: Bool { get }
}

extension WaitingItem {
    public var isRevocable: Bool { false }

    public static func older(_ one: Self, _ other: Self) -> Bool {
        one.at != other.at ? one.at < other.at : one.id < other.id
    }
}

public struct InboxNote: Sendable, Equatable, Identifiable {
    public let id: String
    public let item: String?
    public let request: String?
    public let kind: NotificationKind
    public let name: String
    public let point: String
    public let date: Date
    public let since: Date?
    public let read: Bool
    public let listed: Bool
    public let workspace: String?

    public init(id: String, item: String? = nil, request: String? = nil, kind: NotificationKind, name: String, point: String = "", date: Date, since: Date? = nil, read: Bool = false, listed: Bool = false, workspace: String? = nil) {
        self.id = id
        self.item = item
        self.request = request
        self.kind = kind
        self.name = name
        self.point = point
        self.date = date
        self.since = since
        self.read = read
        self.listed = listed
        self.workspace = workspace
    }

    private static let empty: Set<String> = ["asks you a question", "has a question", "wants permission", "please answer the following questions.", "finished"]

    public static func point(_ message: String, kind: NotificationKind) -> String {
        let text = CardEntry.words(message.trimmingCharacters(in: .whitespacesAndNewlines))
        if empty.contains(text.lowercased()) { return "" }
        if kind == .done, text.wholeMatch(of: /Done · \d+ open/) != nil { return "" }
        return text
    }

    public static func listed(_ flag: Bool?, session: String?, viaAgent: Bool) -> Bool {
        if let flag { return flag }
        guard let session, !viaAgent else { return false }
        return AgentSessionID.matches(session) || CardEntry.matches(session) || GateEntry.matches(session) || SettingsEntry.matches(session) || GraphRunID.matches(session)
    }

    public func belongs(to row: some WaitingItem) -> Bool {
        guard let item, item == row.id else { return false }
        // A question to a person has an id of its own: every notice with it is about this question.
        if let id = item.split(separator: "|").last, QuestionEntry.matches(String(id)) { return true }
        guard let request, !row.requests.isEmpty else { return (since ?? date) >= row.at }
        return row.requests.contains(request)
    }
}

public struct InboxSplit: Sendable, Equatable {
    public private(set) var asks: [InboxNote] = []
    public private(set) var stuck: [InboxNote] = []
    public private(set) var past: [InboxNote] = []
    public let count: Int

    public init<Row: WaitingItem>(rows: [Row], answered: [Row] = [], notes: [InboxNote], eachError: Bool = false, fetched: (InboxNote) -> Date?) {
        let byID = Dictionary(rows.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        let pale = Dictionary(answered.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        var asking: Set<String> = []
        for note in notes.sorted(by: { ($0.date, $0.id) > ($1.date, $1.id) }) {
            let row = note.item.flatMap { byID[$0] }
            if note.kind == .stuck {
                if note.read || row != nil && !eachError { past.append(note) } else { stuck.append(note) }
                continue
            }
            guard note.kind.asks else {
                past.append(note)
                continue
            }
            if let row, note.belongs(to: row) || !note.listed && !note.read { continue }
            let open = note.listed ? row == nil && fetched(note).map { note.date > $0 } ?? !note.read : !note.read
            if !open, let gone = note.item.flatMap({ pale[$0] }), note.belongs(to: gone) { continue }
            if open, note.item.map({ asking.insert($0).inserted }) ?? true { asks.append(note) } else { past.append(note) }
        }
        asks.reverse()
        count = rows.count + asks.count + stuck.count
    }
}

public struct InboxDay: Sendable, Equatable, Identifiable {
    public struct Line: Sendable, Equatable, Identifiable {
        public let note: InboxNote
        public let point: String
        public let times: Int

        public var id: String { note.id }

        fileprivate var titled: Line {
            times > 1 && note.kind == .done && point.isEmpty ? Line(note: note, point: "Finished", times: times) : self
        }
    }

    public struct Fold: Sendable, Equatable, Identifiable {
        public enum Kind: String, Sendable {
            case finished
            case closed
        }

        public let kind: Kind
        public let start: Date
        public let count: Int
        public let lines: [Line]

        public var id: String { "\(kind.rawValue)|\(start.timeIntervalSince1970)" }

        public var title: String {
            switch kind {
            case .finished: "\(count) finished"
            case .closed: count == 1 ? "1 closed request" : "\(count) closed requests"
            }
        }
    }

    public let start: Date
    public let title: String
    public let finished: Fold
    public let closed: Fold
    public let rest: [Line]

    public var id: Date { start }

    public static func list(_ past: [InboxNote], kind: NotificationKind? = nil, eachError: Bool = false, now: Date, calendar: Calendar = .autoupdatingCurrent) -> [InboxDay] {
        var days: [(start: Date, notes: [InboxNote])] = []
        for note in past where kind == nil || note.kind == kind {
            let start = calendar.startOfDay(for: note.date)
            if days.last?.start == start { days[days.count - 1].notes.append(note) } else { days.append((start, [note])) }
        }
        return days.map { day in
            let folded = kind == nil
            let key = eachError ? repeatKey : joinKey
            let repeated = eachError ? Set(Dictionary(grouping: day.notes.filter { $0.kind == .done }, by: repeatKey).filter { $0.value.count > 1 }.keys) : []
            let single = { (note: InboxNote) in note.kind == .done && !repeated.contains(repeatKey(note)) }
            return InboxDay(
                start: day.start,
                title: title(day.start, now: now, calendar: calendar),
                finished: fold(.finished, day.start, day.notes.filter { folded && single($0) }, key),
                closed: fold(.closed, day.start, day.notes.filter { folded && $0.kind.asks }, joinKey),
                rest: join(day.notes.filter { !folded || !single($0) && !$0.kind.asks }, key).map { eachError ? $0.titled : $0 }
            )
        }
    }

    public static func age(_ date: Date, now: Date, calendar: Calendar = .autoupdatingCurrent) -> String {
        guard !calendar.isDate(date, inSameDayAs: now) else { return ShortAge.since(date, now: now) }
        let parts = calendar.dateComponents([.hour, .minute], from: date)
        return String(format: "%02d:%02d", parts.hour ?? 0, parts.minute ?? 0)
    }

    private static func title(_ start: Date, now: Date, calendar: Calendar) -> String {
        if calendar.isDate(start, inSameDayAs: now) { return "Earlier today" }
        if let yesterday = calendar.date(byAdding: .day, value: -1, to: now), calendar.isDate(start, inSameDayAs: yesterday) { return "Yesterday" }
        return start.formatted(Date.FormatStyle(locale: Locale(identifier: "en_GB"), calendar: calendar, timeZone: calendar.timeZone).weekday(.abbreviated).day().month(.abbreviated))
    }

    private static func fold(_ kind: Fold.Kind, _ start: Date, _ notes: [InboxNote], _ key: (InboxNote) -> String?) -> Fold {
        Fold(kind: kind, start: start, count: notes.count, lines: join(notes, key))
    }

    private static func join(_ notes: [InboxNote], _ key: (InboxNote) -> String?) -> [Line] {
        var lines: [Line] = []
        var places: [String: Int] = [:]
        for note in notes {
            guard let key = key(note) else {
                lines.append(Line(note: note, point: note.point, times: 1))
                continue
            }
            if let place = places[key] {
                let line = lines[place]
                lines[place] = Line(note: line.note, point: line.point.isEmpty ? note.point : line.point, times: line.times + 1)
            } else {
                places[key] = lines.count
                lines.append(Line(note: note, point: note.point, times: 1))
            }
        }
        return lines
    }

    private static func repeatKey(_ note: InboxNote) -> String? {
        guard note.kind == .done || note.kind == .info && joinKey(note) == nil, !note.name.isEmpty else { return joinKey(note) }
        return [note.kind.rawValue, note.workspace ?? "", note.name, note.point].joined(separator: "|")
    }

    private static func joinKey(_ note: InboxNote) -> String? {
        switch note.kind {
        case .done:
            return note.point.isEmpty ? note.item.map { "done|" + $0 } : nil
        case .needsInput, .permission, .question:
            return "ask|" + (note.item ?? note.name) + "|" + note.point
        case .info:
            return note.name.prefixMatch(of: /#\d/) == nil ? nil : "info|" + note.name
        case .stuck:
            return nil
        }
    }
}

public struct WaitingTrail<Item: WaitingItem>: Sendable, Equatable {
    public struct Row: Sendable, Equatable, Identifiable {
        public let item: Item
        public let word: String?

        public var id: String { item.id }
    }

    private struct Answered: Sendable, Equatable {
        let item: Item
        let word: String
        let turn: Int
    }

    private var seen: [String: Item] = [:]
    private var answered: [String: Answered] = [:]
    private var turn = 0

    public init() {}

    public var last: String? {
        answered.values.max { $0.turn < $1.turn }.map { answer in
            [answer.word, answer.item.shortNumber].compactMap { $0 }.joined(separator: " ")
        }
    }

    public var gone: [Item] {
        answered.values.map(\.item)
    }

    @discardableResult
    public mutating func update(_ needs: [Item], listed: (Item) -> Bool, word: (Item) -> String) -> [Item] {
        let now = Dictionary(needs.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        let askers = Set(needs.compactMap(\.asker))
        var left: [Item] = []
        for (id, item) in seen where now[id] == nil && listed(item) {
            seen[id] = nil
            if askers.contains(id) || item.asker.map({ now[$0] != nil }) == true { continue }
            left.append(item)
            if item.isRevocable { continue }
            turn += 1
            answered[id] = Answered(item: item, word: word(item), turn: turn)
        }
        for (id, item) in now {
            if let old = seen[id], old.at < item.at { left.append(old) }
            seen[id] = item
            answered[id] = nil
        }
        return left.sorted(by: Item.older)
    }

    /// A local reply can confirm an item after it left the live list.
    public func resolving(_ word: (Item) -> String?) -> Self {
        var result = self
        for (id, answer) in answered {
            if let text = word(answer.item), text != answer.word {
                result.answered[id] = Answered(item: answer.item, word: text, turn: answer.turn)
            }
        }
        return result
    }

    public mutating func settle() {
        answered = [:]
    }

    public mutating func keep(_ keeps: (Item) -> Bool) {
        seen = seen.filter { keeps($0.value) }
        answered = answered.filter { keeps($0.value.item) }
    }

    public func rows(_ needs: [Item]) -> [Row] {
        let ids = Set(needs.map(\.id))
        let rows = needs.map { Row(item: $0, word: nil) } + answered.values.filter { !ids.contains($0.item.id) }.map { Row(item: $0.item, word: $0.word) }
        return rows.sorted { Item.older($0.item, $1.item) }
    }
}
