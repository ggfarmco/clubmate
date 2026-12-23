import Foundation

import ClubmateProtocol

public struct ListGroup: Codable, Sendable, Equatable {
    public let key: String
    public let fold: String
    public var needs: Int?
    public var words: String?

    static func sent(_ reply: JSONValue) -> [ListGroup]? {
        guard let rows = reply["groups"], rows != .null else { return nil }
        return try? rows.decode([ListGroup].self)
    }
}

public struct ListFolds: Sendable, Equatable {
    static let rowPrefix = "s:"
    static let needsYou = "inbox:needs-you"
    static let open = "inbox:open"
    public static let paused = "paused:"
    static let runs = "runs:"
    static let board = "board:"

    var expanded: Set<String> = []
    var folded: Set<String> = []
    var unfolded: Set<String> = []
    var shut: Set<String> = []
    var headed: Set<String> = []

    public func open(_ section: ListSection) -> Bool {
        section.startsFolded ? unfolded.contains(section.id) : !shut.contains(section.fold)
    }
}
