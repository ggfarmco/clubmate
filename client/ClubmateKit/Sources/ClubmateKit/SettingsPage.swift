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
        case .phone: "iPhone and iPad"
        case .secrets: "Secrets"
        case .privacy: "Privacy"
        case .shortcuts: "Shortcuts"
        case .plugins: "Plugins"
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
        case .phone: "iphone"
        case .secrets: "key"
        case .privacy: "hand.raised"
        case .shortcuts: "command"
        case .plugins: "puzzlepiece.extension"
        }
    }

    public var formerly: String? {
        switch self {
        case .phone: "Remote"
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
        case .thisMac, .text, .shortcuts, .plugins: []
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

public struct SettingsRequest: Hashable, Sendable {
    public let page: SettingsPage
    public let anchor: String?

    public init(_ page: SettingsPage, anchor: String? = nil) {
        self.page = page
        self.anchor = anchor
    }

    public init(argument: String) {
        switch argument {
        case "this-mac", "mac": self.init(.thisMac)
        case "general", "text": self.init(.text)
        case "code": self.init(.code)
        case "devices", "phone": self.init(.phone)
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
