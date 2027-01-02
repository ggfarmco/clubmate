import ClubmateProtocol

public enum SlotOpen: Equatable, Sendable {
    case session(String, entry: String?)
    case askDoc(session: String, request: String)
    case compose(session: String)
    case run(String)
    case inbox
    case section(String, page: String?)
    case page(String, replace: Bool)

    public init?(_ reply: JSONValue) {
        guard let open = reply["open"] else { return nil }
        func text(_ key: String) -> String? { open[key]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
        if let session = text("session") {
            if let request = open["askDoc"]?["request"]?.stringValue, !request.isEmpty {
                self = .askDoc(session: session, request: request)
            } else if open["compose"]?.boolValue == true {
                self = .compose(session: session)
            } else {
                self = .session(session, entry: text("entry"))
            }
        } else if let run = text("run") {
            self = .run(run)
        } else if open["inbox"]?.boolValue == true {
            self = .inbox
        } else if let section = text("section") {
            self = .section(section, page: text("page"))
        } else if let page = text("page") {
            self = .page(page, replace: open["replace"]?.boolValue == true)
        } else {
            return nil
        }
    }

    public var destination: Destination? {
        switch self {
        case .session(let id, _), .compose(let id): .session(id)
        case .askDoc(let session, let request): .askDoc(session: session, request: request)
        case .run(let id): .run(id)
        case .inbox: .inbox
        case .section(let id, let page): PhoneSections.page(id, page)
        // Only the decisions of a workspace open by this name.
        case .page(let page, _): page == "decide" ? .decide : nil
        }
    }
}

public enum TimesEntry {
    public static let section = "agents.times"
    public static let page = "times"

    public static func destination(session: String?) -> Destination {
        .section(id: section, item: session.map { page + ":" + $0 } ?? page)
    }
}
