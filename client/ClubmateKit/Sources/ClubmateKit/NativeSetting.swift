import Foundation

public enum NativeSetting: String, CaseIterable, Sendable {
    case name
    case colour
    case titleBar
    case notifications
    case neovim
    case neovimImport
    case terminalConfig
    case ghosttyImport
    case sidebarSide
    case interfaceFont
    case fallbackFont
    case terminalsFont
    case anotherPlugin
    case resetFonts
    case spelling
    case allowDevices
    case openInvitation
    case pairDevice
    case pairedDevices
    case usedComputers
    case relay
    case relayKey

    public static let pluginFonts = "Plugin fonts"

    public var anchor: String { "native/\(rawValue)" }

    public var page: SettingsPage {
        switch self {
        case .name, .colour, .titleBar, .notifications: .thisMac
        case .neovim, .neovimImport, .terminalConfig, .ghosttyImport: .code
        case .sidebarSide, .interfaceFont, .fallbackFont, .terminalsFont, .anotherPlugin, .resetFonts, .spelling: .text
        case .allowDevices, .openInvitation, .pairDevice, .pairedDevices, .usedComputers, .relay, .relayKey: .phone
        }
    }

    public var group: String? {
        switch self {
        case .anotherPlugin, .resetFonts: Self.pluginFonts
        case .spelling: "Typing"
        case .relay, .relayKey: "Relay"
        case .allowDevices: SettingsPage.thisMac.title
        default: nil
        }
    }

    public var title: String {
        switch self {
        case .name: "Name"
        case .colour: "Colour"
        case .titleBar: "Title bar"
        case .notifications: "Notifications"
        case .neovim: "Neovim"
        case .neovimImport: "Neovim config"
        case .terminalConfig: "Terminal config file"
        case .ghosttyImport: "Import from Ghostty"
        case .sidebarSide: "Sidebar side"
        case .interfaceFont: "Interface font"
        case .fallbackFont: "Fallback"
        case .terminalsFont: "Terminals font"
        case .anotherPlugin: "Another plugin"
        case .resetFonts: "Every plugin on the interface font"
        case .spelling: "Autocorrect keeps"
        case .allowDevices: "Allow connections to this Mac"
        case .openInvitation: "Open invitation"
        case .pairDevice: "Invite my device"
        case .pairedDevices: "Who can use this Mac"
        case .usedComputers: "Computers I use from this Mac"
        case .relay: "Connect through Clubmate relay"
        case .relayKey: "Relay key"
        }
    }

    public var caption: String {
        switch self {
        case .name: "Shown on your iPhone and iPad and in their notifications."
        case .notifications: "Clubmate can’t show banners until you allow them. They are off in System Settings."
        case .neovim: "The editor that comes with Clubmate."
        case .neovimImport: "Brings your keys and plugins in. An agent does it in a session you can watch."
        case .terminalConfig: "Clubmate’s own Ghostty config; ~/.config/ghostty is not read."
        case .ghosttyImport: "Copies ~/.config/ghostty/config, except its theme and colours."
        case .terminalsFont: "Terminals, Neovim, code and diffs."
        case .spelling: "Words autocorrect never replaces. Ignore Spelling in a field’s menu adds a word here."
        case .allowDevices: "Your other devices."
        case .openInvitation: "Connects this Mac to another computer."
        case .pairDevice: "Makes a private invitation for your own phone, iPad or computer."
        case .relay: "Phones reach this Mac through Clubmate’s relay when Tailscale can’t. End‑to‑end encrypted."
        default: ""
        }
    }

    public var keywords: [String] {
        switch self {
        case .name: ["computer name"]
        case .colour: ["color", "identity"]
        case .titleBar: ["workspace pill"]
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
        case .allowDevices: ["companion devices", "https", "tailscale"]
        case .openInvitation: ["connect", "join", "link", "computer", "server"]
        case .pairDevice: ["Remote", "Pair a device", "iPhone", "iPad", "QR code", "scan"]
        case .pairedDevices: ["paired devices", "revoke", "remove a device"]
        case .usedComputers: ["disconnect", "server", "remote computer"]
        case .relay: ["tailscale", "tunnel"]
        default: []
        }
    }

    public var safe: Bool {
        switch self {
        case .neovim, .neovimImport, .ghosttyImport, .allowDevices, .relay, .relayKey, .resetFonts: false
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
