import SwiftUI

import CompanionKit

private extension KeyboardShortcut {
    static let named: [String: KeyEquivalent] = [
        "return": .return, "tab": .tab, "space": .space, "delete": .delete, "esc": .escape, "left": .leftArrow, "right": .rightArrow, "up": .upArrow, "down": .downArrow,
    ]

    init?(combo: String) {
        guard let known = KeyCombo(combo), let name = combo.lowercased().split(separator: "+").last.map(String.init), let key = Self.named[name] ?? (name.count == 1 ? name.first.map { KeyEquivalent($0) } : nil) else { return nil }
        let flags: [(Bool, EventModifiers)] = [(known.command, .command), (known.control, .control), (known.option, .option), (known.shift, .shift)]
        self.init(key, modifiers: flags.reduce(into: []) { if $1.0 { $0.insert($1.1) } })
    }
}

extension View {
    @ViewBuilder
    func comboShortcut(_ combo: String?) -> some View {
        if let shortcut = combo.flatMap(KeyboardShortcut.init(combo:)) {
            keyboardShortcut(shortcut)
        } else {
            self
        }
    }
}

struct PageShortcuts: View {
    let node: SDUINode
    let context: SDUIContext

    private struct Row: Identifiable {
        let id: String
        let label: String
    }

    private var rows: [Row] {
        let pressed = Set(node.props["keys"]?.arrayValue?.compactMap(\.stringValue) ?? [])
        return node.keyEntries().flatMap { entry in entry.keys.filter(pressed.contains).map { Row(id: $0, label: entry.label) } }
    }

    var body: some View {
        ZStack {
            ForEach(rows) { row in
                Button(row.label.prefix(1).uppercased() + row.label.dropFirst()) {
                    guard let action = node.string("action") else { return }
                    context.run { await $0.fire(node, .named(action, .string(row.id))) }
                }
                .comboShortcut(row.id)
            }
        }
        .opacity(0)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}
