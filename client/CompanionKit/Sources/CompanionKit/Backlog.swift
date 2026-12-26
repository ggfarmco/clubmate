import Foundation

import ClubmateProtocol

/// What a task link of a chat and a refused entry of the old queue need of a task; the screens of the plugin draw the rest.
public struct BacklogTask: Sendable, Equatable, Identifiable, Decodable, SyncedItem {
    public static let field = "tasks"

    public let id: Int
}

extension QueuedAction {
    private static let priorities = ["high": "High", "normal": "Normal", "low": "Low"]
    private static let statuses = ["in_progress": "In progress", "todo": "Todo", "idea": "Idea", "not_now": "Not now", "done": "Done", "wont_do": "Won't do"]

    public var canResend: Bool {
        (kind == .report && failure != nil && failure != Self.reportFilesGone) || (failure == Self.changedOnMac && command.hasPrefix("backlog."))
    }

    public var change: String? {
        guard command == BacklogCommand.update, let args = args?.objectValue else { return nil }
        let parts = [
            args["priority"]?.stringValue.flatMap { Self.priorities[$0] }.map { "Priority → \($0)" },
            args["status"]?.stringValue.flatMap { Self.statuses[$0] }.map { "Status → \($0)" },
        ].compactMap { $0 }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }
}
