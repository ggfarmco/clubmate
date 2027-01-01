import Foundation
import Observation

public enum CaptureKind: String, Codable, Sendable, CaseIterable {
    case card, task, session

    public var plugin: String {
        switch self {
        case .card: "Factory"
        case .task: "Backlog"
        case .session: "Agents"
        }
    }

    public var thing: String {
        switch self {
        case .card: "Card"
        case .task: "Task"
        case .session: "Session"
        }
    }

    public var icon: String {
        switch self {
        case .card: "square.grid.3x2"
        case .task: "checklist"
        case .session: "sparkles"
        }
    }

    var mayBeThere: String {
        switch self {
        case .card: "The card may be on the board already."
        case .task: "The task may be in the backlog already."
        case .session: "The session may be running already."
        }
    }
}

public struct CaptureBoard: Codable, Sendable, Equatable, Identifiable {
    public let id: String
    public let title: String
    public var before: String
    public var after: String

    public init(id: String, title: String, before: String = "", after: String = "") {
        self.id = id
        self.title = title
        self.before = before
        self.after = after
    }

    public var words: String {
        [before, title, after].filter { !$0.isEmpty }.joined(separator: " ")
    }

    public var shortBefore: String {
        before == "on" ? "" : before.hasSuffix(" on") ? String(before.dropLast(3)) : before
    }

    public var shortWords: String {
        let words = [shortBefore, after].filter { !$0.isEmpty }.joined(separator: " ")
        return words.hasPrefix("· ") ? String(words.dropFirst(2)) : words
    }
}

public struct CaptureRow: Codable, Sendable, Equatable, Identifiable {
    public let kind: CaptureKind
    public let label: String
    public let icon: String
    public var words: String?
    public var blocked: Bool?
    public var worktree: String?
    public var board: String?
    public var boards: [CaptureBoard]?

    public var id: CaptureKind { kind }

    public init(kind: CaptureKind, label: String, icon: String, words: String? = nil, blocked: Bool? = nil, worktree: String? = nil, board: String? = nil, boards: [CaptureBoard]? = nil) {
        self.kind = kind
        self.label = label
        self.icon = icon
        self.words = words
        self.blocked = blocked
        self.worktree = worktree
        self.board = board
        self.boards = boards
    }

    public static let unasked = [
        CaptureRow(kind: .task, label: "Add to backlog", icon: "checklist"),
        CaptureRow(kind: .session, label: "Start agent", icon: "play.fill"),
    ]

    var remembered: CaptureRow {
        var row = self
        row.words = nil
        row.blocked = nil
        row.worktree = nil
        row.boards = boards?.map { CaptureBoard(id: $0.id, title: $0.title) }
        return row
    }
}

public struct CaptureLook: Decodable, Sendable, Equatable {
    public let rows: [CaptureRow]
    public let silent: [CaptureKind]

    public init(rows: [CaptureRow], silent: [CaptureKind] = []) {
        self.rows = rows
        self.silent = silent
    }

    private struct Known<Value: Decodable>: Decodable {
        let value: Value?

        init(from decoder: any Decoder) throws {
            value = try? Value(from: decoder)
        }
    }

    private enum CodingKeys: String, CodingKey {
        case rows, silent
    }

    public init(from decoder: any Decoder) throws {
        let fields = try decoder.container(keyedBy: CodingKeys.self)
        rows = try fields.decode([Known<CaptureRow>].self, forKey: .rows).compactMap(\.value)
        silent = try fields.decodeIfPresent([Known<CaptureKind>].self, forKey: .silent)?.compactMap(\.value) ?? []
    }
}

public enum CaptureText {
    public static let titleLimit = 200

    public static func trimmed(_ text: String) -> String {
        text.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    public static func joined(_ begun: String, _ text: String) -> String {
        trimmed(begun).isEmpty ? text : begun + "\n\n" + text
    }

    public static func title(_ text: String) -> String {
        let first = trimmed(text).unicodeScalars.prefix { $0 != "\n" }
        var title = "", scalars = 0
        for character in trimmed(String(String.UnicodeScalarView(first))) {
            scalars += character.unicodeScalars.count
            guard scalars <= titleLimit else { break }
            title.append(character)
        }
        return title
    }
}

public struct CaptureOpen: Codable, Sendable, Equatable {
    public let kind: CaptureKind
    public let id: String
    public let place: Bool
    public let label: String

    public init(kind: CaptureKind, id: String, place: Bool = false, label: String = "Open") {
        self.kind = kind
        self.id = id
        self.place = place
        self.label = label
    }
}

public struct CaptureTrouble: Codable, Sendable, Equatable {
    public let text: String
    public let short: String
    public let open: CaptureOpen?

    public init(text: String, short: String, open: CaptureOpen? = nil) {
        self.text = text
        self.short = short
        self.open = open
    }

    public static let unsent = CaptureTrouble(text: "Not sent", short: "Not sent")

    public static func refused(_ thought: CaptureThought, _ said: String) -> CaptureTrouble {
        if said.contains("unknown command") { return refused(thought.kind.plugin + " is off") }
        return refused(said.contains("not available remotely") ? off(thought.kind.plugin) : said)
    }

    public static func off(_ plugin: String) -> String {
        plugin + " is off or not running"
    }

    static func refused(_ reason: String) -> CaptureTrouble {
        CaptureTrouble(text: "Not sent: " + reason, short: "Not sent: " + reason)
    }

    public static func unknown(_ thought: CaptureThought) -> CaptureTrouble {
        let silent = "\(thought.kind.plugin) did not answer"
        let open = switch thought.kind {
        case .card: CaptureOpen(kind: .card, id: thought.board ?? "", place: true, label: "Open " + (thought.boardTitle ?? "board"))
        case .task: CaptureOpen(kind: .task, id: "", place: true, label: "Open Backlog")
        case .session: CaptureOpen(kind: .session, id: thought.session, label: "Open session")
        }
        return CaptureTrouble(text: "\(silent). \(thought.kind.mayBeThere)", short: silent, open: open)
    }
}

public struct CaptureThought: Codable, Sendable, Equatable, Identifiable {
    public let id: String
    public let text: String
    public let kind: CaptureKind
    public var board: String?
    public var boardTitle: String?
    public var worktree: String?
    public var attempted = false

    public init(id: String = UUID().uuidString, text: String, kind: CaptureKind, board: String? = nil, boardTitle: String? = nil, worktree: String? = nil) {
        self.id = id
        self.text = text
        self.kind = kind
        self.board = board
        self.boardTitle = boardTitle
        self.worktree = worktree
    }

    public var title: String { CaptureText.title(text) }

    public var session: String {
        "agt_" + id.lowercased().filter(\.isHexDigit).prefix(16)
    }

    public var command: String {
        switch kind {
        case .card: "factory.idea"
        case .task: "backlog.add"
        case .session: "agents.new"
        }
    }

    public var args: [String: JSONValue] {
        let text = CaptureText.trimmed(text)
        switch kind {
        case .card:
            var args: [String: JSONValue] = ["text": .string(text), "talk": .bool(false)]
            args["board"] = board.map(JSONValue.string)
            return args
        case .task:
            return ["title": .string(title), "description": .string(text)]
        case .session:
            var args: [String: JSONValue] = ["prompt": .string(text), "background": .bool(true)]
            args["worktree"] = worktree.map(JSONValue.string)
            return args
        }
    }
}

public struct CaptureSent: Sendable, Equatable, Identifiable {
    public let id: String
    public let kind: CaptureKind
    public let title: String
    public let number: Int?
    public let open: CaptureOpen?

    public var line: String {
        (number.map { "#\($0) " } ?? "") + title
    }

    public init(_ thought: CaptureThought, reply: JSONValue) {
        id = thought.id
        kind = thought.kind
        title = thought.title
        switch thought.kind {
        case .card:
            number = reply["number"]?.numberValue.map { Int($0) }
            open = reply["id"]?.stringValue.map { CaptureOpen(kind: .card, id: $0) }
        case .task:
            number = reply["id"]?.numberValue.map { Int($0) }
            open = number.map { CaptureOpen(kind: .task, id: String($0)) }
        case .session:
            number = nil
            open = reply["session"]?.stringValue.map { CaptureOpen(kind: .session, id: $0) }
        }
    }
}

public enum CaptureOutcome: Sendable, Equatable {
    case sent(JSONValue)
    case refused(String)
    case unknown
}

public struct CaptureHeld: Codable, Sendable, Equatable, Identifiable {
    public let id: String
    public let text: String
    public var kind: CaptureKind?
    public var board: String?
    public var trouble: CaptureTrouble?

    public init(id: String = UUID().uuidString, text: String, kind: CaptureKind? = nil, board: String? = nil, trouble: CaptureTrouble? = nil) {
        self.id = id
        self.text = text
        self.kind = kind
        self.board = board
        self.trouble = trouble
    }

    public init(_ thought: CaptureThought, _ trouble: CaptureTrouble) {
        self.init(id: thought.id, text: thought.text, kind: thought.kind, board: thought.board, trouble: trouble)
    }
}

public struct CaptureDraft: Codable, Sendable, Equatable {
    public var text = ""
    public var picked: CaptureKind?
    public var board: String?
    public var trouble: CaptureTrouble?
    public var queue: [CaptureThought] = []
    public var held: [CaptureHeld] = []
    public var rows: [CaptureRow]?
    /// The requests whose text is back here while the queue still has their rows. A stop between the two steps does not return a text twice.
    public var returned: [String]?

    public init() {}
}

public enum CaptureAsk {
    public static let look = "capture.look"
    public static let propose = "capture.propose"

    public static func args(_ text: String, _ kinds: [CaptureKind]) -> JSONValue {
        .object(["text": .string(text), "kinds": .array(kinds.map { .string($0.rawValue) })])
    }

    public static func kind(_ reply: JSONValue) -> CaptureKind? {
        reply["kind"]?.stringValue.flatMap(CaptureKind.init)
    }
}

public struct CaptureDraftStore {
    private static let prefix = "captureDraft."

    private let defaults: UserDefaults
    private let key: String

    public init(defaults: UserDefaults, workspace: String) {
        self.defaults = defaults
        key = Self.prefix + workspace
    }

    public func load() -> CaptureDraft {
        defaults.data(forKey: key).flatMap { try? JSONDecoder().decode(CaptureDraft.self, from: $0) } ?? CaptureDraft()
    }

    public func save(_ draft: CaptureDraft) {
        guard let data = try? JSONEncoder().encode(draft) else { return }
        defaults.set(data, forKey: key)
    }

    /// Waits until the system has what was saved, so a stop of the app does not lose it.
    public func settle() {
        defaults.synchronize()
    }

    public func remove() {
        defaults.removeObject(forKey: key)
    }

    public static func remove(from defaults: UserDefaults, where gone: (String) -> Bool) {
        for key in defaults.dictionaryRepresentation().keys where key.hasPrefix(prefix) && gone(String(key.dropFirst(prefix.count))) {
            defaults.removeObject(forKey: key)
        }
    }
}

public enum CaptureLine: Sendable, Equatable, Identifiable {
    case held(CaptureHeld)
    case sending(CaptureThought)
    case sent(CaptureSent)

    public var id: String {
        switch self {
        case .held(let held): held.id
        case .sending(let thought): thought.id
        case .sent(let sent): sent.id
        }
    }
}

@MainActor
@Observable
public final class CaptureModel {
    public private(set) var draft: CaptureDraft {
        didSet { if draft != oldValue { save(draft) } }
    }
    public private(set) var rows: [CaptureRow]
    public private(set) var sent: [CaptureSent] = []
    public private(set) var proposal: CaptureKind?
    public private(set) var isOpen = false
    public var occupied = false
    public var offline = false {
        didSet {
            guard offline != oldValue else { return }
            if offline, draft.picked == .card { draft.picked = nil }
            ask()
        }
    }

    @ObservationIgnored private let save: @MainActor (CaptureDraft) -> Void
    @ObservationIgnored private let propose: @MainActor (String, [CaptureKind]) async -> CaptureKind?
    @ObservationIgnored private let look: @MainActor (String?) async -> CaptureLook?
    @ObservationIgnored private let worktree: @MainActor () -> String?
    @ObservationIgnored private let deliver: (@MainActor (CaptureThought) async -> CaptureOutcome)?
    @ObservationIgnored private var answered: Set<CaptureKind> = []
    @ObservationIgnored private var asking = false
    @ObservationIgnored private var unasked = false
    @ObservationIgnored private var looking = false
    @ObservationIgnored private var draining = false
    @ObservationIgnored private var opening = 0

    public init(
        draft: CaptureDraft = CaptureDraft(),
        save: @escaping @MainActor (CaptureDraft) -> Void = { _ in },
        propose: @escaping @MainActor (String, [CaptureKind]) async -> CaptureKind? = { _, _ in nil },
        look: @escaping @MainActor (String?) async -> CaptureLook? = { _ in nil },
        worktree: @escaping @MainActor () -> String? = { nil },
        deliver: (@MainActor (CaptureThought) async -> CaptureOutcome)? = nil
    ) {
        var restored = draft
        restored.queue = []
        if CaptureText.trimmed(restored.text).isEmpty { restored.picked = nil }
        self.draft = restored
        self.save = save
        self.propose = propose
        self.look = look
        self.worktree = worktree
        self.deliver = deliver
        rows = draft.rows ?? CaptureRow.unasked
        for thought in draft.queue {
            giveBack(CaptureHeld(thought, thought.attempted ? .unknown(thought) : .unsent))
        }
    }

    public var text: String {
        get { draft.text }
        set {
            guard newValue != draft.text else { return }
            draft.text = newValue
            if isBlank { clearField() }
            ask()
        }
    }

    public var isBlank: Bool {
        CaptureText.trimmed(draft.text).isEmpty
    }

    public var pickable: [CaptureKind] {
        rows.filter { $0.blocked != true && !(offline && $0.kind == .card) }.map(\.kind)
    }

    public var kind: CaptureKind? {
        let kinds = pickable
        if let picked = draft.picked, kinds.contains(picked) { return picked }
        if offline { return kinds.contains(.task) ? .task : kinds.first }
        if let proposal, kinds.contains(proposal) { return proposal }
        return kinds.first
    }

    public var next: CaptureKind? {
        step(1).flatMap { $0 == kind ? nil : $0 }
    }

    public var ready: Bool {
        !isBlank && kind != nil
    }

    public var board: CaptureBoard? {
        guard let row = rows.first(where: { $0.kind == .card }), let boards = row.boards else { return nil }
        return boards.first { $0.id == draft.board } ?? boards.first { $0.id == row.board } ?? boards.first
    }

    public var lines: [CaptureLine] {
        draft.held.reversed().map(CaptureLine.held) + draft.queue.reversed().map(CaptureLine.sending) + sent.map(CaptureLine.sent)
    }

    public func opened(picking kind: CaptureKind? = nil) {
        guard !isOpen else { return }
        isOpen = true
        opening += 1
        answered = []
        rows = draft.rows ?? CaptureRow.unasked
        if isBlank, draft.picked == nil { draft.picked = kind }
        ask()
    }

    public func closed() {
        isOpen = false
        sent = []
        if isBlank { draft.picked = nil }
    }

    public func clear(_ text: String) {
        guard draft.text == text else { return }
        self.text = ""
        if !isOpen { draft.picked = nil }
    }

    public func refresh() async {
        guard !looking else { return }
        looking = true
        defer { looking = false }
        let asked = opening
        guard let answer = await look(draft.board), asked == opening else { return }
        apply(answer)
    }

    private func apply(_ answer: CaptureLook) {
        rows = CaptureKind.allCases.compactMap { kind in
            let row = answer.rows.first { $0.kind == kind }
            guard answer.silent.contains(kind) else {
                answered.insert(kind)
                return row
            }
            return answered.contains(kind) ? rows.first { $0.kind == kind } ?? row : row
        }
        draft.rows = rows.map(\.remembered)
        if let picked = draft.picked, !rows.contains(where: { $0.kind == picked && $0.blocked != true }) { draft.picked = nil }
        ask()
    }

    public func pick(_ kind: CaptureKind) {
        guard pickable.contains(kind) else { return }
        draft.picked = kind
    }

    public func move(_ delta: Int) {
        if let kind = step(delta) { draft.picked = kind }
    }

    private func step(_ delta: Int) -> CaptureKind? {
        let kinds = pickable
        guard let kind, let at = kinds.firstIndex(of: kind) else { return kinds.first }
        return kinds[(at + delta + kinds.count) % kinds.count]
    }

    public func choose(board: String) {
        draft.board = board
        pick(.card)
    }

    @discardableResult
    public func submit() -> CaptureThought? {
        guard ready, let kind, let row = rows.first(where: { $0.kind == kind }) else { return nil }
        let board = kind == .card ? board : nil
        let thought = CaptureThought(text: draft.text, kind: kind, board: kind == .card ? board?.id ?? row.board : nil, boardTitle: board?.title, worktree: kind == .session ? row.worktree ?? worktree() : nil)
        var next = draft
        next.text = ""
        next.picked = nil
        next.trouble = nil
        if deliver != nil { next.queue.append(thought) }
        draft = next
        proposal = nil
        drain()
        return thought
    }

    private func drain() {
        guard let deliver, !draining, !draft.queue.isEmpty else { return }
        draining = true
        Task {
            while !draft.queue.isEmpty {
                draft.queue[0].attempted = true
                let thought = draft.queue[0]
                let outcome = await deliver(thought)
                draft.queue.removeAll { $0.id == thought.id }
                settle(thought, outcome)
            }
            draining = false
            if isOpen { await refresh() }
        }
    }

    public func settle(_ thought: CaptureThought, _ outcome: CaptureOutcome) {
        switch outcome {
        case .sent(let reply):
            if isOpen { sent.insert(CaptureSent(thought, reply: reply), at: 0) }
        case .refused(let reason): giveBack(CaptureHeld(thought, .refused(thought, reason)))
        case .unknown: giveBack(CaptureHeld(thought, .unknown(thought)))
        }
    }

    public func giveBack(_ held: CaptureHeld) {
        if isBlank, !occupied { return load(held) }
        draft.held.append(held)
    }

    public func putBack(_ id: String) {
        guard let held = draft.held.first(where: { $0.id == id }) else { return }
        let begun = isBlank ? nil : CaptureHeld(text: draft.text, kind: draft.picked, board: draft.board, trouble: draft.trouble)
        draft.held.removeAll { $0.id == id }
        if let begun { draft.held.append(begun) }
        load(held)
    }

    private func load(_ held: CaptureHeld) {
        var next = draft
        next.text = held.text
        next.picked = held.kind
        next.board = held.board ?? next.board
        next.trouble = held.trouble
        draft = next
        ask()
    }

    private func clearField() {
        draft.trouble = nil
        proposal = nil
    }

    private func ask() {
        guard isOpen, !offline, draft.picked == nil, !isBlank else { return }
        guard !asking else {
            unasked = true
            return
        }
        asking = true
        Task {
            repeat {
                unasked = false
                let text = draft.text
                let kind = await propose(text, pickable)
                if text == draft.text, let kind { proposal = kind }
            } while unasked && draft.picked == nil && !isBlank
            asking = false
        }
    }
}
