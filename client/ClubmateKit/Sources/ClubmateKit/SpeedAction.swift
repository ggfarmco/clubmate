import Foundation

public enum SpeedEnd: String, CaseIterable, Sendable {
    case kept
    case local
    case content
    case left
    case timeout
}

public enum SpeedOpen: Equatable, Sendable {
    case screen(String)
    case sessionSwitch
    case sessionJump
    case sessionNew
    case workspace
    case palette

    public static let plugins = [
        "agents", "backlog", "cron", "docs", "editor-nvim", "editor-vscode", "factory", "hooks", "lazygit",
        "processes", "secrets", "terminals", "triggers", "wiki",
    ]
    static let other = "other"

    public init(section: String) {
        let plugin = String(section.prefix { $0 != "." })
        self = .screen(Self.plugins.contains(plugin) ? plugin : Self.other)
    }

    var name: String {
        switch self {
        case .screen(let plugin): "screen." + plugin
        case .sessionSwitch: "session.switch"
        case .sessionJump: "session.jump"
        case .sessionNew: "session.new"
        case .workspace: "workspace.switch"
        case .palette: "palette.open"
        }
    }

    func action(_ end: SpeedEnd) -> String {
        name + "." + end.rawValue
    }
}

public enum SpeedStart: String, CaseIterable, Sendable {
    case first
    case cold
    case warm

    static let prefix = "start."

    func window() -> String { Self.prefix + "window." + rawValue }
    func content() -> String { Self.prefix + "content." + rawValue }
}

public enum SpeedAction {
    static let input = "input"
    static let type = "type"
    static let hang = "hang"

    public static var all: [String] {
        let opens = (SpeedOpen.plugins + [SpeedOpen.other]).map(SpeedOpen.screen) + [.sessionSwitch, .sessionJump, .sessionNew, .workspace]
        return SpeedStart.allCases.flatMap { [$0.window(), $0.content()] }
            + opens.flatMap { open in SpeedEnd.allCases.map(open.action) }
            + [SpeedOpen.palette.action(.local), input, type, hang]
    }
}

public enum SpeedSample: Equatable, Sendable {
    case time(String, Double)
    case count(String)

    var action: String {
        switch self {
        case .time(let action, _), .count(let action): action
        }
    }
}
