import Foundation

import ClubmateProtocol

public struct InboxItem: Sendable, Equatable, Identifiable, Hashable {
    public let notificationID: String
    public let computerID: String
    public let workspace: String
    public let session: String?
    public let collapse: String?
    public let title: String
    public let message: String
    public let kind: NotificationKind
    public let viaAgent: Bool
    public let pushed: Bool
    public let quiet: Bool
    public let always: Bool
    public let request: String?
    public let open: NotifyOpen?
    public let listed: Bool?
    public let date: Date

    public init(notificationID: String, computerID: String, workspace: String, session: String? = nil, collapse: String? = nil, title: String = "", message: String, kind: NotificationKind = .info, viaAgent: Bool = false, pushed: Bool = false, quiet: Bool = false, always: Bool = false, request: String? = nil, open: NotifyOpen? = nil, listed: Bool? = nil, date: Date) {
        self.notificationID = notificationID
        self.computerID = computerID
        self.workspace = workspace
        self.session = session
        self.collapse = collapse
        self.title = title
        self.message = message
        self.kind = kind
        self.viaAgent = viaAgent
        self.pushed = pushed
        self.quiet = quiet
        self.always = always
        self.request = request
        self.open = open
        self.listed = listed
        self.date = date
    }

    public var id: String {
        computerID + "|" + notificationID
    }

    public var destination: Destination? {
        if let open { return PhoneSections.page(open.section, open.page) }
        return session.map { Destination.of(entry: $0) }
    }

    public init?(_ event: BusEvent, computerID: String, received: Date) {
        guard event.topic == Topic.notifyPosted, let posted = NotifyPosted(event.payload) else { return nil }
        self.init(
            notificationID: posted.id,
            computerID: computerID,
            workspace: posted.workspace ?? event.workspace,
            session: posted.session,
            collapse: posted.collapse,
            title: posted.title,
            message: posted.open != nil || posted.session.map(CardEntry.matches) == true ? CardEntry.words(posted.message) : posted.message,
            kind: posted.kind,
            viaAgent: posted.viaAgent,
            pushed: posted.pushed,
            quiet: posted.quiet,
            always: posted.always,
            request: posted.request,
            open: posted.open,
            listed: posted.listed,
            date: posted.date ?? received
        )
    }
}

public struct Inbox: Sendable, Equatable {
    public static let capacity = 200

    public private(set) var items: [InboxItem] = []
    public private(set) var unread: Set<String> = []
    private var points: [String: String] = [:]

    public init() {}

    @discardableResult
    public mutating func add(_ item: InboxItem) -> Bool {
        guard !items.contains(where: { $0.id == item.id }) else { return false }
        let index = items.firstIndex { $0.date < item.date } ?? items.endIndex
        items.insert(item, at: index)
        unread.insert(item.id)
        while items.count > Self.capacity {
            let last = items.removeLast().id
            unread.remove(last)
            points[last] = nil
        }
        return true
    }

    public func isUnread(_ item: InboxItem) -> Bool {
        unread.contains(item.id)
    }

    public mutating func markRead(_ item: InboxItem) {
        unread.remove(item.id)
    }

    public mutating func markStuckRead() {
        unread.subtract(items.filter { $0.kind == .stuck }.map(\.id))
    }

    public mutating func clear() {
        items.removeAll()
        unread.removeAll()
        points.removeAll()
    }

    public var notes: [InboxNote] {
        items.map(note)
    }

    private func note(_ item: InboxItem) -> InboxNote {
        InboxNote(
            id: item.id,
            item: item.session.map { NeedsYouItem.id(computer: item.computerID, session: $0) },
            request: item.request,
            kind: item.kind,
            name: item.displayTitle,
            point: points[item.id] ?? InboxNote.point(item.message, kind: item.kind),
            date: item.date,
            read: !isUnread(item),
            listed: InboxNote.listed(item.listed, session: item.session, viaAgent: item.viaAgent)
        )
    }

    public mutating func learn(_ rows: [NeedsYouItem]) {
        for item in items where item.kind.asks {
            if let point = rows.first(where: note(item).belongs)?.row?.point, !point.isEmpty { points[item.id] = point }
        }
    }

    public mutating func resolve(computer: String, session: String, kind: NotificationKind, request: String? = nil, plain: Bool = false) -> [String] {
        let resolved = items.filter { $0.computerID == computer && $0.session == session && $0.kind == kind && (request == nil || $0.request == request) && (!plain || $0.request == nil && !$0.viaAgent && !$0.always) }.map(\.id)
        unread.subtract(resolved)
        return resolved
    }

    public mutating func remove(computer: String) {
        items.removeAll { $0.computerID == computer }
        points = points.filter { !$0.key.hasPrefix(computer + "|") }
        unread.subtract(unread.filter { $0.hasPrefix(computer + "|") })
    }
}

public struct LocalAlert: Sendable, Equatable {
    public static let window: TimeInterval = 3600
    public static let kinds: Set<NotificationKind> = [.needsInput, .permission, .question, .stuck, .done]

    public let id: String
    public let identifier: String
    public let title: String
    public let subtitle: String
    public let body: String
    public let computerID: String
    public let workspace: String
    public let session: String?
    public let kind: NotificationKind
    public let quiet: Bool
    public let request: String?
    public let open: NotifyOpen?

    public init?(_ item: InboxItem, computerName: String, workspaceName: String?, now: Date) {
        guard Self.kinds.contains(item.kind), now.timeIntervalSince(item.date) < Self.window else { return nil }
        id = item.id
        identifier = item.collapse ?? item.id
        title = [computerName, workspaceName ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
        subtitle = item.title.isEmpty ? item.kind.label : item.title
        body = item.message
        computerID = item.computerID
        workspace = item.workspace
        session = item.session
        kind = item.kind
        quiet = item.quiet
        request = item.request
        open = item.open
    }

    public var userInfo: [String: String] {
        var info = ["id": id, "computer": computerID, "workspace": workspace, "kind": kind.rawValue]
        if let session { info["session"] = session }
        if let request { info["request"] = request }
        if let open {
            info["openSection"] = open.section
            info["openPage"] = open.page
        }
        return info
    }
}

extension InboxItem {
    public var displayTitle: String {
        title.isEmpty ? kind.label : title
    }

    public static func pendingCommand(_ entries: [TranscriptEntry]) -> String? {
        for entry in entries.reversed() {
            if case .permission(let request) = entry.content, request.outcome == nil {
                return request.toolCall.command ?? (request.toolCall.title.isEmpty ? nil : request.toolCall.title)
            }
        }
        return nil
    }
}
