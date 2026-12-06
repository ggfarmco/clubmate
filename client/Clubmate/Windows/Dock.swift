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
    let switcher: () -> Void
    let new: (() -> Void)?

    @Environment(\.theme) private var theme

    var body: some View {
        let order = plugins.map(\.id)
        let shown = DockModel.visible(order: order, more: dock.more, width: Double(width))
        let overflow = DockModel.overflow(order: order, more: dock.more, width: Double(width))
        let buttons = shown.count + (overflow.isEmpty ? 1 : 2)
        let room = width - CGFloat(DockModel.padding) - CGFloat(buttons) * CGFloat(DockModel.slot) - 2 * CGFloat(buttons + 1)
        HStack(spacing: 2) {
            DockSwitcher(workspace: workspace, compact: DockModel.compact(width: Double(width)), room: room, action: switcher)
            ForEach(shown, id: \.self) { id in
                if let plugin = plugin(id) {
                    DockSlot(plugin: plugin, picked: id == picked, attention: attention.contains(id)) { pick(id) }
                        .environment(\.sduiParent, "dock")
                        .contextMenu {
                            Button("Move to More") { update(DockModel.moveToMore(id, in: dock)) }
                        }
                }
            }
            Spacer(minLength: 0)
            if !overflow.isEmpty { more(overflow) }
            DockButton(icon: "plus", help: "New (\(ShortcutOverrides.shared.label(AppShortcuts.new) ?? "⌘N"))") { new?() }
                .disabled(new == nil)
                .testNode("dock.new", role: "button", label: "New")
        }
        .padding(.horizontal, 6)
        .frame(width: width, height: DockModel.height)
        .background(WindowDragArea())
        .testNode("dock", role: "dock")
    }

    private func more(_ overflow: [String]) -> some View {
        Menu {
            ForEach(overflow, id: \.self) { id in
                if let plugin = plugin(id) {
                    Button { pick(id) } label: {
                        Label(plugin.title, systemImage: SymbolName.resolve(plugin.icon, fallback: "square.grid.2x2"))
                    }
                }
            }
            let hidden = overflow.filter(dock.more.contains)
            if !hidden.isEmpty {
                Divider()
                Menu("Show in dock") {
                    ForEach(hidden, id: \.self) { id in
                        Button(plugin(id)?.title ?? id) { update(DockModel.showInDock(id, in: dock, width: Double(width))) }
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
    static let height: CGFloat = 32
}

private struct DockSwitcher: View {
    let workspace: DockWorkspace
    let compact: Bool
    let room: CGFloat
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    private var frameWidth: CGFloat {
        let base = CGFloat(compact ? DockModel.compactSwitcher : DockModel.switcher) - 2
        guard !compact else { return base }
        let font = theme.nsFont(size: theme.uiSize - 1, bold: false)
        let text = { (s: String) in (s as NSString).size(withAttributes: [.font: font]).width.rounded(.up) }
        var need = 2 * theme.spacing.m + text(workspace.name) + theme.spacing.s + 10
        if workspace.dot != nil { need += 8 + theme.spacing.s }
        if workspace.unread > 0 { need += max(16, text("\(workspace.unread)") + 2 * theme.spacing.s) + theme.spacing.s }
        return min(max(base, need), max(base, room))
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: theme.spacing.s) {
                if let dot = workspace.dot { MacDot(colour: dot) }
                if compact {
                    Image(systemName: "square.on.square")
                } else {
                    Text(workspace.name)
                        .foregroundStyle(theme.foreground)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                if workspace.unread > 0 {
                    Text("\(workspace.unread)")
                        .font(theme.count.monospacedDigit())
                        .foregroundStyle(theme.text2)
                        .padding(.horizontal, theme.spacing.s)
                        .frame(minWidth: 16, minHeight: 16)
                        .background(Capsule().fill(theme.pressed))
                }
                Image(systemName: "chevron.down")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(theme.muted)
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .padding(.horizontal, theme.spacing.m)
            .frame(width: frameWidth, height: 28, alignment: .leading)
            .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(hovering ? theme.hover : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help("Workspaces (\(ShortcutOverrides.shared.label(AppShortcuts.workspaceSwitcher) ?? "⌃⌘W"))")
        .accessibilityLabel(workspace.unread > 0 ? "Workspaces, \(workspace.name), \(workspace.unread) unread" : "Workspaces, \(workspace.name)")
        .testNode("dock.switcher", role: "button", label: workspace.name)
    }
}

private struct DockSlot: View {
    let plugin: SectionInfo
    let picked: Bool
    let attention: Bool
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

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
                .contentShape(Rectangle())
                .testRow(plugin.id, label: plugin.title, selected: picked)
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(plugin.title)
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

private struct AttentionDot: View {
    @Environment(\.theme) private var theme

    var body: some View {
        Circle()
            .fill(theme.warning)
            .frame(width: 6, height: 6)
            .accessibilityHidden(true)
    }
}
