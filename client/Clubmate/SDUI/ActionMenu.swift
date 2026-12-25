import AppKit
import SwiftUI

import ClubmateKit

struct ActionMenuEntry {
    let title: String
    var detail: String?
    var icon: String?
    var checked: Bool?
    var group: String?
    var combo: KeyCombo?
    var enabled = true
    var destructive = false
    let run: () -> Void

    @MainActor
    init(_ press: ButtonPress) {
        let node = press.node
        let words = node.menuWords
        title = press.loading ?? words?.label ?? node.string("label") ?? ""
        detail = words?.detail
        icon = node.string("icon")
        checked = words?.checked
        group = words?.group
        combo = press.combo ?? ShortcutOverrides.shared.combos(node.string("hint"), slot: press.dispatch.slot).first
        enabled = !press.disabled
        destructive = node.string("variant") == "danger"
        run = press.click
    }

    var layout: LayoutMenuItem {
        LayoutMenuItem(title: [title, detail].compactMap(\.self).joined(separator: " · "), enabled: enabled, destructive: destructive, checked: checked, key: combo?.label)
    }
}

@MainActor
enum ActionMenu {
    private static let gap: CGFloat = 4

    static func popUp(_ entries: [ActionMenuEntry], at anchor: NSView?, dark: Bool) {
        guard let anchor, anchor.window != nil, !entries.isEmpty else { return }
        let menu = NSMenu()
        menu.autoenablesItems = false
        menu.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        for (index, group) in entries.menuGroups(\.group).enumerated() {
            if index > 0 { menu.addItem(.separator()) }
            group.forEach { menu.addItem(item($0)) }
        }
        let below = anchor.isFlipped ? anchor.bounds.maxY + gap : anchor.bounds.minY - gap
        menu.popUp(positioning: nil, at: NSPoint(x: anchor.bounds.maxX - menu.size.width, y: below), in: anchor)
    }

    private static func item(_ entry: ActionMenuEntry) -> NSMenuItem {
        let item = NSMenuItem(title: entry.title, action: #selector(RowMenuTarget.fire(_:)), keyEquivalent: "")
        let target = RowMenuTarget(entry.run)
        item.target = target
        item.representedObject = target
        item.isEnabled = entry.enabled
        item.subtitle = entry.detail
        item.image = entry.icon.flatMap { NSImage(systemSymbolName: SymbolName.resolve($0), accessibilityDescription: nil) }
        item.state = entry.checked == true ? .on : .off
        if let key = entry.combo.flatMap(shortcut) {
            item.keyEquivalent = String(key.key.character)
            item.keyEquivalentModifierMask = NSEvent.ModifierFlags(key.modifiers)
        }
        return item
    }

    private static func shortcut(_ combo: KeyCombo) -> KeyboardShortcut? {
        KeyCombo.name(keyCode: combo.keyCode, command: combo.command, control: combo.control, option: combo.option, shift: combo.shift).map { KeyboardShortcut($0) }
    }
}

private extension NSEvent.ModifierFlags {
    init(_ modifiers: SwiftUI.EventModifiers) {
        self = []
        if modifiers.contains(.command) { insert(.command) }
        if modifiers.contains(.option) { insert(.option) }
        if modifiers.contains(.control) { insert(.control) }
        if modifiers.contains(.shift) { insert(.shift) }
    }
}

struct ActionMenuButton: View {
    let entries: [ActionMenuEntry]

    @State private var anchor = RowMenuAnchor()
    @State private var hovering = false
    @State private var keyboardFocus = false
    @FocusState private var focused: Bool
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: open) {
            Image(systemName: "ellipsis")
                .font(theme.ui)
                .foregroundStyle(hovering ? theme.foreground : theme.text2)
                .frame(width: theme.control, height: theme.control)
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.hover : .clear))
                .overlay {
                    if keyboardFocus && focused {
                        RoundedRectangle(cornerRadius: theme.radius.m + ButtonNodeView.ringGap)
                            .stroke(theme.accent, lineWidth: theme.focusRing)
                            .padding(-ButtonNodeView.ringGap)
                    }
                }
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .background(RowMenuAnchorView(anchor: anchor))
        .focusable(interactions: .activate)
        .focusEffectDisabled()
        .focused($focused)
        .onChange(of: focused) { _, now in
            keyboardFocus = now && !ButtonNodeView.mouseEvents.contains(NSApp.currentEvent?.type ?? .keyDown)
        }
        .onKeyPress(keys: [.space, .return, .downArrow]) { _ in
            open()
            return .handled
        }
        .onHover { hovering = $0 }
        .help("More actions")
        .accessibilityLabel("More actions")
    }

    private func open() {
        let entries = entries
        let anchor = anchor
        let dark = theme.isDark
        DispatchQueue.main.async { ActionMenu.popUp(entries, at: anchor.view, dark: dark) }
    }
}
