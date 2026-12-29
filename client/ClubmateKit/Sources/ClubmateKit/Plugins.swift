import Foundation

public struct PluginStatus: Decodable, Sendable, Equatable, Identifiable {
    public let id: String
    public let state: String
    public let pid: Int
    public let restarts: Int
    public let lastError: String
    public let manifest: Manifest
    private let enabled: Bool?

    public struct Manifest: Decodable, Sendable, Equatable {
        public let name: String
        public let version: String
        public let icon: String?
        public let contributes: Contributes
    }

    public struct Contributes: Decodable, Sendable, Equatable {
        public let sections: [Item]
        public let commands: [Item]
        public let screens: [Screen]
        public let shortcuts: [DeclaredShortcut]

        private enum CodingKeys: String, CodingKey {
            case sections, commands, screens, shortcuts
        }

        public init(from decoder: Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            sections = try container.decode([Item].self, forKey: .sections)
            commands = try container.decode([Item].self, forKey: .commands)
            screens = try container.decodeIfPresent([Screen].self, forKey: .screens) ?? []
            shortcuts = try container.decodeIfPresent([DeclaredShortcut].self, forKey: .shortcuts) ?? []
        }
    }

    public struct DeclaredShortcut: Decodable, Sendable, Equatable {
        public let keys: String
        public let action: String
        public let when: String?
    }

    public struct Screen: Decodable, Sendable, Equatable {
        public let id: String
    }

    public struct Item: Decodable, Sendable, Equatable {
        public let id: String
        public let title: String
        public let icon: String?
    }

    public var name: String {
        manifest.name.isEmpty ? id : manifest.name
    }

    public var stateLabel: String {
        switch state {
        case "backoff": "crashed, restarting"
        case "failed": "crashed"
        case "disabled": "off"
        default: state
        }
    }

    public var declaresSettings: Bool {
        manifest.contributes.screens.contains { $0.id == SettingsPage.slot(plugin: id) }
    }

    public static let shortcutGroupPrefix = "plugin."

    public var shortcuts: ShortcutGroup {
        ShortcutGroup(id: Self.shortcutGroupPrefix + id, title: name, shortcuts: manifest.contributes.shortcuts.enumerated().map { index, declared in
            Shortcut("\(id).\(index)", [declared.keys], declared.action, when: declared.when ?? "")
        })
    }

    public var healthy: Bool {
        state == "running"
    }

    public var isEnabled: Bool {
        enabled ?? true
    }
}
