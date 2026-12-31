import AppKit
import SwiftUI

import ClubmateKit

extension KeyboardShortcut {
    init(_ key: String) {
        let modifiers: [(String, String, EventModifiers)] = [("cmd+", "⌘", .command), ("ctrl+", "⌃", .control), ("opt+", "⌥", .option), ("shift+", "⇧", .shift)]
        let named: [String: KeyEquivalent] = [
            "return": .return, "tab": .tab, "space": .space, "delete": .delete, "esc": .escape,
            "left": .leftArrow, "right": .rightArrow, "up": .upArrow, "down": .downArrow,
        ]
        var rest = Substring(key)
        var flags: EventModifiers = []
        var matched = true
        while matched {
            matched = false
            for (name, glyph, flag) in modifiers {
                for prefix in [name, glyph] where rest.count > prefix.count && rest.hasPrefix(prefix) {
                    rest = rest.dropFirst(prefix.count)
                    flags.insert(flag)
                    matched = true
                }
            }
        }
        if let combo = KeyCombo(String(rest)), combo.isFunctionKey, let character = combo.characters.first {
            self.init(KeyEquivalent(character), modifiers: flags)
            return
        }
        if flags.contains(.shift), rest.count == 1, let first = rest.first, !first.isLetter, let shifted = KeyCombo("shift+" + rest)?.charactersIgnoringModifiers.first, shifted != first {
            self.init(KeyEquivalent(shifted), modifiers: flags)
            return
        }
        self.init(named[String(rest)] ?? KeyEquivalent(Character(rest.lowercased())), modifiers: flags)
    }
}

extension View {
    func keyboardShortcut(_ shortcut: Shortcut, key: String? = nil) -> some View {
        keyboardShortcut(key.map(KeyboardShortcut.init) ?? ShortcutOverrides.shared.keys(shortcut).first.map(KeyboardShortcut.init))
    }

    func keyboardShortcut(_ shortcut: Shortcut, slot: Int) -> some View {
        let keys = ShortcutOverrides.shared.keys(shortcut)
        return keyboardShortcut(slot < keys.count ? KeyboardShortcut(keys[slot]) : nil)
    }
}

extension ShortcutOverrides {
    func combos(_ key: String?, slot: String) -> [KeyCombo] {
        guard let key else { return [] }
        return pluginKeys(plugin: ShortcutCatalog.plugin(ofSlot: slot), key: key).compactMap(KeyCombo.init)
    }

    func label(_ key: String?, slot: String) -> String? {
        combos(key, slot: slot).first?.label
    }

    /// A chord ("gf") and a pair of keys ("⎋ ↩") are no single combo and stay as they are.
    func label(shown key: String?, slot: String) -> String? {
        guard let key else { return nil }
        let name = KeyEntryLabel.name(key)
        return KeyCombo(name) == nil ? key : label(name, slot: slot)
    }

    func label(_ entry: SDUIKeyEntry, slot: String) -> String? {
        KeyEntryLabel.text(entry.keys.compactMap { label($0, slot: slot) })
    }

    func label(_ shortcut: Shortcut) -> String? {
        keys(shortcut).first.map(Shortcut.label)
    }
}

@MainActor
enum MenuExtraKeys {
    private static var monitor: Any?

    static func install() {
        guard monitor == nil else { return }
        monitor = LocalEvents.monitor(.keyDown, fire)
    }

    private static func fire(_ event: NSEvent) -> Bool {
        guard !ShortcutOverrides.shared.recording else { return false }
        let flags = event.modifierFlags
        for item in ShortcutCatalog.menu where item.shortcut.id != AppShortcuts.fontIncrease.id {
            let keys = ShortcutOverrides.shared.keys(item.shortcut)
            guard let first = keys.first, let primary = KeyCombo(first) else { continue }
            let hidden = keys.dropFirst().compactMap(KeyCombo.init) + (primary.command && primary.option && foreign(event) ? [primary] : [])
            guard hidden.contains(where: { $0.matches(keyCode: event.keyCode, command: flags.contains(.command), control: flags.contains(.control), option: flags.contains(.option), shift: flags.contains(.shift)) }) else { continue }
            guard let menu = NSApp.mainMenu, let found = find(primary, in: menu) else { return false }
            let (owner, index) = found
            owner.update()
            guard owner.items[index].isEnabled else { return true }
            owner.performActionForItem(at: index)
            return true
        }
        return false
    }

    private static func foreign(_ event: NSEvent) -> Bool {
        event.charactersIgnoringModifiers?.contains { $0.isLetter && !$0.isASCII } == true
    }

    private static func find(_ combo: KeyCombo, in menu: NSMenu) -> (NSMenu, Int)? {
        for (index, item) in menu.items.enumerated() {
            if let submenu = item.submenu, let found = find(combo, in: submenu) { return found }
            guard !item.keyEquivalent.isEmpty else { continue }
            let mask = item.keyEquivalentModifierMask
            let key = normal(item.keyEquivalent.lowercased())
            let shift = mask.contains(.shift) || item.keyEquivalent.lowercased() != item.keyEquivalent
            guard key == base(combo), mask.contains(.command) == combo.command, mask.contains(.control) == combo.control, mask.contains(.option) == combo.option, shift == combo.shift else { continue }
            return (menu, index)
        }
        return nil
    }

    private static func base(_ combo: KeyCombo) -> String {
        let name = KeyCombo.name(keyCode: combo.keyCode, command: false, control: false, option: false, shift: false)
        return normal(name.flatMap(KeyCombo.init)?.characters.lowercased() ?? "")
    }

    private static func normal(_ key: String) -> String {
        key == "\u{7f}" ? "\u{8}" : key
    }
}
