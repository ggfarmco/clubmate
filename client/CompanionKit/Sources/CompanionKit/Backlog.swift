import Foundation

import ClubmateProtocol

/// What a task link of a chat and a refused entry of the old queue need of a task; the screens of the plugin draw the rest.
public struct BacklogTask: Sendable, Equatable, Identifiable, Decodable, SyncedItem {
    public static let field = "tasks"

    public let id: Int
}
