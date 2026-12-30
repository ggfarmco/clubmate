import AppKit
import SwiftUI

import ClubmateKit

final class RowMenuAnchor {
    weak var view: NSView?
}

final class RowMenuAnchorNSView: NSView {
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
}

struct RowMenuAnchorView: NSViewRepresentable {
    let anchor: RowMenuAnchor

    func makeNSView(context: Context) -> NSView {
        let view = RowMenuAnchorNSView()
        anchor.view = view
        return view
    }

    func updateNSView(_ view: NSView, context: Context) {
        anchor.view = view
    }
}

@MainActor
enum RowMenu {
    static let key = "m"

    static func popUp(_ entries: [SDUIMenuEntry], at anchor: NSView?, theme: Theme, slot: String, choose: @escaping (SDUIMenuEntry) -> Void) {
        guard let anchor, anchor.window != nil, !entries.isEmpty else { return }
        let menu = menu(entries, danger: NSColor(theme.dangerInk), slot: slot, choose: choose)
        menu.appearance = NSAppearance(named: theme.isDark ? .darkAqua : .aqua)
        menu.popUp(positioning: nil, at: NSPoint(x: 0, y: anchor.isFlipped ? anchor.bounds.maxY : anchor.bounds.minY), in: anchor)
    }

    private static func menu(_ entries: [SDUIMenuEntry], danger: NSColor, slot: String, choose: @escaping (SDUIMenuEntry) -> Void) -> NSMenu {
        let menu = NSMenu()
        menu.autoenablesItems = false
        for (index, entry) in entries.enumerated() {
            if index > 0, entry.ruled { menu.addItem(.separator()) }
            let item = NSMenuItem(title: entry.label, action: nil, keyEquivalent: "")
            if entry.children.isEmpty {
                let target = RowMenuTarget { choose(entry) }
                item.action = #selector(RowMenuTarget.fire(_:))
                item.target = target
                item.representedObject = target
            } else {
                item.submenu = Self.menu(entry.children, danger: danger, slot: slot, choose: choose)
            }
            item.isEnabled = !entry.disabled
            item.subtitle = entry.detail
            entry.combos(slot: slot).first.map(item.show)
            if entry.red { item.attributedTitle = NSAttributedString(string: entry.label, attributes: [.foregroundColor: danger]) }
            menu.addItem(item)
        }
        return menu
    }
}

struct RowMenuItems: View {
    let entries: [SDUIMenuEntry]
    let slot: String
    let choose: (SDUIMenuEntry) -> Void

    var body: some View {
        ForEach(Array(entries.enumerated()), id: \.element.id) { index, entry in
            if index > 0, entry.ruled { Divider() }
            Group {
                if entry.children.isEmpty {
                    Button(role: entry.red ? .destructive : nil) { choose(entry) } label: {
                        Text(entry.label)
                        if let detail = entry.detail { Text(detail) }
                    }
                    .keyboardShortcut(entry.combos(slot: slot).first?.shortcut)
                } else {
                    Menu(entry.label) { RowMenuItems(entries: entry.children, slot: slot, choose: choose) }
                }
            }
            .disabled(entry.disabled)
        }
    }
}

extension SDUIMenuEntry {
    @MainActor
    func combos(slot: String) -> [KeyCombo] {
        combo ? ShortcutOverrides.shared.combos(key, slot: slot) : key.flatMap(KeyCombo.init).map { [$0] } ?? []
    }

    var layout: LayoutMenuItem {
        LayoutMenuItem(title: [label, detail].compactMap(\.self).joined(separator: " · "), enabled: !disabled, destructive: red, children: children.isEmpty ? nil : children.map(\.layout), key: key.flatMap(KeyCombo.init)?.label)
    }
}

final class RowMenuTarget: NSObject {
    let action: () -> Void

    init(_ action: @escaping () -> Void) {
        self.action = action
    }

    @objc func fire(_ sender: Any?) {
        action()
    }
}
