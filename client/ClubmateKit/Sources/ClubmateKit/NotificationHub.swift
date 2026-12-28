import Foundation

import ClubmateProtocol

public struct HubNotification: Sendable, Equatable, Codable {
    public enum Source: Sendable, Equatable, Codable {
        case bus
        case agentsSection
    }

    public let id: String
    public let workspace: String
    public let session: String?
    public let owner: String?
    public let title: String
    public let message: String
    public let kind: NotificationKind
    public let viaAgent: Bool
    public let source: Source
    public let date: Date?
    public let request: String?
    public let origin: String?
    public let open: NotifyOpen?
    public let listed: Bool?

    public init(id: String, workspace: String, session: String? = nil, owner: String? = nil, title: String = "", message: String, kind: NotificationKind = .info, viaAgent: Bool = false, source: Source = .bus, date: Date? = nil, request: String? = nil, origin: String? = nil, open: NotifyOpen? = nil, listed: Bool? = nil) {
        self.id = id
        self.workspace = workspace
        self.session = session
        self.owner = owner
        self.title = title
        self.message = message
        self.kind = kind
        self.viaAgent = viaAgent
        self.source = source
        self.date = date
        self.request = request
        self.origin = origin
        self.open = open
        self.listed = listed
    }

    public init(_ alert: AgentAlert) {
        self.init(id: alert.id, workspace: alert.workspace, session: alert.session, owner: AgentNotifier.section, title: alert.title, message: alert.body, kind: alert.kind, source: .agentsSection, request: alert.request, listed: true)
    }

    public static func posted(_ payload: JSONValue) -> HubNotification? {
        guard let posted = NotifyPosted(payload), let workspace = posted.workspace else { return nil }
        return HubNotification(
            id: posted.id,
            workspace: workspace,
            session: posted.session,
            owner: posted.owner,
            title: posted.title,
            message: posted.macMessage ?? posted.message,
            kind: posted.kind,
            viaAgent: posted.viaAgent,
            date: posted.date,
            request: posted.request,
            origin: posted.origin,
            open: posted.open,
            listed: posted.listed
        )
    }

    public var address: String? {
        guard session == nil, open == nil, let origin, MovedPlaces.place(of: origin) != nil else { return nil }
        return origin
    }

    public var isAgentSession: Bool {
        session.map(AgentSessionID.matches) == true
    }

    public var what: String {
        title.isEmpty ? kind.label : title
    }

    public var subtitle: String {
        viaAgent ? "via agent" : ""
    }

    var coveredByAgentsSection: Bool {
        source == .bus && !viaAgent && (kind == .permission || kind == .question) && (isAgentSession || session.map(GraphRunID.matches) == true)
    }

    public func headline(workspaceName: String?) -> String {
        guard let workspaceName, !workspaceName.isEmpty else { return what }
        return "\(workspaceName) · \(what)"
    }
}

public struct HubRow: WaitingItem, Identifiable {
    public let workspace: String
    public let row: WaitingRow

    public init(workspace: String, row: WaitingRow) {
        self.workspace = workspace
        self.row = row
    }

    public var id: String { HubNotification.item(workspace, row.session.id) }
    public var at: Date { row.session.needsYouSince ?? row.session.updatedAt }
    public var requests: [String] { row.session.pending }
    public var shortNumber: String? { nil }
    public var asker: String? { row.asker.map { HubNotification.item(workspace, $0) } }

    public var name: String {
        guard !row.session.title.isEmpty else { return "New session" }
        return [row.session.title, row.session.run?.number.map { "#\($0)" }].compactMap { $0 }.joined(separator: " · ")
    }

    public static func list(_ activity: JSONValue, known: Set<String>) -> [HubRow] {
        (activity.objectValue ?? [:])
            .filter { known.contains($0.key) }
            .flatMap { workspace, fields in (WaitingRow.rows(fields["waiting"]) ?? []).map { HubRow(workspace: workspace, row: $0) } }
            .sorted(by: older)
    }
}

extension HubNotification {
    static let closedPrefix = "closed|"

    static func item(_ workspace: String, _ session: String) -> String {
        workspace + "|" + session
    }

    init(closed row: HubRow) {
        self.init(
            id: Self.closedPrefix + row.id + "|" + String(Int(row.at.timeIntervalSince1970 * 1000)),
            workspace: row.workspace,
            session: row.row.session.id,
            owner: AgentNotifier.section,
            title: row.name,
            message: row.row.point,
            kind: row.row.kind,
            date: row.at,
            open: row.row.target,
            listed: true
        )
    }

    var closed: Bool { id.hasPrefix(Self.closedPrefix) }
}

public struct HubFocus: Sendable, Equatable {
    public let appActive: Bool
    public let workspace: String?
    public let onScreen: [String]
    public let sidebar: SDUINode?
    public let main: SDUINode?
    public let panel: SDUINode?

    public init(appActive: Bool, workspace: String?, onScreen: [String] = [], sidebar: SDUINode? = nil, main: SDUINode? = nil, panel: SDUINode? = nil) {
        self.appActive = appActive
        self.workspace = workspace
        self.onScreen = onScreen
        self.sidebar = sidebar
        self.main = main
        self.panel = panel
    }

    public var front: String? {
        appActive ? workspace : nil
    }

    public func shows(workspace: String, session: String?) -> Bool {
        guard front == workspace else { return false }
        guard let session else { return true }
        return onScreen.contains(ShellItem.session(session))
            || onScreen.contains("terminal:" + session)
            || main?.showsSurface(session) == true
            || sidebar?.showsSurface(session) == true
            || main?.contains(idPrefix: session + "/") == true
            || panel?.contains(idPrefix: session + "/") == true
    }
}

public enum HubReveal: Sendable, Equatable {
    case session(String)
    case page(NotifyOpen)
    case secrets
    case terminal(String)
    case section(String)

    public init?(session: String, owner: String?) {
        guard !session.isEmpty else { return nil }
        if GraphRunID.matches(session) {
            self = .page(NotifyOpen(section: AgentsSection.id, page: "run:" + session))
        } else if GateEntry.matches(session) {
            self = .page(NotifyOpen(section: AgentsSection.id, page: GateEntry.dockRow + session))
        } else if CardEntry.matches(session) {
            self = .page(NotifyOpen(section: FactorySection.id, page: CardEntry.page(of: session)))
        } else if SettingsEntry.matches(session) {
            self = .secrets
        } else {
            switch owner ?? (AgentSessionID.matches(session) ? AgentsSection.id : nil) {
            case AgentsSection.id: self = .session(session)
            case TerminalsSection.id: self = .terminal(session)
            case let name?: self = .section(name)
            case nil: return nil
            }
        }
    }
}

public struct NotificationHub: Sendable {
    public static let route = "agents.inbox"
    public static let notices = "notices"

    // A snapshot can arrive before notify.posted. History must not consume
    // the one live banner, nor should reading history produce banners.
    private var historyOnly = Set<String>()
    private var shared = Set<String>()
    private var read = Set<String>()

    public var readsToSend: Set<String> {
        Set(inbox.entries.compactMap { $0.handled && shared.contains($0.id) && !read.contains($0.id) ? $0.id : nil })
    }

    public mutating func mergeNotices(_ notices: [JSONValue], focus: HubFocus, now: Date = Date()) {
        var ids = Set<String>()
        var marks = Set<String>()
        for value in notices {
            guard let note = HubNotification.posted(value), !note.id.isEmpty, let at = note.date else { continue }
            ids.insert(note.id)
            let handled = value["read"] == .bool(true)
            if handled { marks.insert(note.id) }
            guard !note.coveredByAgentsSection else { continue }
            if inbox.add(note, at: at, handled: handled, now: now) { historyOnly.insert(note.id) }
        }
        shared = ids
        historyOnly.formIntersection(ids)
        read = marks
        inbox.handle { marks.contains($0.id) }
        inbox.handleShown(focus)
        inbox.learn(rows)
    }

    public static let liveWindow: TimeInterval = 30
    static let answered = "Answered"

    public var inbox: NotificationInbox
    public private(set) var rows: [HubRow] = []
    public private(set) var trail = WaitingTrail<HubRow>()
    public private(set) var listedAt: Date?

    public init(inbox: NotificationInbox = NotificationInbox()) {
        self.inbox = inbox
    }

    public var split: InboxSplit { split(in: nil) }

    public func count(_ workspace: String? = nil) -> Int {
        split(in: workspace).count
    }

    private func split(in workspace: String?) -> InboxSplit {
        InboxSplit(
            rows: rows.filter { workspace == nil || $0.workspace == workspace },
            answered: trail.gone,
            notes: inbox.entries.filter { workspace == nil || $0.note.workspace == workspace }.map(\.line),
            eachError: true
        ) { _ in listedAt }
    }

    public mutating func list(_ listed: [HubRow], known: Set<String>, from start: Date, now: Date = Date()) {
        rows = listed
        listedAt = start
        for row in trail.update(listed, listed: { known.contains($0.workspace) }, word: { _ in Self.answered }) where !inbox.asked(row) {
            inbox.add(HubNotification(closed: row), at: start, handled: true, now: now)
        }
        inbox.learn(listed)
    }

    public mutating func unlist() {
        rows = []
    }

    public mutating func settle() {
        trail.settle()
    }

    public mutating func receive(_ notification: HubNotification, focus: HubFocus, policy: NotificationPolicy = .all, now: Date = Date()) -> Bool {
        defer { inbox.learn(rows) }
        if notification.coveredByAgentsSection { return false }
        let date = notification.date ?? now
        if historyOnly.remove(notification.id) != nil {
            if !policy.allows(notification.kind) { inbox.handle(notification.id) }
            return now.timeIntervalSince(date) <= Self.liveWindow
                && !focus.shows(workspace: notification.workspace, session: notification.session)
                && inbox.entries.contains { $0.id == notification.id && !$0.handled }
        }
        guard policy.allows(notification.kind) else {
            if notification.source == .bus { inbox.add(notification, at: date, handled: true, now: now) }
            return false
        }
        guard now.timeIntervalSince(date) <= Self.liveWindow else {
            inbox.add(notification, at: date, handled: false, now: now)
            return false
        }
        if focus.shows(workspace: notification.workspace, session: notification.session) {
            if notification.source == .bus { inbox.add(notification, at: date, handled: notification.session != nil, now: now) }
            return false
        }
        return inbox.add(notification, at: date, handled: false, now: now)
    }

    @discardableResult
    public mutating func handleResolved(workspace: String, session: String?, sessions: [AgentSession]) -> [String] {
        let live = Set(AgentNotifier.requests(sessions).map(\.id))
        return inbox.handle {
            $0.note.source == .agentsSection && $0.note.workspace == workspace && (session == nil || $0.note.session == session) && !live.contains($0.id)
        }
    }

    @discardableResult
    public mutating func handleGateAnswered(workspace: String, session: String, request: String? = nil) -> [String] {
        inbox.handle { $0.note.source == .bus && $0.note.kind == .needsInput && $0.note.workspace == workspace && $0.note.session == session && (request == nil || $0.note.request == request) }
    }

    @discardableResult
    public mutating func handleTurnEnded(workspace: String, session: String) -> [String] {
        inbox.handle { $0.note.source == .bus && $0.note.request == nil && !$0.note.viaAgent && [.done, .stuck, .needsInput].contains($0.note.kind) && $0.note.workspace == workspace && $0.note.session == session }
    }

    public mutating func keep(_ workspaces: Set<String>) {
        inbox.keep(workspaces)
        rows.removeAll { !workspaces.contains($0.workspace) }
        trail.keep { workspaces.contains($0.workspace) }
    }
}

extension SDUINode {
    func showsSurface(_ session: String) -> Bool {
        if type == "surface", string("sessionId") == session { return true }
        return children.contains { $0.showsSurface(session) }
    }

    func contains(idPrefix: String) -> Bool {
        if id?.hasPrefix(idPrefix) == true { return true }
        return children.contains { $0.contains(idPrefix: idPrefix) }
    }
}
