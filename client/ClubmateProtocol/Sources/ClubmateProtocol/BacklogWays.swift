import Foundation

public struct BacklogState: Sendable, Equatable, Decodable {
    public let place: String
    public let text: String
    public let tone: String?

    public init(place: String, text: String = "", tone: String? = nil) {
        self.place = place
        self.text = text
        self.tone = tone
    }

    private enum CodingKeys: String, CodingKey {
        case place, text, tone
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            place: try c.decode(String.self, forKey: .place),
            text: try c.decodeIfPresent(String.self, forKey: .text) ?? "",
            tone: try c.decodeIfPresent(String.self, forKey: .tone)
        )
    }
}

public struct BacklogMark: Sendable, Equatable, Decodable {
    public static let board = "board"
    public static let discuss = "discuss"

    public let word: String
    public let needsYou: Bool

    public init(word: String, needsYou: Bool = false) {
        self.word = word
        self.needsYou = needsYou
    }

    private enum CodingKeys: String, CodingKey {
        case word, needsYou
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(word: try c.decode(String.self, forKey: .word), needsYou: try c.decodeIfPresent(Bool.self, forKey: .needsYou) ?? false)
    }
}

public struct BacklogBoard: Sendable, Equatable, Identifiable, Decodable {
    public let id: String
    public let title: String
    public let firstStep: String?

    public init(id: String, title: String, firstStep: String? = nil) {
        self.id = id
        self.title = title
        self.firstStep = firstStep
    }
}

public struct BacklogSend: Sendable, Equatable, Decodable {
    public let boards: [BacklogBoard]
    public let includes: String
    public let text: String
    public let cut: Bool

    public init(boards: [BacklogBoard], includes: String = "", text: String = "", cut: Bool = false) {
        self.boards = boards
        self.includes = includes
        self.text = text
        self.cut = cut
    }

    private enum CodingKeys: String, CodingKey {
        case boards, includes, text, cut
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            boards: try c.decodeIfPresent([BacklogBoard].self, forKey: .boards) ?? [],
            includes: try c.decodeIfPresent(String.self, forKey: .includes) ?? "",
            text: try c.decodeIfPresent(String.self, forKey: .text) ?? "",
            cut: try c.decodeIfPresent(Bool.self, forKey: .cut) ?? false
        )
    }
}

public struct BacklogConfirm: Sendable, Equatable, Decodable {
    public let title: String
    public let message: String
    public let detail: String
    public let button: String
    public let reason: Bool
    public let danger: Bool

    public init(title: String, message: String = "", detail: String = "", button: String, reason: Bool = false, danger: Bool = false) {
        self.title = title
        self.message = message
        self.detail = detail
        self.button = button
        self.reason = reason
        self.danger = danger
    }

    private enum CodingKeys: String, CodingKey {
        case title, message, detail, button, reason, danger
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            title: try c.decode(String.self, forKey: .title),
            message: try c.decodeIfPresent(String.self, forKey: .message) ?? "",
            detail: try c.decodeIfPresent(String.self, forKey: .detail) ?? "",
            button: try c.decode(String.self, forKey: .button),
            reason: try c.decodeIfPresent(Bool.self, forKey: .reason) ?? false,
            danger: try c.decodeIfPresent(Bool.self, forKey: .danger) ?? false
        )
    }

    public var words: String {
        [message, detail].filter { !$0.isEmpty }.joined(separator: "\n")
    }
}

public struct BacklogWay: Sendable, Equatable, Identifiable, Decodable {
    public enum Kind: String, Sendable, Decodable {
        case start, discuss, send, keep, release, done, delete
        case openDiscussion = "open-discussion"
        case endDiscussion = "end-discussion"
        case workHere = "work-here"
        case openCard = "open-card"
        case returnToBacklog = "return"
        case openSession = "open-session"
        case takeBack = "take-back"
        case wontDo = "wont-do"

        public var leaves: Bool {
            [.keep, .release, .endDiscussion, .returnToBacklog, .takeBack].contains(self)
        }

        public var opens: Bool {
            [.openDiscussion, .openCard, .openSession].contains(self)
        }

        public var picks: Bool {
            self == .start || self == .discuss || self == .send
        }
    }

    public let kind: Kind
    public let label: String
    public let icon: String?
    public let brief: String?
    public let primary: Bool
    public let session: String?
    public let card: String?
    public let send: BacklogSend?
    public let confirm: BacklogConfirm?

    public var id: Kind { kind }

    public init(kind: Kind, label: String, icon: String? = nil, brief: String? = nil, primary: Bool = false, session: String? = nil, card: String? = nil, send: BacklogSend? = nil, confirm: BacklogConfirm? = nil) {
        self.kind = kind
        self.label = label
        self.icon = icon
        self.brief = brief
        self.primary = primary
        self.session = session
        self.card = card
        self.send = send
        self.confirm = confirm
    }

    private enum CodingKeys: String, CodingKey {
        case kind = "id"
        case label, icon, brief, primary, session, card, send, confirm
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            kind: try c.decode(Kind.self, forKey: .kind),
            label: try c.decode(String.self, forKey: .label),
            icon: try c.decodeIfPresent(String.self, forKey: .icon),
            brief: try c.decodeIfPresent(String.self, forKey: .brief),
            primary: try c.decodeIfPresent(Bool.self, forKey: .primary) ?? false,
            session: try c.decodeIfPresent(String.self, forKey: .session),
            card: try c.decodeIfPresent(String.self, forKey: .card),
            send: try c.decodeIfPresent(BacklogSend.self, forKey: .send),
            confirm: try c.decodeIfPresent(BacklogConfirm.self, forKey: .confirm)
        )
    }

    public static func known(_ rows: [JSONValue]?) -> [BacklogWay] {
        (rows ?? []).compactMap { try? $0.decode(BacklogWay.self) }
    }

    public var plainLabel: String {
        label.hasSuffix("…") ? String(label.dropLast()) : label
    }
}

public struct SessionDiscussion: Sendable, Hashable, Codable {
    public let task: Int
    public let title: String
    public let updated: String?
    private let rows: [JSONValue]?

    public init(task: Int, title: String = "", updated: String? = nil, ways: [JSONValue]? = nil) {
        self.task = task
        self.title = title
        self.updated = updated
        rows = ways
    }

    private enum CodingKeys: String, CodingKey {
        case task, title, updated
        case rows = "ways"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            task: try c.decode(Int.self, forKey: .task),
            title: try c.decodeIfPresent(String.self, forKey: .title) ?? "",
            updated: try c.decodeIfPresent(String.self, forKey: .updated).flatMap { $0.isEmpty ? nil : $0 },
            ways: try? c.decodeIfPresent([JSONValue].self, forKey: .rows)
        )
    }

    public var ways: [BacklogWay] {
        BacklogWay.known(rows).filter { [.workHere, .send, .keep].contains($0.kind) }
    }
}
