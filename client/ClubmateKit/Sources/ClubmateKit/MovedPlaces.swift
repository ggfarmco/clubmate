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
