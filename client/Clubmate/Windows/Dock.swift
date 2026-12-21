import SwiftUI

import ClubmateKit

struct Dock: View {
    let plugins: [SectionInfo]
    let dock: DockState
    let picked: String?
    var attention: Set<String> = []
    let width: CGFloat
    let workspace: DockWorkspace
    var folders: FolderButton?
    let pick: (String) -> Void
    let update: (DockState) -> Void
    let switcher: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        let order = plugins.map(\.id)
        let name = Double(DockSwitcher.text(workspace.name, theme: theme))
        let fixed = fixed
        let shown = DockModel.visible(order: order, more: dock.more, width: Double(width), name: name, fixed: fixed)
        let overflow = DockModel.overflow(order: order, more: dock.more, width: Double(width), name: name, fixed: fixed)
        let room = CGFloat(DockModel.room(width: Double(width), slots: shown.count, more: !overflow.isEmpty, fixed: fixed))
        HStack(spacing: 2) {
            DockSwitcher(workspace: workspace, room: room, action: switcher)
            folders
            Spacer(minLength: 0)
            ForEach(shown, id: \.self) { id in
                if let plugin = plugin(id) {
                    DockSlot(plugin: plugin, picked: id == picked, attention: attention.contains(id), key: order.firstIndex(of: id).flatMap { $0 < 9 ? $0 + 1 : nil }) { pick(id) }
                        .environment(\.sduiParent, "dock")
                        .contextMenu {
                            Button("Move to More") { update(DockModel.moveToMore(id, in: dock)) }
                        }
                }
            }
            if !overflow.isEmpty { more(overflow, keys: DockModel.keys(order)) }
        }
        .padding(.horizontal, 6)
        .frame(width: width, height: DockModel.height)
        .background(WindowDragArea())
        .testNode("dock", role: "dock")
    }

    private var fixed: Double {
        Double(DockSwitcher.fixed(workspace, theme: theme)) + (folders == nil ? 0 : DockModel.folders)
    }

    private func more(_ overflow: [String], keys: [String: String]) -> some View {
        Menu {
            ForEach(overflow, id: \.self) { id in
                if let plugin = plugin(id) {
                    Button { pick(id) } label: {
                        Label(plugin.title, systemImage: id == picked ? "checkmark" : SymbolName.resolve(plugin.icon, fallback: "square.grid.2x2"))
                    }
                    .keyboardShortcut(keys[id].map { KeyboardShortcut($0) })
                }
            }
            let hidden = overflow.filter(dock.more.contains)
            if !hidden.isEmpty {
                Divider()
                Menu("Show in dock") {
                    ForEach(hidden, id: \.self) { id in
                        Button(plugin(id)?.title ?? id) { update(DockModel.showInDock(id, in: dock, width: Double(width), name: Double(DockSwitcher.text(workspace.name, theme: theme)), fixed: fixed)) }
                    }
                }
            }
        } label: {
            Image(systemName: "ellipsis")
                .font(.system(size: 13))
                .foregroundStyle(theme.muted)
                .frame(width: 26, height: 28)
                .overlay(alignment: .topTrailing) {
                    if overflow.contains(where: attention.contains) { AttentionDot().offset(x: -4, y: 6) }
                }
                .overlay(alignment: .bottom) {
                    if let picked, overflow.contains(picked) { theme.accent.frame(height: 2) }
                }
                .contentShape(Rectangle())
        }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .fixedSize()
        .help("More")
        .accessibilityLabel(overflow.contains(where: attention.contains) ? "More, needs you" : "More")
        .testNode("dock.more", role: "menu", label: overflow.compactMap { plugin($0)?.title }.joined(separator: ", "))
    }

    private func plugin(_ id: String) -> SectionInfo? {
        plugins.first { $0.id == id }
    }
}

struct DockWorkspace: Equatable {
    var name: String
    var unread = 0
    var dot: String?
}

extension DockModel {
    static let height: CGFloat = 28
}

struct DockSwitcher: View {
    let workspace: DockWorkspace
    let room: CGFloat
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    private static let chevron: CGFloat = 10

    static func text(_ s: String, theme: Theme) -> CGFloat {
        (s as NSString).size(withAttributes: [.font: theme.nsFont(size: theme.uiSize - 1, bold: false)]).width.rounded(.up)
    }

    static func fixed(_ workspace: DockWorkspace, theme: Theme) -> CGFloat {
        var fixed = 2 * theme.spacing.m + theme.spacing.s + chevron
        if workspace.dot != nil { fixed += 8 + theme.spacing.s }
        return fixed
    }

    private var label: String {
        DockModel.cut(workspace.name) { Self.text($0, theme: theme) <= room }
    }

    private var help: String {
        var lines = [workspace.name]
        if workspace.unread > 0 { lines.append("\(workspace.unread) unread in other workspaces") }
        lines.append("Switch workspace \(ShortcutOverrides.shared.label(AppShortcuts.workspaceSwitcher) ?? "⌃⌘W")")
        return lines.joined(separator: "\n")
    }

    private var badge: some View {
        Text(workspace.unread > 99 ? "99+" : "\(workspace.unread)")
            .font(theme.count.monospacedDigit())
            .foregroundStyle(theme.text2)
            .padding(.horizontal, workspace.unread > 9 ? theme.spacing.xs : theme.spacing.s)
            .frame(minWidth: 16, minHeight: 16)
            .background(Capsule().fill(theme.pressed))
            .fixedSize()
            .testNode("dock.unread", role: "text", label: "\(workspace.unread)")
    }

    var body: some View {
        let label = label
        Button(action: action) {
            HStack(spacing: theme.spacing.s) {
                if let dot = workspace.dot { MacDot(colour: dot) }
                Text(label)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .fixedSize()
                Image(systemName: "chevron.down")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(theme.muted)
                    .opacity(workspace.unread > 0 ? 0 : 1)
                    .frame(width: Self.chevron)
                    .overlay { if workspace.unread > 0 { badge.offset(x: 1) } }
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .padding(.horizontal, theme.spacing.m)
            .frame(height: 28, alignment: .leading)
            .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(hovering ? theme.hover : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(help)
        .accessibilityLabel(workspace.unread > 0 ? "Workspaces, \(workspace.name), \(workspace.unread) unread" : "Workspaces, \(workspace.name)")
        .testNode("dock.switcher", role: "button", label: workspace.name)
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

private struct DockButton: View {
    let icon: String
    let help: String
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            Image(systemName: icon)
                .font(.system(size: 13))
                .foregroundStyle(hovering ? theme.foreground : theme.muted)
                .frame(width: 26, height: 28)
                .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(hovering ? theme.hover : .clear))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(help)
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
