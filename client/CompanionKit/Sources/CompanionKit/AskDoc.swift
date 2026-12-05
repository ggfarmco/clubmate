import Foundation

import ClubmateProtocol

public enum AskDocCommand {
    public static let read = "agents.ask-doc"
    public static let event = "agents.ask-doc-event"
}

public struct AskDocEntry: Decodable, Sendable, Equatable {
    public struct Card: Decodable, Sendable, Equatable {
        public var head = ""
        public var title = ""
        public var line = ""
        public var bars: [AskBarMark] = []
        public var count = ""
        public var open = ""
        public var key = ""

        public init(head: String = "", title: String = "", line: String = "", bars: [AskBarMark] = [], count: String = "", open: String = "", key: String = "") {
            self.head = head
            self.title = title
            self.line = line
            self.bars = bars
            self.count = count
            self.open = open
            self.key = key
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            head = try c.decodeIfPresent(String.self, forKey: .head) ?? ""
            title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
            line = try c.decodeIfPresent(String.self, forKey: .line) ?? ""
            bars = try c.decodeIfPresent([AskBarMark].self, forKey: .bars) ?? []
            count = try c.decodeIfPresent(String.self, forKey: .count) ?? ""
            open = try c.decodeIfPresent(String.self, forKey: .open) ?? ""
            key = try c.decodeIfPresent(String.self, forKey: .key) ?? ""
        }

        enum CodingKeys: String, CodingKey {
            case head, title, line, bars, count, open, key
        }
    }

    public struct Row: Decodable, Sendable, Equatable, Identifiable {
        public var number: Int
        public var header: String
        public var prefix: String?
        public var text: String
        public var note: String?

        public var id: Int { number }

        public init(number: Int, header: String, prefix: String? = nil, text: String, note: String? = nil) {
            self.number = number
            self.header = header
            self.prefix = prefix
            self.text = text
            self.note = note
        }
    }

    public struct Record: Decodable, Sendable, Equatable {
        public var state = ""
        public var head = ""
        public var rows: [Row] = []
        public var comments: String?
        public var docNote: String?
        public var reason: String?
        public var sent: String?
        public var prompt: String?
        public var promptLink = ""
        public var open = ""
        public var key = ""
        public var holdUntil: Date?
        public var holdMs = 0
        public var holdLine: String?
        public var actions: [AskAction] = []

        public var dismissed: Bool { state == "dismissed" }
        public var held: Bool { state == "held" && holdUntil != nil }

        public var splitsHead: Bool { ["held", "rejected", "dismissed"].contains(state) }

        public var subhead: String? {
            guard splitsHead else { return nil }
            return head.components(separatedBy: " · ").dropFirst().joined(separator: " · ").nonEmpty
        }

        public func headline(now: Date) -> String {
            guard held, let holdUntil, let holdLine else {
                return splitsHead ? head.components(separatedBy: " · ")[0] : head
            }
            return AskHold.word(holdLine, until: holdUntil, now: now)
        }

        public init(state: String = "", head: String = "", rows: [Row] = [], comments: String? = nil, docNote: String? = nil, reason: String? = nil, sent: String? = nil, prompt: String? = nil, promptLink: String = "", open: String = "", key: String = "") {
            self.state = state
            self.head = head
            self.rows = rows
            self.comments = comments
            self.docNote = docNote
            self.reason = reason
            self.sent = sent
            self.prompt = prompt
            self.promptLink = promptLink
            self.open = open
            self.key = key
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
            head = try c.decodeIfPresent(String.self, forKey: .head) ?? ""
            rows = try c.decodeIfPresent([Row].self, forKey: .rows) ?? []
            comments = try c.decodeIfPresent(String.self, forKey: .comments)?.nonEmpty
            docNote = try c.decodeIfPresent(String.self, forKey: .docNote)?.nonEmpty
            reason = try c.decodeIfPresent(String.self, forKey: .reason)?.nonEmpty
            sent = try c.decodeIfPresent(String.self, forKey: .sent)?.nonEmpty
            prompt = try c.decodeIfPresent(String.self, forKey: .prompt)?.nonEmpty
            promptLink = try c.decodeIfPresent(String.self, forKey: .promptLink) ?? ""
            open = try c.decodeIfPresent(String.self, forKey: .open) ?? ""
            key = try c.decodeIfPresent(String.self, forKey: .key) ?? ""
            holdUntil = (try? c.decodeIfPresent(String.self, forKey: .holdUntil)).flatMap { $0 }.flatMap(Date.parseRFC3339)
            holdMs = (try? c.decodeIfPresent(Int.self, forKey: .holdMs)).flatMap { $0 } ?? 0
            holdLine = (try? c.decodeIfPresent(String.self, forKey: .holdLine)).flatMap { $0 }?.nonEmpty
            actions = AskAction.list(c, .actions)
        }

        enum CodingKeys: String, CodingKey {
            case state, head, rows, comments, docNote, reason, sent, prompt, promptLink, open, key, holdUntil, holdMs, holdLine, actions
        }
    }

    public var request: String
    public var card: Card?
    public var record: Record?

    public init(request: String, card: Card? = nil, record: Record? = nil) {
        self.request = request
        self.card = card
        self.record = record
    }
}

public struct AskAction: Decodable, Sendable, Equatable, Identifiable {
    public var op: String
    public var label: String
    public var key: String?

    public var id: String { op }

    public init(op: String, label: String, key: String? = nil) {
        self.op = op
        self.label = label
        self.key = key
    }

    static func list<K: CodingKey>(_ c: KeyedDecodingContainer<K>, _ key: K) -> [AskAction] {
        let raw = (try? c.decodeIfPresent([JSONValue].self, forKey: key)).flatMap { $0 } ?? []
        return raw.compactMap { try? $0.decode(AskAction.self) }.filter { !$0.op.isEmpty && !$0.label.isEmpty }
    }
}

public enum AskHold {
    public static func seconds(until: Date, now: Date) -> Int {
        max(0, Int(until.timeIntervalSince(now).rounded(.up)))
    }

    public static func word(_ format: String, until: Date, now: Date) -> String {
        format.replacingOccurrences(of: "%d", with: String(seconds(until: until, now: now)))
    }

    public static func left(until: Date, ms: Int, now: Date) -> Double {
        guard ms > 0 else { return 0 }
        return min(1, max(0, until.timeIntervalSince(now) * 1000 / Double(ms)))
    }
}

public struct AskDock: Decodable, Sendable, Equatable {
    public enum Kind: String, FallbackEnum {
        case held
        case sent
        case reason
        case other

        public static let fallback = Self.other
    }

    public struct Next: Decodable, Sendable, Equatable {
        public var session: String
        public var label: String
        public var key: String?
        public var line: String?
    }

    public var kind: Kind
    public var request: String
    public var title: String
    public var line: String?
    public var short: String?
    public var holdUntil: Date?
    public var holdMs: Int
    public var next: Next?
    public var actions: [AskAction]
    public var close: Bool

    enum CodingKeys: String, CodingKey {
        case kind, request, title, line, short, holdUntil, holdMs, next, actions, close
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = (try? c.decodeIfPresent(Kind.self, forKey: .kind)).flatMap { $0 } ?? .other
        request = try c.decode(String.self, forKey: .request)
        title = (try? c.decodeIfPresent(String.self, forKey: .title)).flatMap { $0 } ?? ""
        line = (try? c.decodeIfPresent(String.self, forKey: .line)).flatMap { $0 }?.nonEmpty
        short = (try? c.decodeIfPresent(String.self, forKey: .short)).flatMap { $0 }?.nonEmpty
        holdUntil = (try? c.decodeIfPresent(String.self, forKey: .holdUntil)).flatMap { $0 }.flatMap(Date.parseRFC3339)
        holdMs = (try? c.decodeIfPresent(Int.self, forKey: .holdMs)).flatMap { $0 } ?? 0
        next = (try? c.decodeIfPresent(Next.self, forKey: .next)).flatMap { $0 }.flatMap { $0.session.isEmpty ? nil : $0 }
        actions = AskAction.list(c, .actions)
        close = (try? c.decodeIfPresent(Bool.self, forKey: .close)).flatMap { $0 } ?? false
    }

    public func headline(now: Date, narrow: Bool = false) -> String {
        let words = narrow ? short ?? title : title
        guard kind == .held, let holdUntil else { return words }
        return AskHold.word(words, until: holdUntil, now: now)
    }

    public func left(now: Date) -> Double {
        holdUntil.map { AskHold.left(until: $0, ms: holdMs, now: now) } ?? 0
    }
}

public struct AskComposer: Decodable, Sendable, Equatable {
    public var request: String
    public var chip: String?
    public var send: String?
    public var caption: String?

    enum CodingKeys: String, CodingKey {
        case request, chip, send, caption
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        request = try c.decode(String.self, forKey: .request)
        chip = (try? c.decodeIfPresent(String.self, forKey: .chip)).flatMap { $0 }?.nonEmpty
        send = (try? c.decodeIfPresent(String.self, forKey: .send)).flatMap { $0 }?.nonEmpty
        caption = (try? c.decodeIfPresent(String.self, forKey: .caption)).flatMap { $0 }?.nonEmpty
    }
}

public struct AskDraft: Decodable, Sendable, Equatable {
    public var request: String
    public var text: String
    public var id: String
}

public struct AskNotice: Decodable, Sendable, Equatable {
    public var id: String
    public var text: String
}

public struct AskOnce: Sendable, Equatable {
    private var seen: Set<String> = []

    public init() {}

    public mutating func take(_ id: String) -> Bool {
        guard !id.isEmpty else { return false }
        return seen.insert(id).inserted
    }
}

public enum AskBarMark: String, FallbackEnum {
    case answered
    case skipped
    case open

    public static let fallback = Self.open
}

public struct AskBar: Decodable, Sendable, Equatable {
    public var request: String
    public var title: String
    public var line: String
    public var open: String
    public var key: String

    public init(request: String, title: String, line: String, open: String = "", key: String = "") {
        self.request = request
        self.title = title
        self.line = line
        self.open = open
        self.key = key
    }
}

public struct AskFooter: Decodable, Sendable, Equatable {
    public struct Step: Decodable, Sendable, Equatable {
        public var label: String
        public var short: String?
        public var target: String
    }

    public struct SendButton: Decodable, Sendable, Equatable {
        public var label: String
        public var ready: Bool
        public var a11y: String
    }

    public struct NextSession: Decodable, Sendable, Equatable {
        public var label: String
        public var session: String
    }

    public struct Sent: Decodable, Sendable, Equatable {
        public var line: String
        public var short: String?
        public var nextLabel: String
        public var next: NextSession?
        public var none: String
        public var back: String
    }

    public var bars: [AskBarMark] = []
    public var count = ""
    public var comments: String?
    public var next: Step?
    public var left: String?
    public var leftUrgent: String?
    public var moved: String?
    public var skip: String?
    public var send: SendButton?
    public var all: String?
    public var skipped: String?
    public var sent: Sent?
    public var short: String?

    enum CodingKeys: String, CodingKey {
        case bars, count, comments, next, left, leftUrgent, moved, skip, send, all, skipped, sent, short
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        bars = try c.decodeIfPresent([AskBarMark].self, forKey: .bars) ?? []
        count = try c.decodeIfPresent(String.self, forKey: .count) ?? ""
        comments = try c.decodeIfPresent(String.self, forKey: .comments)?.nonEmpty
        next = try c.decodeIfPresent(Step.self, forKey: .next)
        left = try c.decodeIfPresent(String.self, forKey: .left)?.nonEmpty
        leftUrgent = try c.decodeIfPresent(String.self, forKey: .leftUrgent)?.nonEmpty
        moved = try c.decodeIfPresent(String.self, forKey: .moved)?.nonEmpty
        skip = try c.decodeIfPresent(String.self, forKey: .skip)?.nonEmpty
        send = try c.decodeIfPresent(SendButton.self, forKey: .send)
        all = try c.decodeIfPresent(String.self, forKey: .all)?.nonEmpty
        skipped = try c.decodeIfPresent(String.self, forKey: .skipped)?.nonEmpty
        sent = try c.decodeIfPresent(Sent.self, forKey: .sent)
        short = (try? c.decodeIfPresent(String.self, forKey: .short)).flatMap { $0 }?.nonEmpty
    }

    public var head: String {
        [count, comments].compactMap { $0 }.joined(separator: " · ")
    }

    public func second(urgent: Bool) -> String? {
        urgent ? leftUrgent ?? left : left ?? skipped ?? all
    }

    public var canSkip: Bool {
        sent == nil && left != nil && skip != nil
    }
}

public struct AskDocState: Decodable, Sendable, Equatable {
    public struct MenuItem: Decodable, Sendable, Equatable {
        public var op: String
        public var label: String
        public var tone: String?

        public var danger: Bool { tone == "danger" }
    }

    public struct Asides: Decodable, Sendable, Equatable {
        public var count: Int
        public var label: String
        public var next: String?
    }

    public struct Reject: Decodable, Sendable, Equatable {
        public var label: String
        public var key: String?
    }

    public struct Change: Decodable, Sendable, Equatable {
        public var cancel: String
        public var cancelKey: String?

        public init(cancel: String, cancelKey: String? = nil) {
            self.cancel = cancel
            self.cancelKey = cancelKey
        }
    }

    public var request = ""
    public var rev = 0
    public var state = ""
    public var reject: Reject?
    public var change: Change?
    public var readOnly = false
    public var title = ""
    public var footer: AskFooter?
    public var menu: [MenuItem] = []
    public var asides: Asides?

    public var waiting: Bool { state == "waiting" }
    public var held: Bool { state == "held" }

    public var menuItems: [MenuItem] { readOnly ? [] : menu }
    public var firstMenuItems: [MenuItem] { menuItems.filter { $0.op == "reject" } }
    public var otherMenuItems: [MenuItem] { menuItems.filter { $0.op != "reject" } }

    public var nextAside: (label: String, session: String)? {
        guard let asides, asides.count > 0, let next = asides.next, !next.isEmpty else { return nil }
        return (asides.label, next)
    }

    enum CodingKeys: String, CodingKey {
        case request, rev, state, readOnly, title, footer, menu, asides, reject, change
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        request = try c.decodeIfPresent(String.self, forKey: .request) ?? ""
        rev = try c.decodeIfPresent(Int.self, forKey: .rev) ?? 0
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        readOnly = try c.decodeIfPresent(Bool.self, forKey: .readOnly) ?? false
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        footer = try? c.decodeIfPresent(AskFooter.self, forKey: .footer)
        menu = (try? c.decodeIfPresent([MenuItem].self, forKey: .menu)) ?? []
        asides = try? c.decodeIfPresent(Asides.self, forKey: .asides)
        reject = (try? c.decodeIfPresent(Reject.self, forKey: .reject)).flatMap { $0 }.flatMap { readOnly || $0.label.isEmpty ? nil : $0 }
        change = (try? c.decodeIfPresent(Change.self, forKey: .change)).flatMap { $0 }.flatMap { readOnly || $0.cancel.isEmpty ? nil : $0 }
    }
}

public struct AskDocPage: Sendable, Equatable {
    public let title: String
    public let path: String
    public let html: String
    public let state: AskDocState
    public let stateJSON: String

    public init(title: String, path: String, html: String, state: JSONValue) throws {
        self.title = title
        self.path = path
        self.html = html
        let data = try JSONEncoder().encode(state)
        self.state = try JSONDecoder().decode(AskDocState.self, from: data)
        stateJSON = String(decoding: data, as: UTF8.self)
    }

    public init(read: JSONValue) throws {
        guard let state = read["state"], state.objectValue != nil else { throw RemoteError.badResponse }
        try self.init(title: read["title"]?.stringValue ?? "", path: read["path"]?.stringValue ?? "", html: read["html"]?.stringValue ?? "", state: state)
    }

    public func with(state: JSONValue) throws -> AskDocPage {
        try AskDocPage(title: title, path: path, html: html, state: state)
    }
}

public struct AskDocKey: Hashable, Sendable {
    public let session: String
    public let request: String

    public init(session: String, request: String) {
        self.session = session
        self.request = request
    }
}

public enum AskEvent {
    public static func json(_ fields: [String: String], add: Bool = false) -> String {
        var object = fields.mapValues(JSONValue.string)
        if add { object["add"] = .bool(true) }
        let data = (try? JSONEncoder().encode(JSONValue.object(object))) ?? Data("{}".utf8)
        return String(decoding: data, as: UTF8.self)
    }

    public static func op(_ json: String) -> String? {
        (try? JSONDecoder().decode(JSONValue.self, from: Data(json.utf8)))?["op"]?.stringValue
    }

    public static func fields(_ json: String) -> [String: String] {
        let object = (try? JSONDecoder().decode(JSONValue.self, from: Data(json.utf8)))?.objectValue ?? [:]
        return object.compactMapValues(\.stringValue)
    }

    public static func asideAnchor(request: String, event json: String) -> AsideAnchor? {
        let f = fields(json)
        guard f["op"] == "aside" else { return nil }
        let anchor = AsideAnchor(option: f["value"]?.nonEmpty, quote: f["quote"]?.nonEmpty, askDoc: request, askQ: f["q"]?.nonEmpty, block: f["b"]?.nonEmpty)
        return anchor.askQ != nil || anchor.block != nil ? anchor : nil
    }
}

extension String {
    var nonEmpty: String? { isEmpty ? nil : self }
}

extension AgentsStore {
    public func asideAnswers(_ aside: String) -> Bool {
        guard transcripts[aside]?.asidePanel?.answer == true else { return false }
        let anchor = session(aside)?.aside?.anchor
        return anchor?.askDoc == nil || anchor?.option != nil
    }
}
