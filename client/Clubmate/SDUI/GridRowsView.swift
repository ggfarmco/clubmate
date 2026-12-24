import SwiftUI

import ClubmateKit

struct GridRowsView: View {
    let node: SDUINode

    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.scrollProxy) private var scroll
    @Environment(\.keysFocused) private var keysFocused
    @Environment(\.keysRefocus) private var keysRefocus

    private var cursor: String? { node.string("focus") }
    private var marked: String? { node.string("marked") }

    var body: some View {
        let lines = SDUIGridLine.lines(node.items())
        LazyVStack(alignment: .leading, spacing: 0) {
            ForEach(Array(lines.enumerated()), id: \.element.id) { index, line in
                if line.items[0].section {
                    SectionRow(item: line.items[0], first: index == 0)
                } else {
                    GridLineView(line: line, cursor: cursor, active: keysFocused, marked: marked, press: press) { dispatch.choose($0, item: $1, in: node) }
                        .equatable()
                }
            }
        }
        .onChange(of: cursor, initial: true) { _, id in
            guard let id, let at = lines.firstIndex(where: { $0.items.contains { $0.id == id } }) else { return }
            let atTop = lines[..<at].allSatisfy { $0.items[0].section }
            scroll?.scrollTo(lines[atTop ? 0 : at].id)
        }
    }

    private func press(_ id: String) {
        dispatch(node, .select(id))
        keysRefocus?.take()
    }
}

private struct GridLineView: View, @MainActor Equatable {
    let line: SDUIGridLine
    let cursor: String?
    let active: Bool
    let marked: String?
    let press: (String) -> Void
    let choose: (SDUIMenuEntry, String) -> Void

    @Environment(\.theme) private var theme

    static func == (lhs: GridLineView, rhs: GridLineView) -> Bool {
        lhs.line == rhs.line && lhs.active == rhs.active && lhs.own(lhs.cursor) == rhs.own(rhs.cursor) && lhs.own(lhs.marked) == rhs.own(rhs.marked)
    }

    private func own(_ id: String?) -> String? { line.items.contains { $0.id == id } ? id : nil }

    var body: some View {
        content
            .font(theme.ui)
            .padding(.horizontal, theme.gutter)
    }

    @ViewBuilder private var content: some View {
        let first = line.items[0]
        if let grid = first.grid, grid.column == 0, grid.wide {
            GridCell(item: first, look: look(first), ring: true, press: press) { _ in GridChoice(item: first) }
                .itemMenu(first.menu) { choose($0, first.id) }
                .padding(.vertical, theme.spacing.xs)
        } else if let grid = first.grid, grid.column == 0, grid.still {
            GridCell(item: first, look: .plain, press: press) { _ in GridNote(item: first) }
        } else if let grid = first.grid, grid.column == 0, grid.apart {
            GridCell(item: first, look: look(first), press: press) { _ in
                CellColumns {
                    GridWorker(item: first)
                    Text(grid.detail ?? "")
                        .foregroundStyle(theme.foreground)
                        .fixedSize(horizontal: false, vertical: true)
                    GridNowLines(now: grid.now)
                }
            }
            .padding(.top, theme.spacing.xs)
        } else if let grid = first.grid, grid.column == 0, grid.change == nil {
            CellColumns(wideFirst: true) {
                worker(first)
                GridNowLines(now: grid.now)
                    .padding(.vertical, theme.spacing.s)
            }
            .padding(.top, theme.spacing.s)
        } else {
            CellColumns {
                roleCell
                if let item = line[1] { worker(item) } else { Color.clear.frame(height: 0) }
                lastCell
            }
            .padding(.top, line[0] == nil ? 0 : theme.spacing.l)
        }
    }

    @ViewBuilder private var roleCell: some View {
        if let role = line[0] {
            GridCell(item: role, look: look(role), press: press) { hovering in
                GridRole(item: role, open: hovering || role.id == cursor && active, shown: role.id != marked)
            }
        } else if let lead = line[1]?.grid?.lead {
            HStack(spacing: theme.spacing.m) {
                Image(systemName: "arrow.turn.down.right")
                    .font(theme.uiSmall)
                Text(lead)
                    .lineLimit(1)
                    .help(lead)
            }
            .foregroundStyle(theme.muted)
            .padding(.vertical, theme.spacing.s)
            .accessibilityHidden(true)
        } else {
            Color.clear.frame(height: 0)
        }
    }

    @ViewBuilder private var lastCell: some View {
        if let action = line[2] {
            CardButton(label: action.grid?.label ?? action.label) { press(action.id) }
                .overlay {
                    if action.id == cursor {
                        RoundedRectangle(cornerRadius: theme.radius.m + ButtonNodeView.ringGap)
                            .stroke(active ? theme.accent : theme.borderStrong, lineWidth: theme.focusRing)
                            .padding(-ButtonNodeView.ringGap)
                    }
                }
                .padding(.vertical, theme.spacing.s)
                .accessibilityLabel(action.spoken)
                .testRow(action.id, label: action.label, selected: action.id == cursor, focused: action.id == cursor && active)
        } else {
            GridNowLines(now: line[1]?.grid?.now ?? [])
                .padding(.vertical, theme.spacing.s)
        }
    }

    private func worker(_ item: SDUIItem) -> some View {
        GridCell(item: item, look: look(item), press: press) { _ in GridWorker(item: item) }
    }

    private func look(_ item: SDUIItem) -> GridLook {
        if item.id == cursor { return active ? .cursor : .idle }
        return item.id == marked ? .idle : .plain
    }
}

private enum GridLook {
    case plain, idle, cursor
}

private struct GridCell<Content: View>: View {
    let item: SDUIItem
    let look: GridLook
    var ring = false
    let press: (String) -> Void
    @ViewBuilder let content: (Bool) -> Content

    @State private var hovering = false
    @Environment(\.theme) private var theme

    private var still: Bool { item.grid?.acts == false || item.disabled }

    var body: some View {
        content(hovering && !still)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.vertical, theme.spacing.s)
            .contentShape(Rectangle())
            .background { chrome.padding(.horizontal, -theme.spacing.m) }
            .onTapGesture { if !still { press(item.id) } }
            .onHover { hovering = $0 }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(item.spoken)
            .accessibilityAddTraits(still ? [] : .isButton)
            .accessibilityAction { if !still { press(item.id) } }
            .testRow(item.id, label: item.label, selected: look != .plain, focused: look == .cursor, hovered: hovering)
    }

    @ViewBuilder private var chrome: some View {
        let shape = RoundedRectangle(cornerRadius: theme.radius.s)
        if ring {
            shape.fill(hovering ? theme.hover : .clear)
                .overlay { if look != .plain { shape.strokeBorder(look == .cursor ? theme.accent : theme.borderStrong, lineWidth: theme.focusRing) } }
        } else {
            shape.fill(look == .cursor ? theme.selected : look == .idle ? theme.selectedIdle : hovering && !still ? theme.hover : .clear)
                .overlay(alignment: .leading) {
                    if look == .cursor { theme.accent.frame(width: 2) }
                }
                .clipShape(shape)
        }
    }
}

private struct GridRole: View {
    let item: SDUIItem
    let open: Bool
    let shown: Bool

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                    name
                    mark
                }
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    name
                    mark
                }
            }
            if let detail = item.grid?.detail {
                Text(detail)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private var name: some View {
        Text(item.grid?.label ?? item.label)
            .font(theme.strong)
            .foregroundStyle(theme.foreground)
            .fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder private var mark: some View {
        if shown, item.grid?.plain != true, let change = item.grid?.change {
            ZStack(alignment: .leading) {
                Image(systemName: "pencil")
                    .foregroundStyle(theme.muted)
                    .opacity(open ? 0 : 1)
                Text(change + "…")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
                    .opacity(open ? 1 : 0)
            }
        }
    }
}

private struct GridWorker: View {
    let item: SDUIItem

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
            if let avatar = item.avatar {
                AvatarView(avatar: avatar)
                    .frame(width: 16)
            } else if let icon = item.icon {
                Image(systemName: SymbolName.resolve(icon))
                    .foregroundStyle(theme.text2)
                    .frame(width: 16)
            }
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                name
                    .fixedSize(horizontal: false, vertical: true)
                if let detail = item.grid?.detail, item.grid?.apart != true {
                    Text(detail)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }

    private var name: Text {
        let label = Text(item.grid?.label ?? item.label)
            .font(theme.strong)
            .foregroundStyle(theme.tone(item.tone) ?? theme.foreground)
        guard item.grid?.acts != false else { return label }
        let chevron = Text(Image(systemName: "chevron.right"))
            .font(theme.glyph)
            .foregroundStyle(theme.faint)
        return Text("\(label)\u{00A0}\(chevron)")
    }
}

struct AvatarView: View {
    let avatar: SDUIAvatar

    private static let side: CGFloat = 18

    @Environment(\.theme) private var theme

    var body: some View {
        Text(avatar.text)
            .font(.system(size: 10, weight: .semibold))
            .foregroundStyle(theme.identity(avatar.colour))
            .frame(width: Self.side, height: Self.side)
            .background(Circle().fill(theme.identity(avatar.colour).opacity(0.22)))
            .fixedSize()
            .accessibilityHidden(true)
    }
}

private struct GridChoice: View {
    let item: SDUIItem

    private static let lineWidth: CGFloat = 480

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.l) {
            if let icon = item.icon {
                Image(systemName: SymbolName.resolve(icon))
                    .foregroundStyle(theme.tone(item.tone) ?? theme.muted)
                    .frame(width: 16)
            }
            if item.grid?.links == true {
                ViewThatFits(in: .horizontal) {
                    line
                        .frame(minWidth: Self.lineWidth, idealWidth: Self.lineWidth, maxWidth: .infinity)
                    words(lines: 1)
                }
                .help(item.grid?.detail ?? item.grid?.label ?? item.label)
                Spacer(minLength: 0)
                if let now = item.grid?.now.first {
                    busy(now)
                        .fixedSize()
                }
                if !item.disabled, item.icon?.hasPrefix("chevron") != true {
                    Image(systemName: "chevron.right")
                        .font(theme.glyph)
                        .foregroundStyle(theme.faint)
                }
            } else if let now = item.grid?.now.first {
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: theme.spacing.m) {
                        words(lines: 1)
                        Spacer(minLength: theme.spacing.m)
                        busy(now)
                            .fixedSize()
                    }
                    VStack(alignment: .leading, spacing: theme.spacing.xs) {
                        words(lines: nil)
                        busy(now)
                    }
                }
            } else {
                words(lines: nil)
            }
        }
    }

    private var line: some View {
        HStack(spacing: 0) {
            Text((item.grid?.label ?? item.label) + (item.grid?.detail == nil ? "" : SDUIItem.separator))
                .foregroundStyle(item.disabled ? theme.muted : theme.foreground)
                .lineLimit(1)
                .truncationMode(.label)
                .layoutPriority(1)
            Text(item.grid?.detail ?? "")
                .foregroundStyle(theme.muted)
                .lineLimit(1)
            Spacer(minLength: 0)
        }
    }

    private func words(lines: Int?) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            Text(item.grid?.label ?? item.label)
                .foregroundStyle(item.disabled ? theme.muted : theme.foreground)
                .lineLimit(lines)
            if let detail = item.grid?.detail {
                Text(detail)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .lineLimit(lines)
            }
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    private func busy(_ now: SDUIGridNow) -> some View {
        Text(now.text)
            .font(theme.uiSmall)
            .foregroundStyle(theme.tone(now.tone) ?? theme.muted)
    }
}

private struct GridNote: View {
    let item: SDUIItem

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
            if let now = item.grid?.now.first {
                Text((item.grid?.label ?? item.label) + " ·")
                    .foregroundStyle(theme.muted)
                    .fixedSize()
                GridNowLine(now: now, lines: 2)
            } else {
                if let icon = item.icon {
                    Image(systemName: SymbolName.resolve(icon))
                        .frame(width: 16)
                }
                Text(item.grid?.label ?? item.label)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
    }
}

private struct GridNowLines: View {
    let now: [SDUIGridNow]

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            ForEach(Array(now.enumerated()), id: \.offset) { _, line in
                GridNowLine(now: line, lines: line.detail == nil ? 2 : 1)
            }
        }
        .accessibilityHidden(true)
    }
}

private struct GridNowLine: View {
    let now: SDUIGridNow
    let lines: Int

    @Environment(\.theme) private var theme

    private var alert: Color? { Roles.canonicalTone(now.tone) == "accent" ? nil : theme.tone(now.tone) }
    private var ink: Color { alert ?? (now.tone == "neutral" ? theme.muted : theme.foreground) }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
            if let icon = now.icon {
                Image(systemName: SymbolName.resolve(icon))
                    .foregroundStyle(theme.tone(now.tone) ?? theme.muted)
            }
            text
                .lineLimit(lines)
                .truncationMode(.tail)
                .help([now.text, now.detail].compactMap { $0 }.joined(separator: SDUIItem.separator))
        }
    }

    private var text: Text {
        let head = Text(now.text).foregroundStyle(ink)
        let rest = Text(now.detail.map { SDUIItem.separator + $0 } ?? "").foregroundStyle(alert ?? theme.muted)
        return Text("\(head)\(rest)")
    }
}
