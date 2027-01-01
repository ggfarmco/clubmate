import SwiftUI

import ClubmateKit

struct PageBar: Equatable {
    enum Part {
        case whole, top, below
    }

    let store: WindowShell
    var part = Part.whole
    var lights = false
    var sidebar = false
    var plus = false

    nonisolated static func == (lhs: PageBar, rhs: PageBar) -> Bool {
        lhs.store === rhs.store && lhs.part == rhs.part && lhs.lights == rhs.lights && lhs.sidebar == rhs.sidebar && lhs.plus == rhs.plus
    }

    func of(_ part: Part) -> PageBar {
        var bar = self
        bar.part = part
        return bar
    }

    static let sections: Set<String> = [AgentsSection.id, FactorySection.id, "backlog", "wiki"]
}

struct PageHeader<Content: View>: View {
    let bar: PageBar
    let title: String
    @ViewBuilder let content: Content

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.m) {
            if bar.sidebar {
                SidebarButton(id: "page.sidebar", shown: false) { [store = bar.store] in Motion.disclose { store.toggleSidebar() } }
            }
            content
                .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
            if bar.plus { PlusButton(store: bar.store) }
        }
        .padding(.leading, leading)
        .padding(.trailing, bar.plus ? theme.spacing.m : theme.gutter)
        .frame(minHeight: theme.pageHeader)
        .background(WindowDragArea())
        .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
        .testNode("page.header", role: "header", label: title)
    }

    private var leading: CGFloat {
        guard bar.lights else { return bar.sidebar ? theme.spacing.m : theme.gutter }
        return bar.sidebar ? WindowLights.button : WindowLights.inset
    }
}

struct PageTitle: View {
    let text: String

    @Environment(\.theme) private var theme

    var body: some View {
        Text(text)
            .font(theme.title)
            .foregroundStyle(theme.foreground)
            .lineLimit(1)
            .truncationMode(.middle)
            .help(text)
    }
}

struct HeaderTitleMenu<Title: View>: View {
    let node: SDUINode
    @ViewBuilder let title: Title

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.paneFocus) private var panes
    @Environment(\.chatScreen) private var screen

    var body: some View {
        let entries = FullLog.shared.worded(node, chat: node.hasChat(in: screen)).titleMenu
        let sessions = node.headerSessions()
        if !entries.isEmpty {
            MenuButton { RowMenu.popUp(entries, at: $0, theme: theme, slot: dispatch.slot, choose: choose) } label: { named(hovering: $0) }
                .accessibilityHint("Opens the menu")
                .keyMonitor(active: true) { key($0, in: entries) }
                .testMenu("header.menu", entries.map(\.layout))
        } else if let action = node.string("sessionsAction"), !sessions.isEmpty {
            menu {
                ForEach(sessions) { session in
                    Button { send(action, .string(session.id)) } label: {
                        Label(session.label, systemImage: SymbolName.resolve(session.icon ?? ""))
                    }
                }
                if let new = node.string("sessionsNew") {
                    Divider()
                    Button("New session") { send(new, .null) }
                }
            }
            .testMenu("header.menu", sessions.map { LayoutMenuItem(title: $0.label) } + (node.string("sessionsNew") == nil ? [] : [LayoutMenuItem(title: "New session")]))
        } else {
            title
        }
    }

    private func menu(@ViewBuilder _ items: () -> some View) -> some View {
        Menu(content: items) { named(hovering: hovering) }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .focusable(false)
        .onHover { hovering = $0 }
    }

    private func named(hovering: Bool) -> some View {
        HStack(spacing: theme.spacing.s) {
            title
            Image(systemName: "chevron.down")
                .font(theme.glyph)
                .foregroundStyle(theme.muted)
        }
        .frame(height: theme.rowHeight)
        .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(hovering ? theme.hover : .clear).padding(.horizontal, -theme.spacing.s))
        .contentShape(Rectangle())
    }

    private func choose(_ entry: SDUIMenuEntry) {
        dispatch.choose(entry, item: node.id ?? "header", in: node)
    }

    private func key(_ event: NSEvent, in entries: [SDUIMenuEntry]) -> Bool {
        let own = Set(node.headerButtons.compactMap { $0.node.string("shortcut") })
        guard let entry = (entries + entries.flatMap(\.children)).first(where: { entry in
            entry.fires(besides: own) && entry.combos(slot: dispatch.slot).contains { $0.fires(on: event) }
        }) else { return false }
        if entry.action == "stop", !AgentsKeys.stopsHere(button: dispatch.slot, focused: panes?.slot) { return false }
        choose(entry)
        return true
    }

    private func send(_ action: String, _ value: JSONValue) {
        dispatch(SDUINode(type: "header", id: node.id, props: ["action": .string(action)]), .named(action, value))
    }
}

private extension SDUIMenuEntry {
    static let rowOnly: Set<String> = ["cmd+delete", "cmd+return"]

    func fires(besides own: Set<String>) -> Bool {
        // The chat with the focus reads the key of its log by itself.
        guard combo, !disabled, clientAction != FullLog.action, let key else { return false }
        return !own.contains(key) && !Self.rowOnly.contains(key)
    }
}

struct PlusButton: View {
    let store: WindowShell

    @State private var hovering = false
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    var body: some View {
        if let words {
            Button { session?.new(target, commands: app.commands(in: session?.workspaceID)) } label: {
                Image(systemName: "plus")
                    .font(theme.ui)
                    .foregroundStyle(hovering ? theme.foreground : theme.text2)
                    .frame(width: SidebarButton.size, height: SidebarButton.size)
                    .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.hover : .clear))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .focusable(false)
            .onHover { hovering = $0 }
            .contextMenu {
                if picks {
                    Button("New session in worktree", action: pick)
                }
            }
            .help(key.map { "\(words) (\($0))" } ?? words)
            .accessibilityLabel(words)
            .testNode("plus", role: "button", label: words)
        }
    }

    private var section: String { store.selectedSection ?? store.front }

    private var session: WorkspaceSession? { app.sessions.existing(store.workspaceID) }

    private var target: ShellNew {
        section == AgentsSection.id ? .session : .plugin(section)
    }

    private var words: String? {
        guard session?.offersNew(target, commands: app.commands(in: session?.workspaceID)) != false else { return nil }
        return switch section {
        case AgentsSection.id: "New session"
        case FactorySection.id: "New card"
        case "wiki": "New page"
        case "backlog": "New task"
        case TerminalsSection.id: "New terminal"
        default: nil
        }
    }

    private var key: String? {
        guard store.newTarget == target else { return nil }
        return ShortcutOverrides.shared.label(AppShortcuts.new)
    }

    private var picks: Bool {
        section == AgentsSection.id && store.slot(AgentsSection.sidebarSlot)?.tree.node(type: "button", id: "newWith") != nil
    }

    private func pick() {
        store.revealSidebar(AgentsSection.id)
        _ = session?.screens?.openForm(ScreenRoute.newSession)
    }

}

extension SDUINode {
    var barHeader: SDUINode? {
        type == "header" || type == "decision" ? self : type == "scroll" ? nil : children.first?.barHeader
    }
}
