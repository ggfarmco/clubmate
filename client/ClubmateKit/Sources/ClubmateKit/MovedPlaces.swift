import Foundation

import ClubmateProtocol

public enum MovedPlace: Hashable, Sendable {
    case settings(WorkspacePage, row: String?)
    case trigger(String)
    case agents
}

public enum MovedPlaces {
    private static let triggers = "triggers"
    private static let trigger = "triggers:trigger/"
    private static let agentsPage = "agents:page/"
    private static let agentsPages: [String: WorkspacePage] = ["graphs": .graphs, "graph-help": .graphs, "gates": .gates, "gate-help": .gates]
    private static let rows: [(prefix: String, page: WorkspacePage)] = [
        ("cron:job/", .cron), ("graph:", .graphs), (GateEntry.dockRow, .gates),
    ]

    public static func place(of address: String, row: String? = nil) -> MovedPlace? {
        let place = address.hasPrefix(agentsPage) ? String(address.dropFirst(agentsPage.count)) : address
        if address != place, let page = agentsPages[place] { return .settings(page, row: nil) }
        if place.hasPrefix(trigger) { return .trigger(String(place.dropFirst(trigger.count))) }
        if let known = rows.first(where: { place.hasPrefix($0.prefix) }) {
            return .settings(known.page, row: String(place.dropFirst(known.prefix.count)))
        }
        let row = row.flatMap { $0.isEmpty ? nil : $0 }
        let section = ActivityID.plugin(of: place)
        if section == triggers { return row.map(MovedPlace.trigger) ?? .agents }
        guard let page = WorkspacePage(section: section) else { return nil }
        let local = ActivityID.local(of: place)
        return .settings(page, row: row ?? (page == .cron && !local.isEmpty && local != ActivityID.mainLocal ? local : nil))
    }
}

extension MovedPlaces {
    /// A place that an older build kept for the Neovim screen, now on Terminals. `root` is the worktree of the nvim that was in front.
    static func leavingNeovim(_ screens: Screens) -> (screens: Screens, root: String?) {
        let old = OldNeovim.id, new = TerminalsSection.id
        let root = screens.front == old ? screens.activity.flatMap(ActivityID.nvimRoot(of:)) : nil
        let next = screens.map { screens in
            var next = screens
            next.shown[old] = nil
            next.places[old] = nil
            if next.front == old {
                next.front = new
                next.places[new] = screens.places[old]
            }
            if next.tree == old { next.tree = new }
            if next.back == old { next.back = next.front == new ? nil : new }
            return next
        }
        return (next, root)
    }
}

public enum TriggerPlace: Equatable, Sendable {
    case devices
    case hooks
    case session(String)
    case background(name: String)

    public static let command = "triggers.show"

    public init(_ reply: JSONValue) {
        switch reply["place"]?.stringValue {
        case "devices": self = .devices
        case "hooks": self = .hooks
        case "session": self = .session(reply["session"]?.stringValue ?? "")
        default: self = .background(name: reply["name"]?.stringValue ?? "")
        }
    }

    public static func gone(_ error: ClubmateError) -> Bool {
        error.message.contains("unknown trigger")
    }
}
