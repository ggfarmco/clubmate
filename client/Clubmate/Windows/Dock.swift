import SwiftUI

import ClubmateKit

struct Dock: View {
    let plugins: [SectionInfo]
    let dock: DockState
    let picked: String?
    var attention: Set<String> = []
    let width: CGFloat
    let workspace: DockWorkspace
    let pick: (String) -> Void
    let update: (DockState) -> Void
    let act: (DockWorkspace.Action) -> Void

    @Environment(\.theme) private var theme

    private struct Slots {
        var shown: [String]
        var overflow: [String]
    }

    var body: some View {
        let order = plugins.map(\.id)
        let slots = slots(order)
        HStack(spacing: 2) {
            DockSwitcher(workspace: workspace, waiting: slots.overflow.contains { attention.contains($0) && !slots.shown.contains($0) }, room: name) { menu(slots.overflow, keys: DockModel.keys(order)) }
                .testMenu("dock.switcher", layout(slots.overflow, keys: DockModel.keys(order)))
            ForEach(slots.shown, id: \.self) { id in
                if let plugin = plugin(id) {
                    DockSlot(plugin: plugin, picked: id == picked, attention: attention.contains(id), key: order.firstIndex(of: id).flatMap { $0 < 9 ? $0 + 1 : nil }) { pick(id) }
                        .environment(\.sduiParent, "dock")
                        .contextMenu {
                            if !dock.more.contains(id) {
                                Button("Move to More") { update(DockModel.moveToMore(id, in: dock)) }
                            }
                        }
                }
            }
        }
        .padding(.horizontal, 6)
        .fixedSize()
        .frame(height: DockModel.height)
        .background(WindowDragArea())
        .testNode("dock", role: "dock")
    }

    private var fixed: Double {
        Double(DockText.fixed(workspace, theme: theme))
    }

    private var name: CGFloat {
        min(DockText.width(workspace.title, theme: theme), DockText.longest(theme, remote: workspace.computer != nil))
    }

    private func slots(_ order: [String]) -> Slots {
        let split = { (width: Double) in
            Slots(
                shown: DockModel.visible(order: order, more: dock.more, width: width, name: Double(name), fixed: fixed),
                overflow: DockModel.overflow(order: order, more: dock.more, width: width, name: Double(name), fixed: fixed)
            )
        }
        let slots = split(Double(width))
        guard let picked, slots.overflow.contains(picked) else { return slots }
        let narrow = split(Double(width) - DockModel.slot)
        return Slots(shown: narrow.shown + [picked], overflow: narrow.overflow)
    }

    @ViewBuilder private func menu(_ overflow: [String], keys: [String: String]) -> some View {
        Button { act(.home) } label: { Label("Home", systemImage: "house") }
        Button { act(.start) } label: { Label("Start", systemImage: "sparkles") }
        Divider()
        ForEach(workspace.open) { open in
            Toggle(isOn: Binding { open.current } set: { _ in if !open.current { act(.open(open.id)) } }) {
                if let symbol = open.symbol { Label(open.name, systemImage: symbol) } else { Text(open.name) }
                if let detail = open.detail { Text(detail) }
            }
        }
        Button("All workspaces") { act(.all) }
        Divider()
        Button("New workspace") { act(.new) }
        Button("Workspace settings") { act(.settings) }
        if !overflow.isEmpty {
            Divider()
            Menu("More") { more(overflow, keys: keys) }
        }
    }

    @ViewBuilder private func more(_ overflow: [String], keys: [String: String]) -> some View {
        ForEach(overflow, id: \.self) { id in
            if let plugin = plugin(id) {
                Button { pick(id) } label: {
                    Label(plugin.title, systemImage: id == picked ? "checkmark" : SymbolName.resolve(plugin.icon, fallback: "square.grid.2x2"))
                    if attention.contains(id) { Text("needs you") }
                }
                .keyboardShortcut(keys[id].map { KeyboardShortcut($0) })
            }
        }
        let hidden = overflow.filter(dock.more.contains)
        if !hidden.isEmpty {
            Divider()
            Menu("Show in dock") {
                ForEach(hidden, id: \.self) { id in
                    Button(plugin(id)?.title ?? id) { update(DockModel.showInDock(id, in: dock, width: Double(width), name: Double(name), fixed: fixed)) }
                }
            }
        }
    }

    private func layout(_ overflow: [String], keys: [String: String]) -> [LayoutMenuItem] {
        [LayoutMenuItem(title: "Home"), LayoutMenuItem(title: "Start")]
            + workspace.open.map { LayoutMenuItem(title: [$0.name, $0.detail].compactMap(\.self).joined(separator: " · "), checked: $0.current) }
            + [LayoutMenuItem(title: "All workspaces"), LayoutMenuItem(title: "New workspace"), LayoutMenuItem(title: "Workspace settings")]
            + overflow.map { LayoutMenuItem(title: "More › \(plugin($0)?.title ?? $0)", checked: $0 == picked, key: keys[$0]) }
            + overflow.filter(dock.more.contains).map { LayoutMenuItem(title: "More › Show in dock › \(plugin($0)?.title ?? $0)") }
    }

    private func plugin(_ id: String) -> SectionInfo? {
        plugins.first { $0.id == id }
    }
}

struct DockWorkspace: Equatable {
    enum Action {
        case home, start, all, new, settings
        case open(String)
    }

    struct Open: Equatable, Identifiable {
        let id: String
        let name: String
        /// The glyph of the other computer. Nil on this Mac.
        let symbol: String?
        let needYou: Int
        let running: Int
        let current: Bool

        var detail: String? {
            if needYou > 0 { return StatusLine.needsLabel(needYou) }
            return running > 0 ? "\(running) run" : nil
        }
    }

    var name: String
    /// Nil on this Mac.
    var computer: PlaceComputer?
    var dot: String?
    var open: [Open] = []

    /// It says the computer too, so it needs more room.
    var title: String { [name, computer?.name].compactMap(\.self).joined(separator: PlaceComputer.separator) }
}

extension DockModel {
    static let height: CGFloat = 28
}

struct DockSwitcher<Items: View>: View {
    let workspace: DockWorkspace
    let waiting: Bool
    let room: CGFloat
    @ViewBuilder let items: Items

    @State private var hovering = false
    @Environment(\.theme) private var theme

    private func cut(_ name: String, to room: CGFloat) -> String {
        DockModel.cut(name) { DockText.width($0, theme: theme) <= room }
    }

    /// With little room the longer name is cut first, then both, so each can be told.
    private var label: Text {
        guard let computer = workspace.computer else { return Text(cut(workspace.name, to: room)).foregroundStyle(theme.foreground) }
        var name = workspace.name, place = computer.name
        if DockText.width(workspace.title, theme: theme) > room {
            let both = room - DockText.width(PlaceComputer.separator, theme: theme)
            let own = DockText.width(name, theme: theme), far = DockText.width(place, theme: theme)
            name = cut(name, to: max(both / 2, both - far))
            place = cut(place, to: max(both / 2, both - own))
        }
        return Text(name).foregroundStyle(theme.foreground)
            + Text(PlaceComputer.separator).foregroundStyle(theme.muted)
            + Text(place).foregroundStyle(theme.text2)
    }

    private var help: String {
        var lines = [workspace.title]
        if waiting { lines.append("A section in More needs you") }
        lines.append("All workspaces \(ShortcutOverrides.shared.label(AppShortcuts.workspaceSwitcher) ?? "⌃⌘W")")
        return lines.joined(separator: "\n")
    }

    var body: some View {
        Menu { items } label: {
            HStack(spacing: theme.spacing.s) {
                if let dot = workspace.dot { MacDot(colour: dot) }
                if let computer = workspace.computer { ComputerGlyph(computer: computer, size: DockText.glyph(theme)) }
                label
                    .lineLimit(1)
                    .fixedSize()
                    .overlay(alignment: .topTrailing) {
                        if waiting { AttentionDot().offset(x: 5, y: -2) }
                    }
                Image(systemName: "chevron.down")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(theme.muted)
                    .frame(width: DockText.chevron)
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .padding(.horizontal, theme.spacing.m)
            .frame(height: 28, alignment: .leading)
            .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(hovering ? theme.hover : .clear))
            .contentShape(Rectangle())
        }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .fixedSize()
        .onHover { hovering = $0 }
        .help(help)
        .accessibilityLabel((["Workspace", workspace.title] + (waiting ? ["a section in More needs you"] : [])).joined(separator: ", "))
    }
}

@MainActor
enum DockText {
    static let chevron: CGFloat = 10
    private static let cells = 12

    static func glyph(_ theme: Theme) -> CGFloat { theme.uiSize }

    static func width(_ s: String, theme: Theme) -> CGFloat {
        TextLines.width(s, font: theme.nsFont(size: theme.uiSize - 1, bold: false))
    }

    static func longest(_ theme: Theme, remote: Bool = false) -> CGFloat {
        width(String(repeating: "n", count: remote ? 2 * cells : cells), theme: theme)
    }

    static func fixed(_ workspace: DockWorkspace, theme: Theme) -> CGFloat {
        var fixed = 2 * theme.spacing.m + theme.spacing.s + chevron
        if workspace.dot != nil { fixed += 8 + theme.spacing.s }
        if workspace.computer != nil { fixed += glyph(theme) + theme.spacing.s }
        return fixed
    }
}

private struct DockSlot: View {
    let plugin: SectionInfo
    let picked: Bool
    let attention: Bool
    let key: Int?
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.dockHint) private var hint

    var body: some View {
        Button(action: action) {
            Image(systemName: SymbolName.resolve(plugin.icon, fallback: "square.grid.2x2"))
                .font(.system(size: 14))
                .foregroundStyle(picked || hovering ? theme.foreground : theme.muted)
                .overlay(alignment: .topTrailing) {
                    if attention { AttentionDot().offset(x: 3, y: -3) }
                }
                .frame(width: 26, height: 28)
                .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(hovering ? theme.hover : .clear))
                .overlay(alignment: .bottom) {
                    if picked { theme.accent.frame(height: 2) }
                }
                .overlay(alignment: .bottomTrailing) {
                    if hint, let key { DigitCap(digit: key) }
                }
                .contentShape(Rectangle())
                .testRow(plugin.id, label: plugin.title, selected: picked)
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(key.map { "\(plugin.title) ⌘\($0)" } ?? plugin.title)
        .accessibilityLabel(attention ? "\(plugin.title), needs you" : plugin.title)
    }
}

private struct DigitCap: View {
    let digit: Int

    @Environment(\.theme) private var theme

    var body: some View {
        Text("\(digit)")
            .font(.system(size: 9, weight: .semibold))
            .foregroundStyle(theme.foreground)
            .frame(width: 12, height: 12)
            .background(RoundedRectangle(cornerRadius: 3, style: .continuous).fill(theme.surface3))
            .overlay(RoundedRectangle(cornerRadius: 3, style: .continuous).strokeBorder(theme.borderStrong, lineWidth: 1))
            .testNode("digit", role: "hint", label: "\(digit)")
            .offset(x: 1, y: -1)
    }
}

private struct AttentionDot: View {
    @Environment(\.theme) private var theme

    var body: some View {
        Circle()
            .fill(theme.warning)
            .frame(width: 6, height: 6)
            .accessibilityHidden(true)
    }
}
