import Foundation

public enum NativeSetting: String, CaseIterable, Sendable {
    case name
    case colour
    case titleBar
    case notifications
    case claudeConnection
    case claudeHooks
    case neovim
    case neovimImport
    case terminalConfig
    case ghosttyImport
    case defaultEditor
    case sidebarSide
    case interfaceFont
    case fallbackFont
    case terminalsFont
    case anotherPlugin
    case resetFonts
    case spelling
    case allowDevices
    case pairDevice
    case pairedDevices
    case relay
    case relayKey

    public static let pluginFonts = "Plugin fonts"

    public var anchor: String { "native/\(rawValue)" }

    public var page: SettingsPage {
        switch self {
        case .name, .colour, .titleBar, .notifications: .thisMac
        case .claudeConnection, .claudeHooks: .agents
        case .neovim, .neovimImport, .terminalConfig, .ghosttyImport, .defaultEditor: .code
        case .sidebarSide, .interfaceFont, .fallbackFont, .terminalsFont, .anotherPlugin, .resetFonts, .spelling: .text
        case .allowDevices, .pairDevice, .pairedDevices, .relay, .relayKey: .phone
        }
    }

    public var group: String? {
        switch self {
        case .claudeConnection, .claudeHooks: "Claude Code"
        case .anotherPlugin, .resetFonts: Self.pluginFonts
        case .spelling: "Typing"
        case .relay, .relayKey: "Relay"
        default: nil
        }
    }

    public var title: String {
        switch self {
        case .name: "Name"
        case .colour: "Colour"
        case .titleBar: "Title bar"
        case .notifications: "Notifications"
        case .claudeConnection: "Connection"
        case .claudeHooks: "Notification hooks"
        case .neovim: "Neovim"
        case .neovimImport: "Neovim config"
        case .terminalConfig: "Terminal config file"
        case .ghosttyImport: "Import from Ghostty"
        case .defaultEditor: "Default editor"
        case .sidebarSide: "Sidebar side"
        case .interfaceFont: "Interface font"
        case .fallbackFont: "Fallback"
        case .terminalsFont: "Terminals font"
        case .anotherPlugin: "Another plugin"
        case .resetFonts: "Every plugin on the interface font"
        case .spelling: "Autocorrect keeps"
        case .allowDevices: "Allow companion devices"
        case .pairDevice: "Pair a device"
        case .pairedDevices: "Paired devices"
        case .relay: "Connect through Clubmate relay"
        case .relayKey: "Relay key"
        }
    }

    public var caption: String {
        switch self {
        case .name: "Shown on your iPhone and iPad and in their notifications."
        case .notifications: "Clubmate can’t show banners until you allow them. They are off in System Settings."
        case .neovim: "Built in. Opens files, and reviews diffs with line comments."
        case .neovimImport: "Brings your keys and plugins in. An agent does it in a session you can watch."
        case .terminalConfig: "Clubmate’s own Ghostty config; ~/.config/ghostty is not read."
        case .ghosttyImport: "Copies ~/.config/ghostty/config, except its theme and colours."
        case .defaultEditor: "Files you open from a chat, a link or the palette open here."
        case .terminalsFont: "Terminals, Neovim, code and diffs."
        case .spelling: "Words autocorrect never replaces. Ignore Spelling in a field’s menu adds a word here."
        case .pairDevice: "Shows a code to scan with Clubmate on your iPhone or iPad."
        case .relay: "Phones reach this Mac through Clubmate’s relay when Tailscale can’t. End‑to‑end encrypted."
        default: ""
        }
    }

    public var keywords: [String] {
        switch self {
        case .name: ["computer name"]
        case .colour: ["color", "identity"]
        case .titleBar: ["workspace pill"]
        case .claudeHooks: ["copy hooks", "settings.json"]
        case .neovim: ["nvim", "editor", "editors"]
        case .neovimImport: ["nvim import"]
        case .terminalConfig: ["ghostty config", "reload"]
        case .interfaceFont: ["font size", "appearance", "general font"]
        case .fallbackFont: ["interface font fallback", "cyrillic"]
        case .terminalsFont: ["terminal font size", "monospaced", "code font"]
        case .sidebarSide: ["layout", "left", "right"]
        case .anotherPlugin: ["plugin font"]
        case .resetFonts: ["reset all fonts"]
        case .spelling: ["spelling", "typing", "dictionary"]
        case .pairDevice: ["Remote", "Pair Device…", "QR code", "scan"]
        case .pairedDevices: ["revoke", "remove a device"]
        case .relay: ["tailscale", "tunnel"]
        default: []
        }
    }

    public var safe: Bool {
        switch self {
        case .claudeConnection, .neovim, .neovimImport, .ghosttyImport, .allowDevices, .relay, .relayKey, .resetFonts: false
        default: true
        }
    }
}

public struct NativeSettingsState: Equatable, Sendable {
    public var hidden: Set<NativeSetting>
    public var captions: [NativeSetting: String]
    public var values: [NativeSetting: String]

    public init(hidden: Set<NativeSetting> = [], captions: [NativeSetting: String] = [:], values: [NativeSetting: String] = [:]) {
        self.hidden = hidden
        self.captions = captions
        self.values = values
    }

    public func shows(_ setting: NativeSetting) -> Bool {
        !hidden.contains(setting)
    }

    public func caption(_ setting: NativeSetting) -> String {
        captions[setting] ?? setting.caption
    }
}
