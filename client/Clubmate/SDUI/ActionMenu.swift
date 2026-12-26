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

    init(_ title: String, icon: String, run: @escaping () -> Void) {
        self.title = title
        self.icon = icon
        self.run = run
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
        entry.combo.map(item.show)
        return item
    }
}

extension NSMenuItem {
    func show(_ combo: KeyCombo) {
        guard let key = combo.shortcut else { return }
        keyEquivalent = String(key.key.character)
        keyEquivalentModifierMask = NSEvent.ModifierFlags(key.modifiers)
    }
}

extension KeyCombo {
    var shortcut: KeyboardShortcut? {
        KeyCombo.name(keyCode: keyCode, command: command, control: control, option: option, shift: shift).map { KeyboardShortcut($0) }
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

struct MenuButton<Label: View>: View {
    let open: (NSView?) -> Void
    @ViewBuilder let label: (_ hovering: Bool) -> Label

    @State private var anchor = RowMenuAnchor()
    @State private var hovering = false
    @State private var keyboardFocus = false
    @FocusState private var focused: Bool
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: show) {
            label(hovering)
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
            show()
            return .handled
        }
        .onHover { hovering = $0 }
    }

    private func show() {
        let open = open
        let anchor = anchor
        DispatchQueue.main.async { open(anchor.view) }
    }
}

struct ActionMenuButton: View {
    let entries: [ActionMenuEntry]

    @Environment(\.theme) private var theme

    var body: some View {
        MenuButton { ActionMenu.popUp(entries, at: $0, dark: theme.isDark) } label: { hovering in
            Image(systemName: "ellipsis")
                .font(theme.ui)
                .foregroundStyle(hovering ? theme.foreground : theme.text2)
                .frame(width: theme.control, height: theme.control)
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.hover : .clear))
        }
        .help("More actions")
        .accessibilityLabel("More actions")
    }
}
