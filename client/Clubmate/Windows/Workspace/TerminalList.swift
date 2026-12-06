import AppKit
import SwiftUI

import ClubmateKit

struct SidebarTerminals: Equatable, Sendable {
    let store: WorkspaceUIStore
    let session: WorkspaceSession

    nonisolated static func == (lhs: SidebarTerminals, rhs: SidebarTerminals) -> Bool {
        lhs.store === rhs.store && lhs.session === rhs.session
    }
}

struct TerminalList: View {
    let terminals: SidebarTerminals
    let root: String

    @State private var cursor = 0
    @State private var menu: TerminalInstance?
    @State private var menuCursor = 0
    @State private var processes: [String: String] = [:]
    @Environment(\.theme) private var theme

    private static let rowHeight: CGFloat = 40
    private static let width: CGFloat = 320

    private var store: WorkspaceUIStore { terminals.store }
    private var items: [TerminalInstance] { TerminalInstances.of(root, in: store.terminals) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let menu {
                title(menu.title)
                actions(menu)
                footer("j k move · ↩ run · ⎋ close")
            } else {
                title("Terminals · " + store.worktreeName(root))
                list
                footer("↩ show · ⌥↩ into the split · m menu")
            }
        }
        .frame(width: Self.width)
        .background(theme.surface3, ignoresSafeAreaEdges: [])
        .environment(\.sduiParent, "terminals.list")
        .testNode("terminals.list", role: "list", label: menu.map { "menu " + $0.title } ?? root)
        .keyMonitor(active: true, handle: handle)
        .background(PopoverKeyWindow())
        .task(id: items.map(\.session)) { await loadProcesses() }
    }

    private func title(_ text: String) -> some View {
        Text(text)
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .lineLimit(1)
            .truncationMode(.middle)
            .help(text)
            .padding(.horizontal, theme.gutter)
            .frame(maxWidth: .infinity, minHeight: 24, alignment: .leading)
    }

    private func footer(_ text: String) -> some View {
        VStack(spacing: 0) {
            theme.border.frame(height: 1)
            Text(text)
                .font(theme.uiSmall)
                .foregroundStyle(theme.faint)
                .padding(.horizontal, theme.gutter)
                .frame(maxWidth: .infinity, minHeight: 24, alignment: .leading)
        }
    }

    private var list: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(spacing: 0) {
                    ForEach(Array(items.enumerated()), id: \.element.id) { index, item in
                        row(item, cursor: index == cursor)
                            .id(item.id)
                    }
                }
            }
            .frame(height: Self.rowHeight * CGFloat(min(max(items.count, 1), 6)))
            .clipped()
            .onChange(of: cursor) { _, at in
                if items.indices.contains(at) { proxy.scrollTo(items[at].id) }
            }
        }
        .overlay {
            if items.isEmpty {
                Text("No terminals here")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            }
        }
    }

    private func row(_ item: TerminalInstance, cursor: Bool) -> some View {
        let shown = store.shownTerminal == item.id
        return HStack(spacing: theme.spacing.m) {
            Button { show(item) } label: {
                HStack(alignment: .top, spacing: theme.spacing.m) {
                    Image(systemName: "apple.terminal")
                        .foregroundStyle(item.exited ? theme.faint : theme.text2)
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: theme.spacing.m) {
                            Text(item.title)
                                .foregroundStyle(theme.foreground)
                                .lineLimit(1)
                                .truncationMode(.tail)
                                .layoutPriority(1)
                            Spacer(minLength: 0)
                            if let note = note(item, shown: shown) {
                                Text(note)
                                    .foregroundStyle(theme.muted)
                                    .lineLimit(1)
                            }
                        }
                        Text(detail(item))
                            .foregroundStyle(theme.muted)
                            .lineLimit(1)
                            .truncationMode(.tail)
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .testRow(item.id, label: item.title, selected: shown, focused: cursor)
            iconButton("pencil", "Rename…", item.id + "/rename") { rename(item) }
            iconButton("arrow.clockwise", "Restart", item.id + "/restart") { restart(item) }
            iconButton("xmark", "Close", item.id + "/close") { close(item) }
        }
        .font(theme.uiSmall)
        .padding(.horizontal, theme.gutter)
        .frame(height: Self.rowHeight)
        .background(shown ? theme.selectedIdle : .clear)
        .overlay {
            if cursor {
                RoundedRectangle(cornerRadius: theme.radius.s)
                    .strokeBorder(theme.accent, lineWidth: theme.focusRing)
                    .padding(2)
            }
        }
        .help(item.root)
    }

    private func iconButton(_ icon: String, _ label: String, _ id: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: icon)
                .foregroundStyle(theme.muted)
                .frame(width: 18, height: theme.rowHeight)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(label)
        .accessibilityLabel(label)
        .testNode(id, role: "button", label: label)
    }

    private func actions(_ item: TerminalInstance) -> some View {
        VStack(spacing: 0) {
            ForEach(Array(TerminalAction.allCases.enumerated()), id: \.element) { index, action in
                Button { perform(action, item) } label: {
                    HStack(spacing: theme.spacing.m) {
                        Image(systemName: action.icon ?? "circle")
                            .opacity(action.icon == nil ? 0 : 1)
                            .frame(width: 16)
                        Text(action.rawValue)
                        Spacer(minLength: 0)
                    }
                    .font(theme.ui)
                    .foregroundStyle(theme.foreground)
                    .padding(.horizontal, theme.gutter)
                    .frame(height: theme.rowHeight)
                    .background(index == menuCursor ? theme.selected : .clear)
                    .overlay(alignment: .leading) {
                        if index == menuCursor { theme.accent.frame(width: 2) }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .testRow(action.rawValue, label: action.rawValue, selected: false, focused: index == menuCursor)
            }
        }
    }

    private func note(_ item: TerminalInstance, shown: Bool) -> String? {
        if shown { return store.shell.screen == .scratch ? "in the column" : "in the split" }
        return item.byAgent == true ? "by agent" : nil
    }

    private func detail(_ item: TerminalInstance) -> String {
        if item.exited { return "exited" }
        let process = processes[item.id] ?? ""
        return process.isEmpty ? "idle" : process
    }

    private func loadProcesses() async {
        guard case .success(let value) = await store.run(CommandInvocation(id: TerminalsSection.instancesCommand, args: .object([:]))),
              let list = TerminalInstances.list(value) else { return }
        processes = Dictionary(list.map { ($0.id, $0.process ?? "") }) { _, last in last }
    }

    private func dismiss() {
        store.terminalList = nil
    }

    private func show(_ item: TerminalInstance) {
        dismiss()
        store.showTerminal(item.id)
    }

    private func rename(_ item: TerminalInstance) {
        dismiss()
        terminals.session.askToRenameTerminal(item.id)
    }

    private func restart(_ item: TerminalInstance) {
        dismiss()
        terminals.session.askToRestartTerminal(item.id)
    }

    private func close(_ item: TerminalInstance) {
        dismiss()
        terminals.session.closeTerminal(TerminalsSection.close(item.id))
    }

    private func perform(_ action: TerminalAction, _ item: TerminalInstance) {
        switch action {
        case .show: show(item)
        case .split:
            dismiss()
            store.splitTerminal(item.id)
        case .rename: rename(item)
        case .restart: restart(item)
        case .close: close(item)
        }
    }

    private func handle(_ event: NSEvent) -> Bool {
        let option = event.modifierFlags.contains(.option)
        guard event.modifierFlags.intersection([.command, .control]).isEmpty else { return false }
        let count = menu == nil ? items.count : TerminalAction.allCases.count
        switch (event.keyCode, event.charactersIgnoringModifiers) {
        case (53, _):
            if menu == nil { dismiss() } else { menu = nil }
        case (125, _), (_, "j"): move(1, count)
        case (126, _), (_, "k"): move(-1, count)
        case (36, _), (76, _):
            if let menu {
                perform(TerminalAction.allCases[menuCursor], menu)
            } else if items.indices.contains(cursor) {
                perform(option ? .split : .show, items[cursor])
            }
        case (_, "m"):
            guard menu == nil, items.indices.contains(cursor) else { return true }
            menuCursor = 0
            menu = items[cursor]
        default: return false
        }
        return true
    }

    private func move(_ delta: Int, _ count: Int) {
        let next = { min(max($0 + delta, 0), max(count - 1, 0)) }
        if menu == nil { cursor = next(cursor) } else { menuCursor = next(menuCursor) }
    }
}

private enum TerminalAction: String, CaseIterable {
    case show = "Show"
    case split = "Put into the split"
    case rename = "Rename…"
    case restart = "Restart"
    case close = "Close"

    var icon: String? {
        switch self {
        case .show: "apple.terminal"
        case .split: nil
        case .rename: "pencil"
        case .restart: "arrow.clockwise"
        case .close: "xmark"
        }
    }
}
