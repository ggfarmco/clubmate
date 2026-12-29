import Foundation

public enum SettingsPage: String, CaseIterable, Hashable, Sendable {
    case thisMac
    case agents
    case voice
    case code
    case text
    case awake
    case phone
    case secrets
    case privacy
    case shortcuts
    case plugins
    case workspace

    public static let topics: [SettingsPage] = [.agents, .voice, .code, .text, .awake, .phone, .secrets, .privacy, .shortcuts]

    public static func shown(installed: some Collection<String>) -> [SettingsPage] {
        topics.filter { ![.secrets, .privacy].contains($0) || $0.plugins.allSatisfy(installed.contains) }
    }

    public var title: String {
        switch self {
        case .thisMac: "This Mac"
        case .agents: "Agents"
        case .voice: "Voice"
        case .code: "Code and terminal"
        case .text: "Text and layout"
        case .awake: "Keep Awake"
        case .phone: "Connections"
        case .secrets: "Secrets"
        case .privacy: "Privacy"
        case .shortcuts: "Shortcuts"
        case .plugins: "Plugins"
        case .workspace: "Workspace"
        }
    }

    public var icon: String {
        switch self {
        case .thisMac: "desktopcomputer"
        case .agents: "sparkles"
        case .voice: "mic"
        case .code: "chevron.left.forwardslash.chevron.right"
        case .text: "textformat"
        case .awake: "clubmate.gourd"
        case .phone: "laptopcomputer.and.iphone"
        case .secrets: "key"
        case .privacy: "hand.raised"
        case .shortcuts: "command"
        case .plugins: "puzzlepiece.extension"
        case .workspace: "folder"
        }
    }

    public var formerly: String? {
        switch self {
        case .phone: "iPhone and iPad"
        case .text: "General"
        default: nil
        }
    }

    public var plugins: [String] {
        switch self {
        case .agents: ["agents"]
        case .voice: ["voice"]
        case .code: ["editors", "editor-nvim", "terminals"]
        case .awake: ["awake"]
        case .phone: ["remote"]
        case .secrets: ["secrets"]
        case .privacy: ["metrics"]
        case .thisMac, .text, .shortcuts, .plugins, .workspace: []
        }
    }

    public var drawnByPlugin: Bool { self == .secrets }

    public static func topic(plugin: String) -> SettingsPage? {
        topics.first { $0.plugins.contains(plugin) }
    }

    public static func slot(plugin: String) -> String {
        "\(plugin).settings"
    }

    public static func pluginAnchor(_ plugin: String) -> String {
        "plugins/\(plugin)"
    }

    public var pageAnchor: String { "page/\(rawValue)" }

    public static func fontAnchor(_ key: String) -> String {
        "fonts/\(key)"
    }

    public static func shortcutAnchor(_ entry: String) -> String {
        "shortcuts/\(entry)"
    }
}

public enum WorkspacePage: String, CaseIterable, Hashable, Sendable {
    case cron
    case graphs
    case hooks
    case gates
    case processes

    public init?(section: String) {
        guard let page = Self.allCases.first(where: { $0.section == section }) else { return nil }
        self = page
    }

    public var section: String {
        switch self {
        case .cron: "cron"
        case .graphs: "agents.graphs"
        case .hooks: "hooks"
        case .gates: "agents.gates"
        case .processes: "processes"
        }
    }

    public var route: String { section + ".list" }

    public var title: String {
        switch self {
        case .cron: "Cron"
        case .graphs: "Graphs"
        case .hooks: "Hooks"
        case .gates: "Land gates"
        case .processes: "Processes"
        }
    }
}

public struct WorkspaceSettingsPlace: Hashable, Sendable {
    public let workspace: String
    public let page: WorkspacePage?
    public let row: String?

    public init(_ workspace: String, page: WorkspacePage? = nil, row: String? = nil) {
        self.workspace = workspace
        self.page = page
        self.row = row
    }
}

public struct SettingsRequest: Hashable, Sendable {
    public let page: SettingsPage
    public let anchor: String?
    public let workspace: WorkspaceSettingsPlace?

    public init(_ page: SettingsPage, anchor: String? = nil) {
        self.page = page
        self.anchor = anchor
        workspace = nil
    }

    public init(workspace: WorkspaceSettingsPlace) {
        page = .workspace
        anchor = nil
        self.workspace = workspace
    }

    public init(argument: String) {
        switch argument {
        case "this-mac", "mac": self.init(.thisMac)
        case "general", "text": self.init(.text)
        case "code": self.init(.code)
        case "connections", "devices", "phone": self.init(.phone)
        case "shortcuts": self.init(.shortcuts)
        case "privacy": self.init(.privacy)
        case "plugins": self.init(.plugins)
        default:
            if let page = SettingsPage.topic(plugin: argument) {
                self.init(page)
            } else {
                self.init(.plugins, anchor: SettingsPage.pluginAnchor(argument))
            }
        }
    }
}
