import AppKit
import SwiftUI

import ClubmateKit

struct FolderButton: View {
    let list: FolderList
    let store: WorkspaceUIStore

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.paneFocus) private var panes

    private static let chip: CGFloat = 22

    var body: some View {
        let open = panes?.foldersShown == true
        Button { panes?.foldersShown.toggle() } label: {
            Image(systemName: "folder")
                .font(.system(size: 13))
                .foregroundStyle(open || hovering ? theme.foreground : theme.text2)
                .frame(width: Self.chip, height: Self.chip)
                .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(open ? theme.pressed : hovering ? theme.hover : .clear))
                .overlay(alignment: .topTrailing) { mark.offset(x: 3, y: -1) }
                .frame(width: DockModel.folders - 2, height: DockModel.height)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(help)
        .accessibilityLabel(help)
        .testNode("dock.folders", role: "button", label: help)
        .modifier(FolderListPopover(list: list, store: store))
        .background { TerminalListAnchor(store: store) }
    }

    private var help: String {
        switch list.mark {
        case .missing: "\(list.title)\nA folder is missing"
        case .new: "\(list.title)\nA folder is new"
        case nil: list.title
        }
    }

    @ViewBuilder private var mark: some View {
        switch list.mark {
        case .missing:
            Circle().fill(theme.warning).frame(width: 7, height: 7)
        case .new:
            Circle().fill(theme.background).frame(width: 7, height: 7)
                .overlay(Circle().strokeBorder(theme.text2, lineWidth: 1.5))
        case nil:
            EmptyView()
        }
    }
}

private struct TerminalListAnchor: View {
    let store: WorkspaceUIStore

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    var body: some View {
        Color.clear.popover(isPresented: shown, arrowEdge: .top) {
            if let root = store.terminalList, let session = app.sessions.existing(store.workspaceID) {
                TerminalList(store: store, session: session, root: root)
                    .environment(\.theme, theme)
            }
        }
    }

    private var shown: Binding<Bool> {
        Binding { store.terminalList != nil } set: { open in
            if !open { store.terminalList = nil }
        }
    }
}

private struct FolderListPopover: ViewModifier {
    let list: FolderList
    let store: WorkspaceUIStore

    @Environment(\.theme) private var theme
    @Environment(\.paneFocus) private var panes
    @Environment(\.sduiMenuClientAction) private var menuClient
    @Environment(EventBanner.self) private var banner: EventBanner?

    func body(content: Content) -> some View {
        content.popover(isPresented: shown, arrowEdge: .top) {
            FolderListView(list: list, show: show, choose: choose) { panes?.foldersShown = false }
                .environment(\.theme, theme)
                .onAppear { dispatch(list.tree, .named(FolderList.checkAction, .null)) }
        }
    }

    private var shown: Binding<Bool> {
        Binding { panes?.foldersShown == true } set: { open in
            if !open { panes?.foldersShown = false }
        }
    }

    private var dispatch: SDUIDispatch {
        SDUIDispatch(slot: AgentsSection.foldersSlot, workspaceID: store.workspaceID, sink: { [store] in await store.send($0) }, banner: banner, menuClient: menuClient)
    }

    private func show(_ row: String) {
        panes?.foldersShown = false
        store.showAgentsRow(row)
    }

    private func choose(_ entry: SDUIMenuEntry, _ row: FolderList.Row) {
        panes?.foldersShown = false
        if entry.action == FolderAction.newSession.rowAction {
            store.selectedSection = AgentsSection.id
            store.revealSidebar(AgentsSection.id)
        }
        dispatch.choose(entry, item: row.id, in: list.tree)
    }
}

struct FolderListView: View {
    let list: FolderList
    let show: (String) -> Void
    let choose: (SDUIMenuEntry, FolderList.Row) -> Void
    let close: () -> Void

    @State private var cursor: String?
    @State private var anchor = RowMenuAnchor()
    @Environment(\.theme) private var theme
    @Environment(\.paneFocus) private var panes

    private static let width: CGFloat = 320
    private static let most = 12

    private var rows: [FolderList.Row] {
        panes == nil ? list.rows.filter { !$0.item.action || !$0.item.item.menu.contains(where: managing) } : list.rows
    }

    private func menu(_ row: FolderList.Row) -> [SDUIMenuEntry] {
        panes == nil ? row.item.item.menu.filter { !managing($0) } : row.item.item.menu
    }

    private func managing(_ entry: SDUIMenuEntry) -> Bool {
        entry.clientAction == SDUIClientAction.manageFolders
    }

    var body: some View {
        let at = index
        VStack(alignment: .leading, spacing: 0) {
            Text(list.title)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .lineLimit(1)
                .truncationMode(.middle)
                .help(list.title)
                .padding(.horizontal, theme.gutter)
                .frame(height: 24)
                .testNode("folders.title", role: "text", label: list.title)
            ScrollViewReader { scroll in
                ScrollView {
                    LazyVStack(spacing: 0) {
                        ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
                            FolderRowView(row: row, cursor: index == at, anchor: index == at ? anchor : nil) { act(row) }
                                .itemMenu(menu(row)) { choose($0, row) }
                                .id(row.id)
                                .testRow(row.id, label: label(row), selected: false, focused: index == at)
                        }
                    }
                }
                .frame(height: theme.rowHeight * CGFloat(min(rows.count, Self.most)))
                .clipped()
                .onChange(of: cursor) { _, id in
                    if let id { scroll.scrollTo(id) }
                }
            }
        }
        .padding(.bottom, theme.spacing.s)
        .frame(width: Self.width)
        .glassPopover(theme.surface3)
        .environment(\.sduiParent, "folders.list")
        .testNode("folders.list", role: "list")
        .keyMonitor(active: true, handle: handle)
        .background(PopoverKeyWindow())
    }

    private var index: Int {
        cursor.flatMap { id in rows.firstIndex { $0.id == id } } ?? 0
    }

    private func label(_ row: FolderList.Row) -> String {
        ([row.item.item.label] + row.item.badges.map(\.text) + [row.item.item.detail].compactMap(\.self)).joined(separator: " · ")
    }

    private func act(_ row: FolderList.Row) {
        switch FolderList.choice(row) {
        case .show(let target): show(target)
        case .run(let entry): choose(entry, row)
        case .menu:
            cursor = row.id
            Task { openMenu(row) }
        }
    }

    private func openMenu(_ row: FolderList.Row) {
        RowMenu.popUp(menu(row), at: anchor.view, theme: theme, slot: AgentsSection.foldersSlot) { choose($0, row) }
    }

    private func move(_ by: Int) {
        let next = min(max(index + by, 0), rows.count - 1)
        if rows.indices.contains(next) { cursor = rows[next].id }
    }

    private func handle(_ event: NSEvent) -> Bool {
        guard event.modifierFlags.intersection([.command, .control, .option]).isEmpty else { return false }
        let row = rows.indices.contains(index) ? rows[index] : nil
        switch event.keyCode {
        case 53: close()
        case 36, 76: row.map(act)
        case 125: move(1)
        case 126: move(-1)
        default:
            switch event.charactersIgnoringModifiers {
            case "j": move(1)
            case "k": move(-1)
            case RowMenu.key: row.map(openMenu)
            default: return false
            }
        }
        return true
    }
}

private struct FolderRowView: View {
    let row: FolderList.Row
    let cursor: Bool
    let anchor: RowMenuAnchor?
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            HStack(spacing: theme.spacing.m) {
                Image(systemName: SymbolName.resolve(row.item.item.icon ?? "", fallback: "folder"))
                    .foregroundStyle(theme.muted)
                    .frame(width: 16)
                Text(row.item.item.label)
                    .foregroundStyle(row.item.action ? theme.text2 : theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.label)
                Spacer(minLength: 0)
                ForEach(row.item.badges, id: \.text) { badge in
                    Text(badge.text).foregroundStyle(theme.tone(badge.tone) ?? theme.muted).fixedSize()
                }
                if let count = row.item.item.detail {
                    Text(count)
                        .foregroundStyle(theme.muted)
                        .monospacedDigit()
                        .fixedSize()
                }
            }
            .font(theme.ui)
            .padding(.leading, CGFloat(row.depth) * theme.indent)
            .padding(.horizontal, theme.gutter)
            .frame(height: theme.rowHeight)
            .background(hovering ? theme.hover : .clear)
            .background { if let anchor { RowMenuAnchorView(anchor: anchor) } }
            .overlay {
                if cursor {
                    RoundedRectangle(cornerRadius: theme.radius.s)
                        .strokeBorder(theme.accent, lineWidth: theme.focusRing)
                        .padding(.horizontal, 2)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(row.item.help ?? row.item.item.label)
    }
}
