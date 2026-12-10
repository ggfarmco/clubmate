import Foundation

import ClubmateProtocol

public enum Place: String, Codable, Sendable {
    case sidebar
    case main
    case column
}

public struct Screens: Codable, Equatable, Sendable {
    public var front: String
    public var tree: String
    public var shown: [String: String]
    public var places: [String: Place]
    public var back: String?

    public init(front: String = "", tree: String? = nil, shown: [String: String] = [:], places: [String: Place] = [:], back: String? = nil) {
        self.front = front
        self.tree = tree ?? front
        self.shown = shown
        self.places = places
        self.back = back
    }

    public var activity: String? {
        shown[front]
    }

    public var place: Place {
        get { places[front] ?? (activity == nil ? .sidebar : .main) }
        set { places[front] = newValue }
    }

    public var nvimRoot: String? {
        shown[CodeSection.id].flatMap(ActivityID.nvimRoot(of:))
    }

    public var keysActivity: String? {
        place == .sidebar ? nil : activity
    }
}

public enum ScreenNote: Error, Equatable, Sendable {
    case noWorktree
    case noNvim

    public var text: String {
        switch self {
        case .noWorktree: "No worktree for this page"
        case .noNvim: "No nvim yet"
        }
    }
}
