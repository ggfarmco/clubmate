import AppKit
import SwiftUI

import ClubmateKit

struct FolderListView: View {
    let list: FolderList
    let show: (String) -> Void
    let choose: (SDUIMenuEntry, FolderList.Row) -> Void
    let close: () -> Void

    @State private var cursor: String?
    @State private var anchor = RowMenuAnchor()
    @Environment(\.theme) private var theme

    private static let width: CGFloat = 320
    private static let most = 12

    private var rows: [FolderList.Row] { list.rows }

    private func menu(_ row: FolderList.Row) -> [SDUIMenuEntry] {
        row.item.item.menu.filter { $0.clientAction != SDUIClientAction.manageFolders }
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
            .rowHighlight(hovering ? theme.hover : .clear, ring: cursor ? theme.accent : nil, text: theme.gutter)
            .background { if let anchor { RowMenuAnchorView(anchor: anchor) } }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(row.item.help ?? row.item.item.label)
    }
}
