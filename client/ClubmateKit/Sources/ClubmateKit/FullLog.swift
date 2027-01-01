import Foundation
import Observation

import ClubmateProtocol

/// The sessions whose chat shows the work of the agent on this Mac. A session that is not here shows the talk alone.
@MainActor @Observable
public final class FullLog {
    public static let shared = FullLog(TestMode.defaults)
    nonisolated public static let key = "cmd+shift+l"
    nonisolated public static let action = "fullLog"

    private static let stored = "chat.fullLog"
    private static let limit = 500

    private var sessions: [String]
    @ObservationIgnored private let defaults: UserDefaults

    public init(_ defaults: UserDefaults) {
        self.defaults = defaults
        sessions = defaults.stringArray(forKey: Self.stored) ?? []
    }

    public func shows(_ session: String) -> Bool {
        sessions.contains(session)
    }

    public func toggle(_ session: String) {
        set(session, !shows(session))
    }

    public func set(_ session: String, _ on: Bool) {
        guard !session.isEmpty, on != shows(session) else { return }
        sessions.removeAll { $0 == session }
        if on { sessions = Array((sessions + [session]).suffix(Self.limit)) }
        defaults.set(sessions, forKey: Self.stored)
    }

    /// A session header whose menu has the words of its state. A page without a chat has no such entry.
    public func worded(_ header: SDUINode, chat: Bool) -> SDUINode {
        guard let menu = header.props["menu"]?.arrayValue, let id = header.id else { return header }
        var out = header
        out.props["menu"] = .array(menu.compactMap { entry in
            guard entry["clientAction"]?.stringValue == Self.action, var fields = entry.objectValue else { return entry }
            fields["label"] = .string(label(id))
            return chat ? .object(fields) : nil
        })
        return out
    }

    public func label(_ session: String) -> String {
        shows(session) ? "Hide full log" : "Show full log"
    }
}

/// The chat without the work of the agent. The plugin marks the rows of the work (`inLog`) and sends the words that stay.
public enum QuietChat {
    public static let working = "working"
    public static let step = "afterStep"
    private static let quiet = "quiet"

    public static func holds(_ row: SDUINode) -> Bool {
        row.bool("inLog") == true && row.string("quietText") == nil
    }

    public static func count(_ transcript: SDUINode?) -> Int {
        transcript?.children.count { !holds($0) } ?? 0
    }

    /// False for a change of the mode, which brings no new rows.
    public static func same(_ old: SDUINode?, _ new: SDUINode) -> Bool {
        old.map { $0.bool(quiet) == new.bool(quiet) } ?? true
    }

    public static func of(_ transcript: SDUINode, live: Bool) -> SDUINode {
        var out = transcript
        out.props[quiet] = .bool(true)
        out.children = []
        out.children.reserveCapacity(transcript.children.count)
        for child in transcript.children where !holds(child) {
            var row = shown(child)
            if answers(row), let last = out.children.last, answers(last) { row.props[step] = .bool(true) }
            out.children.append(row)
        }
        if live, transcript.bool("hasAfter") != true, let line = transcript.props[working]?.objectValue {
            out.children.append(SDUINode(type: working, id: (transcript.id ?? "") + "/" + working, props: line))
        }
        return out
    }

    private static func answers(_ node: SDUINode) -> Bool {
        node.type == "message" && node.messageRole == .agent
    }

    private static func shown(_ row: SDUINode) -> SDUINode {
        guard let text = row.string("quietText") else { return row }
        switch row.type {
        case "plan": return SDUINode(type: "message", id: row.id, props: ["role": .string("agent"), "text": .string(text)])
        default: return SDUINode(type: "text", id: row.id, props: ["text": .string(text), "style": .string("muted")])
        }
    }
}
