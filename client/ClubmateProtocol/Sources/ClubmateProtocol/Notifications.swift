import Foundation

public enum NotificationKind: String, Sendable, Hashable, CaseIterable, Codable {
    case needsInput = "needs-input"
    case permission
    case question
    case done
    case stuck
    case info

    public var label: String {
        switch self {
        case .needsInput: "Needs input"
        case .permission: "Permission needed"
        case .question: "Question"
        case .done: "Done"
        case .stuck: "Stuck"
        case .info: "Info"
        }
    }

    public var asks: Bool {
        self == .needsInput || self == .permission || self == .question
    }

    public var askSymbol: String {
        self == .question ? Self.needsInput.symbol : symbol
    }

    public var symbol: String {
        switch self {
        case .needsInput: "questionmark.bubble"
        case .permission: "hand.raised"
        case .question: "questionmark.circle"
        case .done: "checkmark.circle"
        case .stuck: "exclamationmark.triangle"
        case .info: "info.circle"
        }
    }
}

public enum NotificationPolicy: String, FallbackEnum {
    case all
    case needsInput = "needs-input"
    case muted

    public static let fallback = Self.all

    public init(session: String, in sessions: JSONValue) {
        self = sessions.arrayValue?.first { $0["id"]?.stringValue == session }?["notifyEffective"]?.stringValue.flatMap(Self.init(rawValue:)) ?? .all
    }

    public func allows(_ kind: NotificationKind) -> Bool {
        switch self {
        case .all: true
        case .needsInput: kind.asks
        case .muted: false
        }
    }
}

public struct NotifyOpen: Sendable, Equatable, Hashable, Codable {
    public let section: String
    public let page: String

    public init(section: String, page: String) {
        self.section = section
        self.page = page
    }

    public init?(_ payload: JSONValue?) {
        guard let section = payload?["section"]?.stringValue, !section.isEmpty,
              let page = payload?["page"]?.stringValue, !page.isEmpty else { return nil }
        self.init(section: section, page: page)
    }

    public var activity: String {
        section + ":page/" + page
    }
}

public struct NotifyPosted: Sendable, Equatable {
    public let id: String
    public let workspace: String?
    public let session: String?
    public let collapse: String?
    public let owner: String?
    public let title: String
    public let message: String
    public let kind: NotificationKind
    public let viaAgent: Bool
    public let pushed: Bool
    public let quiet: Bool
    public let always: Bool
    public let request: String?
    public let origin: String?
    public let macMessage: String?
    public let listed: Bool?
    public let open: NotifyOpen?
    public let date: Date?

    public init?(_ payload: JSONValue) {
        guard let id = payload["id"]?.stringValue, let message = payload["message"]?.stringValue else { return nil }
        let nonEmpty = { (key: String) in payload[key]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
        self.id = id
        self.message = message
        workspace = nonEmpty("workspace")
        session = nonEmpty("session")
        collapse = nonEmpty("collapse")
        owner = nonEmpty("owner")
        title = nonEmpty("title") ?? ""
        kind = nonEmpty("kind").flatMap(NotificationKind.init(rawValue:)) ?? .info
        viaAgent = payload["agent"] == .bool(true)
        pushed = payload["pushed"] == .bool(true)
        quiet = payload["quiet"] == .bool(true)
        always = payload["always"] == .bool(true)
        request = nonEmpty("request")
        origin = nonEmpty("source")
        macMessage = nonEmpty("macMessage")
        listed = payload["listed"]?.boolValue
        open = NotifyOpen(payload["open"])
        date = nonEmpty("ts").flatMap(Date.parseRFC3339)
    }
}
