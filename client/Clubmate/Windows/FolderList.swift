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
                .font(.system(size: 11))
                .foregroundStyle(open || hovering ? theme.foreground : theme.text2)
                .frame(width: Self.chip, height: Self.chip)
                .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(open ? theme.pressed : hovering ? theme.hover : .clear))
                .overlay(RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(theme.borderStrong, lineWidth: 1))
                .overlay(alignment: .topTrailing) { mark.offset(x: 3, y: -1) }
                .frame(width: DockModel.folders - 2, height: DockModel.height)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(help)
        .accessibilityLabel(help)
        .testNode("dock.folders", role: "button", label: help)
        .folderList(list, store: store, here: true)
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

extension View {
    func folderList(_ list: FolderList?, store: WorkspaceUIStore, here: Bool) -> some View {
        modifier(FolderListPopover(list: list, store: store, here: here))
    }
}

private struct FolderListPopover: ViewModifier {
    let list: FolderList?
    let store: WorkspaceUIStore
    let here: Bool

    @Environment(\.theme) private var theme
    @Environment(\.paneFocus) private var panes
    @Environment(\.sduiMenuClientAction) private var menuClient
    @Environment(EventBanner.self) private var banner: EventBanner?

    func body(content: Content) -> some View {
        content.popover(isPresented: shown, arrowEdge: .top) {
            if let list {
                FolderListView(list: list, show: show, choose: choose) { panes?.foldersShown = false }
                    .environment(\.theme, theme)
                    .onAppear { dispatch(list.tree, .named(FolderList.checkAction, .null)) }
            }
        }
    }

    private var shown: Binding<Bool> {
        Binding { here && list != nil && panes?.foldersShown == true } set: { open in
            if !open, here { panes?.foldersShown = false }
        }
    }

    private var dispatch: SDUIDispatch {
        SDUIDispatch(slot: AgentsSection.foldersSlot, workspaceID: store.workspaceID, sink: { [store] in await store.send($0) }, banner: banner, menuClient: menuClient)
    }

    private func show(_ row: String) {
        panes?.foldersShown = false
        store.showRow(row, in: AgentsSection.id)
    }

    private func choose(_ entry: SDUIMenuEntry, _ row: FolderList.Row) {
        guard let list else { return }
        panes?.foldersShown = false
        if entry.action == FolderAction.newSession.rowAction {
            store.selectedSection = AgentsSection.id
            store.revealSidebar(AgentsSection.id)
        }
        dispatch.choose(entry, item: row.id, in: list.tree)
    }
}

private struct FolderListView: View {
    let list: FolderList
    let show: (String) -> Void
    let choose: (SDUIMenuEntry, FolderList.Row) -> Void
    let close: () -> Void

    @State private var cursor: String?
    @State private var anchor = RowMenuAnchor()
    @Environment(\.theme) private var theme

    private static let width: CGFloat = 320
    private static let most = 12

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
                        ForEach(Array(list.rows.enumerated()), id: \.element.id) { index, row in
                            FolderRowView(row: row, cursor: index == at, anchor: index == at ? anchor : nil) { act(row) }
                                .itemMenu(row.item.item.menu) { choose($0, row) }
                                .id(row.id)
                                .testRow(row.id, label: label(row), selected: false, focused: index == at)
                        }
                    }
                }
                .frame(height: theme.rowHeight * CGFloat(min(list.rows.count, Self.most)))
                .clipped()
                .onChange(of: cursor) { _, id in
                    if let id { scroll.scrollTo(id) }
                }
            }
            theme.border.frame(height: 1)
            Text("j k move · ↩ show · m menu · ⎋ close")
                .font(theme.uiSmall)
                .foregroundStyle(theme.faint)
                .padding(.horizontal, theme.gutter)
                .frame(maxWidth: .infinity, minHeight: 24, alignment: .leading)
        }
        .frame(width: Self.width)
        .glassPopover(theme.surface3)
        .environment(\.sduiParent, "folders.list")
        .testNode("folders.list", role: "list")
        .keyMonitor(active: true, handle: handle)
        .background(PopoverKeyWindow())
    }

    private var index: Int {
        cursor.flatMap { id in list.rows.firstIndex { $0.id == id } } ?? 0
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
        RowMenu.popUp(row.item.item.menu, at: anchor.view, danger: theme.dangerInk) { choose($0, row) }
    }

    private func move(_ by: Int) {
        let next = min(max(index + by, 0), list.rows.count - 1)
        if list.rows.indices.contains(next) { cursor = list.rows[next].id }
    }

    private func handle(_ event: NSEvent) -> Bool {
        guard event.modifierFlags.intersection([.command, .control, .option]).isEmpty else { return false }
        let row = list.rows.indices.contains(index) ? list.rows[index] : nil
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
                ForEach(row.item.badges, id: \.text) { badge in
                    if badge.tone == nil {
                        Text("· \(badge.text)").foregroundStyle(theme.muted).fixedSize()
                    } else {
                        BadgeLabel(text: badge.text, tone: theme.tone(badge.tone)).fixedSize()
                    }
                }
                Spacer(minLength: 0)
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
