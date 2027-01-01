import Foundation

import ClubmateProtocol

extension PluginStop {
    private static let maxLines = 3

    public var isRestarting: Bool { state == "backoff" || state == "starting" }
    public var canRestart: Bool { state == "failed" || state == "stopped" }

    public func title(_ name: String) -> String {
        switch state {
        case "starting" where lastError.isEmpty: "Restarting \(name)"
        case "starting", "backoff": "\(name) crashed, restarting"
        case "disabled": "\(name) is off"
        default: "\(name) stopped"
        }
    }

    public func heading(_ name: String) -> String {
        canRestart ? "\(name) Stopped" : title(name)
    }

    public var reason: String? {
        guard !isRestarting else { return nil }
        let lines = lastError.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        return lines.isEmpty ? nil : lines.prefix(Self.maxLines).joined(separator: "\n")
    }

    public func detail(kept: String? = nil) -> String? {
        guard let kept else { return reason }
        return reason.map { "\($0) · \(kept)" } ?? kept.prefix(1).uppercased() + kept.dropFirst() + "."
    }

    public static func shows(_ things: String) -> String { "showing saved \(things)" }
}

public enum CopyLine {
    public static func asOf(_ time: Date, now: Date = Date(), calendar: Calendar = .current) -> String {
        "as of " + time.formatted(date: calendar.isDate(time, inSameDayAs: now) ? .omitted : .abbreviated, time: .shortened)
    }

    public static func missingHeading(on device: String) -> String { "Page Not Saved on This \(device)" }

    public static func missing(_ page: String, from computer: String) -> String { "Reconnect to \(computer) to open \(page)." }
}

extension ScreenRefusal {
    public func text(_ label: String?, on status: LinkStatus) -> String {
        /// A menu entry comes with the name of its row: that is a title, not a verb.
        func verb(_ action: String) -> String {
            if label == nil, action == "elicitationPick" { return "send answers" }
            return label == nil && action.contains(" · ") ? "do “\(action)”" : Self.verb(label ?? action)
        }
        return switch self {
        case .offline(let action, let cant): status.blockedSince(cant ?? verb(action)) ?? status.offlineSince(cant ?? verb(action))
        case .mayHaveRun(let action, let cant): "\(status.computer) stopped answering. Check there whether it did run: \(cant ?? verb(action))."
        case .revoked: "\(status.computer) no longer accepts this device"
        case .said(_, let message): message.isEmpty ? "The action failed" : message
        case .notStored: "The action could not be saved on this device"
        }
    }

    private static func verb(_ button: String) -> String {
        button.prefix(1).lowercased() + button.dropFirst().trimmingCharacters(in: ["…"])
    }
}

extension ScreenRef {
    public init(_ place: ClientPlace, on computer: String) {
        self.init(workspace: WorkspaceRef(computer: computer, workspace: place.workspace), route: place.route, params: place.params ?? [:])
    }

    func to(_ route: String, _ params: [String: String]?) -> ScreenRef {
        ScreenRef(ClientPlace(workspace: workspace.workspace, route: route, params: params), on: workspace.computer)
    }

    var address: String {
        params.isEmpty ? route : route + "?" + params.sorted { $0.key < $1.key }.map { "\($0.key)=\($0.value)" }.joined(separator: "&")
    }
}
