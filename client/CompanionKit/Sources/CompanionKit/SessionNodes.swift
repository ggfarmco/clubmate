import Foundation

import ClubmateClient
import ClubmateProtocol
import ClubmateShared

@MainActor
extension ScreenModel {
    public var chatSession: String? { ref.chatSession(behaves) }
}

extension ScreenRef {
    /// The session that the composer of this screen writes to: an aside beside a session has its own.
    public func chatSession(_ behaves: ScreenBehaviour) -> String? {
        if behaves.beside, let aside = params["aside"], !aside.isEmpty { return aside }
        return params["session"]
    }
}

extension SessionGroup {
    public var title: String {
        switch self {
        case .needsInput: "Needs you"
        case .paused: "Paused"
        case .open: "Open"
        case .running: "Running"
        case .idle: "Done"
        case .closed: "Closed"
        case .service: "Service"
        }
    }

    public var folds: Bool {
        self == .closed || self == .service
    }
}

public struct SessionSection: Sendable, Equatable, Identifiable {
    public let group: SessionGroup
    public let until: Date?
    public let sessions: [SessionNode]

    public var id: String {
        until.map { "\(group.rawValue)-\(Int($0.timeIntervalSince1970))" } ?? group.rawValue
    }

    public func title(now: Date, calendar: Calendar = .autoupdatingCurrent) -> String {
        guard let until else { return group.title }
        return "Paused until \(UsageWords.clock(until, now: now, calendar: calendar))"
    }
}

extension AgentSession {
    public var displayTitle: String {
        if let gateRound, !gateRound.label.isEmpty { return gateRound.label }
        if title.isEmpty { return "New Session" }
        return GraphRun.numbered(title, run?.number)
    }

    public var worktreeName: String {
        worktree.split(separator: "/").last.map(String.init) ?? worktree
    }

    public var agentName: String {
        agent.capitalized
    }

    public var displayStatus: AgentSessionStatus {
        childStatus ?? status
    }

    public var needsYouAt: Date? {
        needsYou ? needsYouSince ?? pendingSummary?.at ?? updatedAt : nil
    }

    public var isTurnActive: Bool {
        status == .running || status == .waiting
    }

    public static func grouped(_ sessions: [AgentSession]) -> [SessionSection] {
        let buckets = Dictionary(grouping: trees(sessions), by: \.group)
        return SessionGroup.allCases.flatMap { group -> [SessionSection] in
            guard let list = buckets[group], !list.isEmpty else { return [] }
            let order = switch group {
            case .needsInput: SessionNode.waitingLonger
            case .open: SessionNode.openLonger
            case .running, .idle: SessionNode.startedFirst
            default: SessionNode.newerFirst
            }
            guard group == .paused else { return [SessionSection(group: group, until: nil, sessions: list.sorted(by: order))] }
            let resets = Dictionary(grouping: list, by: \.session.pausedUntil)
            return resets.keys.sorted { ($0 ?? .distantFuture) < ($1 ?? .distantFuture) }.map { until in
                SessionSection(group: group, until: until, sessions: (resets[until] ?? []).sorted(by: order))
            }
        }
    }

    static func trees(_ sessions: [AgentSession]) -> [SessionNode] {
        let ids = Set(sessions.map(\.id))
        var kids: [String: [AgentSession]] = [:]
        var roots: [AgentSession] = []
        for session in sessions {
            if let parent = session.rowUnder ?? session.parentSession, parent != session.id, ids.contains(parent) {
                kids[parent, default: []].append(session)
            } else {
                roots.append(session)
            }
        }
        var seen: Set<String> = []
        var trees = roots.map { SessionNode.build($0, kids: kids, seen: &seen) }
        for session in sessions where !seen.contains(session.id) {
            trees.append(SessionNode.build(session, kids: kids, seen: &seen))
        }
        return trees
    }
}

public struct SessionNode: Sendable, Equatable, Identifiable {
    public let session: AgentSession
    public let children: [SessionNode]
    public let group: SessionGroup
    public let updatedAt: Date
    public let needsYouAt: Date?

    public var id: String { session.id }

    public var descendants: Int {
        children.reduce(children.count) { $0 + $1.descendants }
    }

    public var openInTree: Int {
        children.reduce(session.openCount) { $0 + $1.openInTree }
    }

    static func build(_ session: AgentSession, kids: [String: [AgentSession]], seen: inout Set<String>) -> SessionNode {
        seen.insert(session.id)
        var children: [SessionNode] = []
        for kid in kids[session.id] ?? [] where !seen.contains(kid.id) {
            children.append(build(kid, kids: kids, seen: &seen))
        }
        let landing = Dictionary(session.taskRows.enumerated().compactMap { index, row in row.session.map { ($0, index) } }, uniquingKeysWith: min)
        return SessionNode(
            session: session,
            children: children.sorted { a, b in
                if a.session.isAside != b.session.isAside { return b.session.isAside }
                let (x, y) = (landing[a.id] ?? .max, landing[b.id] ?? .max)
                return x != y ? x < y : startedFirst(a, b)
            },
            group: session.group,
            updatedAt: children.map(\.updatedAt).reduce(session.updatedAt, max),
            needsYouAt: (children.map(\.needsYouAt) + [session.needsYouAt]).compactMap { $0 }.min()
        )
    }

    static func waitingLonger(_ a: SessionNode, _ b: SessionNode) -> Bool {
        let (x, y) = (a.needsYouAt ?? .distantFuture, b.needsYouAt ?? .distantFuture)
        return x != y ? x < y : a.id < b.id
    }

    static func openLonger(_ a: SessionNode, _ b: SessionNode) -> Bool {
        let (x, y) = (a.session.openSince ?? .distantFuture, b.session.openSince ?? .distantFuture)
        return x != y ? x < y : a.id < b.id
    }

    static func startedFirst(_ a: SessionNode, _ b: SessionNode) -> Bool {
        let (x, y) = (a.session.listKey ?? "", b.session.listKey ?? "")
        if x != y { return x < y }
        return a.session.createdAt != b.session.createdAt ? a.session.createdAt < b.session.createdAt : a.id < b.id
    }

    static func newerFirst(_ a: SessionNode, _ b: SessionNode) -> Bool {
        a.updatedAt != b.updatedAt ? a.updatedAt > b.updatedAt : a.id < b.id
    }
}

extension ReposCard {
    public init?(screenNode: SDUINode) {
        guard let data = try? JSONEncoder().encode(screenNode),
              let value = try? JSONDecoder().decode(JSONValue.self, from: data) else { return nil }
        self.init(node: value)
    }
}
