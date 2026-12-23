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
    public private(set) var before: [Screens]?

    public init(front: String = "", tree: String? = nil, shown: [String: String] = [:], places: [String: Place] = [:], back: String? = nil) {
        self.front = front
        self.tree = tree ?? front
        self.shown = shown
        self.places = places
        self.back = back
    }

    public var deciding: Bool { activity == AgentsSection.decidePage }

    public func decide(seen: String? = nil) -> Screens {
        guard !deciding else { return self }
        var next = ScreenRules.show(self, activity: AgentsSection.decidePage)
        var held = self
        held.before = nil
        if held.activity == nil, let seen, ActivityID.sessionID(of: seen) != nil { held.shown[held.front] = seen }
        next.before = [held]
        return next
    }

    public func decided() -> Screens? {
        guard deciding, let held = before?.first else { return nil }
        return held
    }

    public func map(_ change: (Screens) -> Screens) -> Screens {
        var next = change(self)
        next.before = before?.map(change)
        return next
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
