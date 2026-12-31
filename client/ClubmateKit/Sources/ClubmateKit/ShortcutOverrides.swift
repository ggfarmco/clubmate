import Foundation
import Observation

public enum ShortcutLock: String, Equatable, Sendable {
    case macOS
    case standard
    case app
}

public enum ShortcutScope: Hashable, Sendable {
    case everywhere
    case context(String)

    public func overlaps(_ other: ShortcutScope) -> Bool {
        self == .everywhere || other == .everywhere || self == other
    }
}

public struct ShortcutEntry: Identifiable, Equatable, Sendable {
    public let id: String
    public let action: String
    public let defaults: [String]
    public let place: String
    public let scope: ShortcutScope
    public let lock: ShortcutLock?
    public let detail: String
    public let also: [String]

    public init(id: String, action: String, defaults: [String], place: String, scope: ShortcutScope, lock: ShortcutLock? = nil, detail: String = "", also: [String] = []) {
        self.id = id
        self.action = action
        self.defaults = defaults
        self.place = place
        self.scope = scope
        self.lock = lock
        self.detail = detail
        self.also = also
    }

    public var editable: Bool { lock == nil }

    /// The name the Settings rows show, short enough for one line. Help and search keep the action.
    public var shown: String { Self.short[id] ?? action }

    private static let short = [
        AppShortcuts.new.id: "New Session or Item",
        AppShortcuts.capture.id: "Quick Session",
        AppShortcuts.scratch.id: "Session and Editor",
        AppShortcuts.closeSession.id: "Close Session or Terminal",
        AppShortcuts.toggleSidebar.id: "Toggle Sidebar",
        AppShortcuts.fontIncrease.id: "Increase Font Size",
        AppShortcuts.fontDecrease.id: "Decrease Font Size",
        AppShortcuts.fontReset.id: "Reset Font Size",
        AppShortcuts.terminal.id: "Toggle Terminal",
        AppShortcuts.secondTerminal.id: "New Terminal",
        AppShortcuts.paneLeft.id: "Focus Left Pane",
        AppShortcuts.paneRight.id: "Focus Right Pane",
        AppShortcuts.keys.id: "Toggle Shortcuts",
        AppShortcuts.nextNeeds.id: "Next in Needs You",
        AppShortcuts.previousNeeds.id: "Previous in Needs You",
        AppShortcuts.decide.id: "Answer Requests",
        AppShortcuts.openItems.id: "Toggle Open Items",
        AppShortcuts.keepAwake.id: "Toggle Keep Awake",
    ]

    public var scopeLabel: String { scope == .everywhere ? "everywhere" : place }
}

public struct ShortcutSection: Identifiable, Equatable, Sendable {
    public let id: String
    public let title: String
    public let entries: [ShortcutEntry]
    public let locked: Bool

    public init(id: String, title: String, entries: [ShortcutEntry], locked: Bool = false) {
        self.id = id
        self.title = title
        self.entries = entries
        self.locked = locked
    }
}

public enum ShortcutCheck: Equatable, Sendable {
    case ok
    case refused(String)
    case conflict(ShortcutEntry)
}

public enum ShortcutCatalog {
    public static let menu: [(shortcut: Shortcut, place: String?)] = [
        (AppShortcuts.new, nil), (AppShortcuts.capture, nil), (AppShortcuts.newHomeTerminal, nil), (AppShortcuts.openFolder, nil), (AppShortcuts.openHome, nil),
        (AppShortcuts.openDoc, nil), (AppShortcuts.switchPopupFocus, "popup open"), (AppShortcuts.scratch, nil), (AppShortcuts.closeSession, nil), (AppShortcuts.closeWindow, nil),
        (AppShortcuts.palette, nil), (AppShortcuts.toggleChat, "chat sections"), (AppShortcuts.toggleSidebar, nil),
        (AppShortcuts.fontIncrease, "focused pane"), (AppShortcuts.fontDecrease, "focused pane"), (AppShortcuts.fontReset, "focused pane"),
        (AppShortcuts.nextWorkspace, nil), (AppShortcuts.previousWorkspace, nil),
        (AppShortcuts.terminal, nil), (AppShortcuts.secondTerminal, nil), (AppShortcuts.paneLeft, nil), (AppShortcuts.paneRight, nil), (AppShortcuts.keys, nil),
        (AppShortcuts.nextSession, nil), (AppShortcuts.previousSession, nil),
        (AppShortcuts.nextNeeds, nil), (AppShortcuts.previousNeeds, nil), (AppShortcuts.decide, nil), (AppShortcuts.openItems, nil),
        (AppShortcuts.workspaceSwitcher, nil), (AppShortcuts.notifications, nil), (AppShortcuts.keepAwake, nil),
    ]

    public static let coreDown: [Shortcut] = [AppShortcuts.retry, AppShortcuts.showLog]

    public static let macOS: [ShortcutEntry] = [
        fixed("app.close", AppShortcuts.close.action, ["cmd+w"]),
        fixed("macos.quit", "Quit Clubmate", ["cmd+q"]),
        fixed("macos.hide", "Hide Clubmate", ["cmd+h"]),
        fixed("macos.hide-others", "Hide Others", ["cmd+opt+h"]),
        fixed("macos.minimize", "Minimize the window", ["cmd+m"]),
        fixed("macos.settings", "Settings", ["cmd+,"]),
        fixed("macos.full-screen", "Enter Full Screen", ["ctrl+cmd+f"]),
        fixed("macos.cycle", "Next window", ["cmd+`"]),
        fixed("macos.edit", "Copy · cut · paste", ["cmd+c", "cmd+x", "cmd+v"]),
        fixed("macos.select-all", "Select all", ["cmd+a"]),
        fixed("macos.undo", "Undo · redo", ["cmd+z", "cmd+shift+z"]),
    ]

    static let macOSVerbs: [String: String] = [
        "⌘W": "hides or closes a pane", "⌘Q": "quits Clubmate", "⌘H": "hides Clubmate", "⌥⌘H": "hides the other apps",
        "⌘M": "minimizes the window", "⌘,": "opens Settings", "⌃⌘F": "enters full screen", "⌘`": "steps to the next window",
        "⌘C": "copies", "⌘X": "cuts", "⌘V": "pastes", "⌘A": "selects all", "⌘Z": "undoes", "⇧⌘Z": "redoes",
    ]

    static let standardVerbs: [String: String] = [
        "↑": "moves the selection in every pane", "↓": "moves the selection in every pane",
        "J": "moves the selection in every pane", "K": "moves the selection in every pane",
        "←": "folds in every tree", "→": "unfolds in every tree", "H": "folds in every tree", "L": "unfolds in every tree",
        "↩": "opens the selected item in every pane", "⎋": "goes back in every pane", "⇥": "moves the focus in every pane",
        "⌃J": "moves the selection from a text field", "⌃K": "moves the selection from a text field",
        "⌃H": "moves to the column on the left", "⌃L": "moves to the column on the right",
    ]

    public static let appHandledPlugins: Set<String> = ["agents"]

    static let ranges: [String: (keys: [String], scope: ShortcutScope)] = [
        AppShortcuts.dockSlot.id: ((1...9).map(AppShortcuts.dockSlot), .everywhere),
        AppShortcuts.jumpSession.id: ((1...9).map(AppShortcuts.jumpSession), .everywhere),
    ]

    public static func label(_ key: String) -> String {
        Shortcut.label(key)
    }

    public static func pluginEntryID(plugin: String, key: String) -> String {
        "plugin:\(plugin):\(key)"
    }

    public static func plugin(ofSlot slot: String) -> String {
        if ChatColumn.section(ofSlot: slot) != nil { return "agents" }
        if slot == ReviewSheet.slot { return EditorState.plugin }
        return slot.split(separator: ".", maxSplits: 1).first.map(String.init) ?? slot
    }

    public static func sections(plugins: [PluginStatus]) -> [ShortcutSection] {
        let menuIDs = Set(menu.map(\.shortcut.id) + coreDown.map(\.id) + ["app.close"])
        let app = menu.map { item in
            ShortcutEntry(id: item.shortcut.id, action: item.shortcut.action, defaults: item.shortcut.keys, place: item.place ?? "everywhere", scope: .everywhere, detail: item.shortcut.when)
        } + coreDown.map {
            ShortcutEntry(id: $0.id, action: $0.action, defaults: $0.keys, place: "core down", scope: .context("core"), detail: $0.when)
        }
        let pluginSections = plugins.sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }.compactMap { plugin -> ShortcutSection? in
            var seen = Set<String>()
            let entries = plugin.manifest.contributes.shortcuts.compactMap { declared -> ShortcutEntry? in
                guard seen.insert(declared.keys).inserted else { return nil }
                let fixed = appHandledPlugins.contains(plugin.id)
                let detail = [fixed ? "Fixed: the \(plugin.name) cards and composer read this key directly." : nil, declared.when].compactMap { $0 }.joined(separator: "\n")
                return ShortcutEntry(id: pluginEntryID(plugin: plugin.id, key: declared.keys), action: declared.action, defaults: [declared.keys], place: plugin.name.lowercased(), scope: .context(plugin.id), lock: lock(of: declared.keys) ?? (fixed ? .app : nil), detail: detail)
            }
            return entries.isEmpty ? nil : ShortcutSection(id: "plugin.\(plugin.id)", title: "\(plugin.name) · plugin", entries: entries)
        }
        let standard = AppShortcuts.groups.flatMap { group in
            group.shortcuts.filter { !menuIDs.contains($0.id) }.map { shortcut in
                ShortcutEntry(id: shortcut.id, action: shortcut.action, defaults: shortcut.keys, place: group.id == "app" ? (shortcut.when.isEmpty ? "everywhere" : shortcut.when.lowercased()) : group.title.lowercased(), scope: ranges[shortcut.id]?.scope ?? .context(group.id), lock: .standard, detail: shortcut.when, also: ranges[shortcut.id]?.keys ?? [])
            }
        }
        return [ShortcutSection(id: "app", title: "App · menu commands", entries: app + macOS)] + pluginSections
            + [ShortcutSection(id: "standard", title: "Standard keys · the same in every pane", entries: standard, locked: true)]
    }

    public static func refusal(_ key: String, scope: ShortcutScope) -> String? {
        guard let combo = KeyCombo(key) else { return "Clubmate can't use that key. Press another key." }
        if let verb = macOSVerbs[combo.label] { return "\(combo.label) \(verb) (macOS). Press another key." }
        if let verb = standardVerbs[combo.label] { return "\(combo.label) \(verb). Press another key." }
        if scope == .everywhere, !(combo.command || combo.control || combo.isFunctionKey) {
            return "A key that works everywhere needs ⌘ or ⌃. Press another key."
        }
        return nil
    }

    public static func lock(of key: String) -> ShortcutLock? {
        let label = label(key)
        if macOSVerbs[label] != nil { return .macOS }
        return standardVerbs[label] != nil ? .standard : nil
    }

    private static func fixed(_ id: String, _ action: String, _ keys: [String]) -> ShortcutEntry {
        ShortcutEntry(id: id, action: action, defaults: keys, place: "macOS", scope: .everywhere, lock: .macOS)
    }
}

@MainActor
@Observable
public final class ShortcutOverrides {
    public static let shared = ShortcutOverrides()

    public private(set) var changed: [String: [String]] {
        didSet { changed.isEmpty ? defaults.removeObject(forKey: Self.key) : defaults.set(changed, forKey: Self.key) }
    }
    public var ghosttyBinds: Set<String> = []
    @ObservationIgnored public var recording = false

    @ObservationIgnored private let defaults: UserDefaults

    private static let key = "shortcutOverrides"
    public static let maxKeys = 2

    public init(defaults: UserDefaults = TestMode.defaults) {
        self.defaults = defaults
        var saved = defaults.dictionary(forKey: Self.key) as? [String: [String]] ?? [:]
        let old = saved.removeValue(forKey: ShortcutCatalog.pluginEntryID(plugin: OldNeovim.id, key: ReviewSheet.sendKey))
        let now = ShortcutCatalog.pluginEntryID(plugin: EditorState.plugin, key: ReviewSheet.sendKey)
        if saved[now] == nil { saved[now] = old }
        changed = saved
    }

    public func keys(_ entry: ShortcutEntry) -> [String] {
        entry.editable ? changed[entry.id] ?? entry.defaults : entry.defaults
    }

    public func keys(_ shortcut: Shortcut) -> [String] {
        changed[shortcut.id] ?? shortcut.keys
    }

    public func pluginKeys(plugin: String, key: String) -> [String] {
        guard !ShortcutCatalog.appHandledPlugins.contains(plugin) else { return [key] }
        return changed[ShortcutCatalog.pluginEntryID(plugin: plugin, key: key)] ?? [key]
    }

    public func isChanged(_ entry: ShortcutEntry) -> Bool {
        entry.editable && changed[entry.id] != nil
    }

    public func check(_ key: String, at slot: Int, for entry: ShortcutEntry, in entries: [ShortcutEntry]) -> ShortcutCheck {
        if let refusal = ShortcutCatalog.refusal(key, scope: entry.scope) { return .refused(refusal) }
        let label = ShortcutCatalog.label(key)
        if keys(entry).enumerated().contains(where: { $0.offset != slot && ShortcutCatalog.label($0.element) == label }) {
            return .refused("\(label) is already a key of this action. Press another key.")
        }
        guard let other = owner(of: label, except: entry, in: entries) else { return .ok }
        if !other.editable { return .refused("\(label) is \(other.action) (\(other.scopeLabel)), a fixed key. Press another key.") }
        return .conflict(other)
    }

    public func owner(of label: String, except entry: ShortcutEntry, in entries: [ShortcutEntry]) -> ShortcutEntry? {
        let ownDefault = entry.defaults.contains { ShortcutCatalog.label($0) == label }
        return entries.first { other in
            guard other.id != entry.id, other.scope.overlaps(entry.scope), labels(other).contains(label) else { return false }
            return !(ownDefault && other.defaults.contains { ShortcutCatalog.label($0) == label })
        }
    }

    private func labels(_ entry: ShortcutEntry) -> [String] {
        (keys(entry) + entry.also).map(ShortcutCatalog.label)
    }

    public func set(_ key: String?, at slot: Int, for entry: ShortcutEntry) {
        var list = keys(entry)
        switch key {
        case let key? where slot < list.count: list[slot] = key
        case let key?: list.append(key)
        case nil where slot < list.count: list.remove(at: slot)
        case nil: break
        }
        store(Array(list.prefix(Self.maxKeys)), for: entry)
    }

    public func replace(_ key: String, at slot: Int, for entry: ShortcutEntry, taking other: ShortcutEntry) {
        let label = ShortcutCatalog.label(key)
        store(keys(other).filter { ShortcutCatalog.label($0) != label }, for: other)
        set(key, at: slot, for: entry)
    }

    public func reset(_ entry: ShortcutEntry, taking others: [ShortcutEntry] = []) {
        for other in others {
            let taken = Set(entry.defaults.map(ShortcutCatalog.label))
            store(keys(other).filter { !taken.contains(ShortcutCatalog.label($0)) }, for: other)
        }
        changed[entry.id] = nil
    }

    public func resetAll() {
        changed = [:]
    }

    public func using(_ key: String, in entries: [ShortcutEntry]) -> [ShortcutEntry] {
        let label = ShortcutCatalog.label(key)
        return entries.filter { labels($0).contains(label) }
    }

    private func store(_ list: [String], for entry: ShortcutEntry) {
        changed[entry.id] = list == entry.defaults ? nil : list
    }
}

public enum GhosttyKeybinds {
    public static func labels(in text: String) -> Set<String> {
        let modifiers = ["super": "cmd", "cmd": "cmd", "command": "cmd", "ctrl": "ctrl", "control": "ctrl", "alt": "opt", "opt": "opt", "option": "opt", "shift": "shift"]
        let names = ["arrow_up": "up", "arrow_down": "down", "arrow_left": "left", "arrow_right": "right", "enter": "return", "escape": "esc", "backspace": "delete", "equal": "=", "minus": "-", "comma": ",", "period": ".", "slash": "/", "backslash": "\\", "grave_accent": "`", "semicolon": ";", "left_bracket": "[", "right_bracket": "]"]
        var labels = Set<String>()
        for line in text.split(whereSeparator: \.isNewline) {
            let parts = line.split(separator: "=", maxSplits: 1)
            guard parts.count == 2, parts[0].trimmingCharacters(in: .whitespaces) == "keybind" else { continue }
            var trigger = parts[1].trimmingCharacters(in: .whitespaces)
            while let colon = trigger.firstIndex(of: ":"), ["global", "all", "unconsumed", "performable"].contains(String(trigger[..<colon])) {
                trigger = String(trigger[trigger.index(after: colon)...])
            }
            let chars = Array(trigger)
            guard let split = chars.indices.dropFirst().first(where: { chars[$0] == "=" && chars[$0 - 1] != "+" }) else { continue }
            let eq = trigger.index(trigger.startIndex, offsetBy: split)
            guard !trigger[..<eq].contains(">") else { continue }
            let keys = trigger[..<eq].lowercased().split(separator: "+", omittingEmptySubsequences: false).map(String.init)
            guard let last = keys.last, !last.isEmpty else { continue }
            let mods = keys.dropLast().compactMap { modifiers[$0] }
            guard mods.count == keys.count - 1, let combo = KeyCombo((mods + [names[last] ?? last]).joined(separator: "+")) else { continue }
            labels.insert(combo.label)
        }
        return labels
    }
}
