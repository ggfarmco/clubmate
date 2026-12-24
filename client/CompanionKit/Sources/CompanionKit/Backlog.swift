import Foundation

import ClubmateProtocol

public enum BacklogStatus: String, Sendable, Codable, CaseIterable, Identifiable {
    case inProgress = "in_progress"
    case todo
    case idea
    case notNow = "not_now"
    case done
    case wontDo = "wont_do"
    case other

    public var id: String { rawValue }

    public static let groupOrder: [BacklogStatus] = [.inProgress, .todo, .idea, .notNow, .done, .wontDo]
    public static let moveTargets: [BacklogStatus] = [.todo, .idea, .notNow]
    public static let addable: [BacklogStatus] = [.todo, .idea, .notNow]
    public static let folded: Set<BacklogStatus> = [.notNow, .done, .wontDo]

    public var closed: Bool {
        self == .done || self == .wontDo
    }

    public init(from decoder: any Decoder) throws {
        self = BacklogStatus(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .other
    }

    public var label: String {
        switch self {
        case .inProgress: "In progress"
        case .todo: "Todo"
        case .idea: "Idea"
        case .notNow: "Not now"
        case .done: "Done"
        case .wontDo: "Won't do"
        case .other: "Other"
        }
    }

    public var symbol: String {
        switch self {
        case .inProgress: "play.circle"
        case .todo: "circle"
        case .idea: "lightbulb"
        case .notNow: "moon.zzz"
        case .done: "checkmark.circle"
        case .wontDo: "nosign"
        case .other: "questionmark.circle"
        }
    }
}

public enum BacklogPriority: String, Sendable, Codable, CaseIterable, Identifiable {
    case high
    case normal
    case low

    public var id: String { rawValue }

    public init(from decoder: any Decoder) throws {
        self = BacklogPriority(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .normal
    }

    public var label: String {
        switch self {
        case .high: "High"
        case .normal: "Normal"
        case .low: "Low"
        }
    }

    public var glyph: String? {
        switch self {
        case .high: "!!"
        case .normal: nil
        case .low: "↓"
        }
    }
}

public struct BacklogLink: Sendable, Equatable, Identifiable, Decodable {
    public let kind: String
    public let task: Int
    public let title: String?
    public let status: BacklogStatus?

    public var id: Int { task }

    public init(kind: String, task: Int, title: String? = nil, status: BacklogStatus? = nil) {
        self.kind = kind
        self.task = task
        self.title = title
        self.status = status
    }

    public var words: String {
        switch kind {
        case "blocked_by": "blocked by"
        case "blocks": "blocks"
        default: "relates to"
        }
    }

    public var detail: String {
        ([words] + [status.map { $0.label.lowercased() }].compactMap { $0 }).joined(separator: " · ")
    }
}

public struct BacklogCard: Sendable, Equatable, Identifiable, Decodable {
    public let id: String
    public let number: Int
    public let title: String
    public let icon: String
    public let detail: String?
    public let opens: Bool?
    public let own: Bool?

    public var label: String { "#\(number) \(title)" }
}

public struct BacklogAttachment: Sendable, Equatable, Decodable {
    public enum Opens: String, Sendable, Decodable {
        case url, doc, editor, system, other

        public init(from decoder: any Decoder) throws {
            self = Opens(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .other
        }
    }

    public let kind: String
    public let ref: String
    public let title: String?
    public let path: String?
    public let opens: Opens?

    public init(kind: String, ref: String, title: String? = nil, path: String? = nil, opens: Opens? = nil) {
        self.kind = kind
        self.ref = ref
        self.title = title
        self.path = path
        self.opens = opens
    }

    public var label: String {
        title.flatMap { $0.isEmpty ? nil : $0 } ?? ref
    }

    public var symbol: String {
        switch kind {
        case "image": "photo"
        case "artifact": "square.on.square"
        case "url": "link"
        default: "doc"
        }
    }

    public var kindWord: String {
        switch kind {
        case "image": "image"
        case "artifact": "artifact"
        case "url": "link"
        default: "worktree"
        }
    }
}

public struct BacklogOption: Sendable, Equatable, Hashable, Decodable {
    public let value: String
    public let label: String

    public init(value: String, label: String) {
        self.value = value
        self.label = label
    }
}

public struct BacklogAgent: Sendable, Equatable, Hashable, Decodable {
    public let value: String
    public let label: String
    public let word: String?
    public let blocked: String?
    public let models: [BacklogOption]
    public let efforts: [BacklogOption]
    public let modes: [BacklogOption]

    public init(value: String, label: String, word: String? = nil, blocked: String? = nil, models: [BacklogOption] = [], efforts: [BacklogOption] = [], modes: [BacklogOption] = []) {
        self.value = value
        self.label = label
        self.word = word
        self.blocked = blocked
        self.models = models
        self.efforts = efforts
        self.modes = modes
    }

    private enum CodingKeys: String, CodingKey {
        case value, label, word, blocked, models, efforts, modes
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            value: try c.decode(String.self, forKey: .value),
            label: try c.decode(String.self, forKey: .label),
            word: try c.decodeIfPresent(String.self, forKey: .word),
            blocked: try c.decodeIfPresent(String.self, forKey: .blocked),
            models: try c.decodeIfPresent([BacklogOption].self, forKey: .models) ?? [],
            efforts: try c.decodeIfPresent([BacklogOption].self, forKey: .efforts) ?? [],
            modes: try c.decodeIfPresent([BacklogOption].self, forKey: .modes) ?? []
        )
    }
}

public struct BacklogStart: Sendable, Equatable, Decodable {
    public let agents: [BacklogAgent]
    public let modes: [BacklogOption]
    public let `where`: [BacklogOption]
    public let prompt: String
    public let owns: String?

    public init(agents: [BacklogAgent] = [], modes: [BacklogOption] = [], where: [BacklogOption] = [], prompt: String = "", owns: String? = nil) {
        self.agents = agents
        self.modes = modes
        self.where = `where`
        self.prompt = prompt
        self.owns = owns
    }

    private enum CodingKeys: String, CodingKey {
        case agents, modes, `where`, prompt, owns
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            agents: try c.decodeIfPresent([BacklogAgent].self, forKey: .agents) ?? [],
            modes: try c.decodeIfPresent([BacklogOption].self, forKey: .modes) ?? [],
            where: try c.decodeIfPresent([BacklogOption].self, forKey: .where) ?? [],
            prompt: try c.decodeIfPresent(String.self, forKey: .prompt) ?? "",
            owns: try c.decodeIfPresent(String.self, forKey: .owns)
        )
    }
}

public struct BacklogOwnerEvent: Sendable, Equatable, Decodable {
    public let who: String
    public let what: String
    public let at: Date?
    public let tone: String?
    public let session: String?

    public init(who: String, what: String, at: Date? = nil, tone: String? = nil, session: String? = nil) {
        self.who = who
        self.what = what
        self.at = at
        self.tone = tone
        self.session = session
    }

    private enum CodingKeys: String, CodingKey {
        case who, what, at, tone, session
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        self.init(
            who: try c.decodeIfPresent(String.self, forKey: .who) ?? "",
            what: try c.decodeIfPresent(String.self, forKey: .what) ?? "",
            at: (try? c.decodeIfPresent(String.self, forKey: .at)).flatMap { $0.flatMap(Date.parseRFC3339) },
            tone: try c.decodeIfPresent(String.self, forKey: .tone),
            session: session.isEmpty ? nil : session
        )
    }

    public var danger: Bool {
        tone == "danger"
    }
}

public struct BacklogPrimary: Sendable, Equatable, Decodable {
    public enum Action: String, Sendable, Decodable {
        case start, reveal, takeback, other

        public init(from decoder: any Decoder) throws {
            self = Action(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .other
        }
    }

    public let action: Action
    public let label: String
    public let summary: String?
    public let session: String?
    public let run: String?
    public let start: BacklogStart?

    public init(action: Action, label: String, summary: String? = nil, session: String? = nil, run: String? = nil, start: BacklogStart? = nil) {
        self.action = action
        self.label = label
        self.summary = summary
        self.session = session
        self.run = run
        self.start = start
    }
}

public struct BacklogTop: Sendable, Equatable, Decodable {
    public let state: BacklogState?
    public let actions: [BacklogWay]
    public let more: [BacklogWay]
    public let discuss: BacklogStart?

    public init(state: BacklogState? = nil, actions: [BacklogWay] = [], more: [BacklogWay] = [], discuss: BacklogStart? = nil) {
        self.state = state
        self.actions = actions
        self.more = more
        self.discuss = discuss
    }

    private enum CodingKeys: String, CodingKey {
        case state, actions, more, discuss
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            state: try? c.decodeIfPresent(BacklogState.self, forKey: .state),
            actions: BacklogWay.known(try c.decodeIfPresent([JSONValue].self, forKey: .actions)),
            more: BacklogWay.known(try c.decodeIfPresent([JSONValue].self, forKey: .more)),
            discuss: try? c.decodeIfPresent(BacklogStart.self, forKey: .discuss)
        )
    }

    public func way(_ kind: BacklogWay.Kind) -> BacklogWay? {
        (actions + more).first { $0.kind == kind }
    }
}

public struct BacklogTask: Sendable, Equatable, Identifiable, Decodable {
    public let id: Int
    public let title: String
    public let description: String
    public let descriptionHtml: String?
    public let status: BacklogStatus
    public let priority: BacklogPriority
    public let claimedBy: String?
    public let claimedAt: Date?
    public let note: String
    public let tags: [String]
    public let createdBy: String
    public let createdAt: Date?
    public let updatedAt: Date?
    public let links: [BacklogLink]
    public let attachments: [BacklogAttachment]
    public let cards: [BacklogCard]
    public let primary: BacklogPrimary?
    public let ownerState: String?
    public let lastOwner: BacklogOwnerEvent?
    public let history: [BacklogOwnerEvent]
    public let place: BacklogMark?
    public let top: BacklogTop?

    public init(id: Int, title: String, description: String = "", descriptionHtml: String? = nil, status: BacklogStatus, priority: BacklogPriority = .normal, claimedBy: String? = nil, claimedAt: Date? = nil, note: String = "", tags: [String] = [], createdBy: String = "user", createdAt: Date? = nil, updatedAt: Date? = nil, links: [BacklogLink] = [], attachments: [BacklogAttachment] = [], cards: [BacklogCard] = [], primary: BacklogPrimary? = nil, ownerState: String? = nil, lastOwner: BacklogOwnerEvent? = nil, history: [BacklogOwnerEvent] = [], place: BacklogMark? = nil, top: BacklogTop? = nil) {
        self.id = id
        self.title = title
        self.description = description
        self.descriptionHtml = descriptionHtml
        self.status = status
        self.priority = priority
        self.claimedBy = claimedBy
        self.claimedAt = claimedAt
        self.note = note
        self.tags = tags
        self.createdBy = createdBy
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.links = links
        self.attachments = attachments
        self.cards = cards
        self.primary = primary
        self.ownerState = ownerState
        self.lastOwner = lastOwner
        self.history = history
        self.place = place
        self.top = top
    }

    private enum CodingKeys: String, CodingKey {
        case id, title, description, descriptionHtml, status, priority, claimedBy, claimedAt, note, tags, createdBy, createdAt, updatedAt, links, attachments, cards, primary, ownerState, lastOwner, history, place, top
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let text = { (key: CodingKeys) in try c.decodeIfPresent(String.self, forKey: key) ?? "" }
        let date = { (key: CodingKeys) in (try? c.decodeIfPresent(String.self, forKey: key)).flatMap { $0.flatMap(Date.parseRFC3339) } }
        let owner = try text(.claimedBy)
        self.init(
            id: try c.decode(Int.self, forKey: .id),
            title: try text(.title),
            description: try text(.description),
            descriptionHtml: try c.decodeIfPresent(String.self, forKey: .descriptionHtml),
            status: try c.decodeIfPresent(BacklogStatus.self, forKey: .status) ?? .other,
            priority: try c.decodeIfPresent(BacklogPriority.self, forKey: .priority) ?? .normal,
            claimedBy: owner.isEmpty ? nil : owner,
            claimedAt: date(.claimedAt),
            note: try text(.note),
            tags: try c.decodeIfPresent([String].self, forKey: .tags) ?? [],
            createdBy: try text(.createdBy),
            createdAt: date(.createdAt),
            updatedAt: date(.updatedAt),
            links: try c.decodeIfPresent([BacklogLink].self, forKey: .links) ?? [],
            attachments: try c.decodeIfPresent([BacklogAttachment].self, forKey: .attachments) ?? [],
            cards: (try? c.decodeIfPresent([BacklogCard].self, forKey: .cards)) ?? [],
            primary: try c.decodeIfPresent(BacklogPrimary.self, forKey: .primary),
            ownerState: try c.decodeIfPresent(String.self, forKey: .ownerState).flatMap { $0.isEmpty ? nil : $0 },
            lastOwner: try c.decodeIfPresent(BacklogOwnerEvent.self, forKey: .lastOwner),
            history: try c.decodeIfPresent([BacklogOwnerEvent].self, forKey: .history) ?? [],
            place: try? c.decodeIfPresent(BacklogMark.self, forKey: .place),
            top: try? c.decodeIfPresent(BacklogTop.self, forKey: .top)
        )
    }

    public var number: String {
        "#\(id)"
    }

    public var noteLine: String? {
        note.split(whereSeparator: \.isNewline).first.map(String.init)
    }

    public var claimedByUser: Bool {
        claimedBy == "user"
    }

    public static func grouped(_ tasks: [BacklogTask]) -> [(status: BacklogStatus, tasks: [BacklogTask])] {
        let buckets = Dictionary(grouping: tasks, by: \.status)
        return (BacklogStatus.groupOrder + [.other]).compactMap { status in
            guard let list = buckets[status], !list.isEmpty else { return nil }
            return (status, list)
        }
    }
}

public struct BacklogSearch: Sendable, Equatable {
    public let query: String
    public let number: Int?
    public let pinned: BacklogTask?
    public let matches: [BacklogTask]

    public init(_ query: String, results: [BacklogTask]) {
        self.query = query
        let number = Self.number(query)
        self.number = number
        pinned = results.first.flatMap { $0.id == number ? $0 : nil }
        matches = pinned == nil ? results : Array(results.dropFirst())
    }

    public static func number(_ query: String) -> Int? {
        let query = query.trimmingCharacters(in: .whitespacesAndNewlines)
        return Int(query.hasPrefix("#") ? String(query.dropFirst()) : query).flatMap { $0 > 0 ? $0 : nil }
    }

    public var groups: [(status: BacklogStatus, tasks: [BacklogTask])] {
        BacklogTask.grouped(matches)
    }

    public var missing: String? {
        guard let number, pinned == nil else { return nil }
        return "No task #\(number)"
    }

    public var isEmpty: Bool {
        pinned == nil && missing == nil && matches.isEmpty
    }
}

public struct BacklogDraft: Sendable, Equatable {
    public var title: String
    public var description: String
    public var priority: BacklogPriority
    public var status: BacklogStatus

    public init(title: String = "", description: String = "", priority: BacklogPriority = .normal, status: BacklogStatus = .todo) {
        self.title = title
        self.description = description
        self.priority = priority
        self.status = status
    }

    public init(_ task: BacklogTask) {
        self.init(title: task.title, description: task.description, priority: task.priority, status: task.status)
    }

    public var trimmedTitle: String {
        title.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var typed: String {
        [trimmedTitle, description].filter { !$0.isEmpty }.joined(separator: "\n\n")
    }

    public var isValid: Bool {
        !trimmedTitle.isEmpty && !trimmedTitle.contains(where: \.isNewline)
    }

    public func addArgs() -> JSONValue {
        var args: [String: JSONValue] = ["title": .string(trimmedTitle), "priority": .string(priority.rawValue), "status": .string(status.rawValue)]
        if !description.isEmpty { args["description"] = .string(description) }
        return .object(args)
    }

    public func changes(from task: BacklogTask) -> [String: JSONValue] {
        var args: [String: JSONValue] = [:]
        if trimmedTitle != task.title { args["title"] = .string(trimmedTitle) }
        if description != task.description { args["description"] = .string(description) }
        if priority != task.priority { args["priority"] = .string(priority.rawValue) }
        if status != task.status, status != .inProgress, status != .wontDo, status != .other { args["status"] = .string(status.rawValue) }
        return args
    }

    public func rebased(from base: BacklogTask, onto mac: BacklogTask) -> (draft: BacklogDraft, conflicts: [BacklogConflict]) {
        var draft = self
        var conflicts: [BacklogConflict] = []
        func merge<T: Equatable>(_ field: WritableKeyPath<BacklogDraft, T>, _ label: String, mine: T, old: T, theirs: T, shown: String) {
            if mine == old {
                draft[keyPath: field] = theirs
            } else if theirs != old, mine != theirs {
                conflicts.append(BacklogConflict(field: label, mac: shown))
            }
        }
        merge(\.title, "Title", mine: trimmedTitle, old: base.title, theirs: mac.title, shown: mac.title)
        merge(\.description, "Description", mine: description, old: base.description, theirs: mac.description, shown: mac.description)
        merge(\.priority, "Priority", mine: priority, old: base.priority, theirs: mac.priority, shown: mac.priority.label)
        merge(\.status, "Status", mine: status, old: base.status, theirs: mac.status, shown: mac.status.label)
        if mac.status == .inProgress { draft.status = mac.status }
        return (draft, conflicts)
    }
}

public struct BacklogConflict: Sendable, Equatable, Identifiable {
    public let field: String
    public let mac: String

    public init(field: String, mac: String) {
        self.field = field
        self.mac = mac
    }

    public var id: String { field }
}

extension QueuedAction {
    public var canResend: Bool {
        (kind == .report && failure != nil && failure != Self.reportFilesGone) || (failure == Self.changedOnMac && command.hasPrefix("backlog."))
    }

    public var change: String? {
        guard command == BacklogCommand.update, let args = args?.objectValue else { return nil }
        let parts = [
            args["priority"]?.stringValue.flatMap(BacklogPriority.init(rawValue:)).map { "Priority → \($0.label)" },
            args["status"]?.stringValue.flatMap(BacklogStatus.init(rawValue:)).map { "Status → \($0.label)" },
        ].compactMap { $0 }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }
}

extension BacklogTask: SyncedItem {
    public static let field = "tasks"
}
