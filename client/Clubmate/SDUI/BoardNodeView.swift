import AppKit
import SwiftUI

import ClubmateKit

@MainActor @Observable final class BoardViews {
    static let shared = BoardViews()

    private var cursors: [String: SDUIBoardCursor] = [:]

    func cursor(_ id: String, in board: SDUIBoard) -> SDUIBoardCursor {
        cursors[id]?.resolved(in: board) ?? SDUIBoardCursor(board)
    }

    func move(_ id: String, _ move: SDUIBoardCursor.Move, in board: SDUIBoard) {
        var cursor = self.cursor(id, in: board)
        cursor.move(move, in: board)
        cursors[id] = cursor
    }

    func enter(_ id: String, _ column: String, in board: SDUIBoard) {
        var cursor = self.cursor(id, in: board)
        cursor.enter(column, in: board)
        cursors[id] = cursor
    }

    func point(_ id: String, at card: String, in column: String, board: SDUIBoard) {
        var cursor = self.cursor(id, in: board)
        cursor.point(at: card, in: column)
        cursors[id] = cursor
    }
}

struct BoardNodeView: View {
    let node: SDUINode

    @FocusState private var focused: Bool
    @Environment(\.isFocused) private var paneFocused
    @Environment(\.paneFocusOwner) private var focusOwner
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.openActivity) private var openActivity
    @Environment(\.keysHints) private var keysHints
    @Environment(\.keysHandle) private var keysHandle
    @Environment(\.keysFocused) private var keysFocused
    @Environment(\.theme) private var theme

    private var id: String { node.id ?? "" }
    private var views: BoardViews { .shared }

    var body: some View {
        let board = node.board() ?? SDUIBoard(columns: [])
        let cursor = views.cursor(id, in: board)
        let k = theme.uiSize / 12
        ScrollViewReader { proxy in
            ScrollView(.horizontal) {
                HStack(alignment: .top, spacing: theme.spacing.l) {
                    ForEach(board.columns) { column in
                        let here = cursor.column == column.id
                        BoardColumnView(column: column, cursor: here ? cursor.card : nil, here: here, focused: focused, k: k) { card in
                            focused = true
                            guard let card else { return views.enter(id, column.id, in: board) }
                            views.point(id, at: card.id, in: column.id, board: board)
                            open(card)
                        }
                        .equatable()
                        .id(column.id)
                    }
                }
                .padding(.horizontal, theme.gutter)
                .padding(.vertical, theme.spacing.l)
            }
            .scrollIndicators(.hidden)
            .onChange(of: cursor.column) { _, column in
                proxy.scrollTo(column)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .keyMonitor(active: focused) { event in
            guard event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty else { return keysHandle?(event) ?? false }
            switch event.charactersIgnoringModifiers {
            case "j": views.move(id, .down, in: board)
            case "k": views.move(id, .up, in: board)
            case "h": views.move(id, .left, in: board)
            case "l": views.move(id, .right, in: board)
            default:
                guard event.keyCode == 36 || event.keyCode == 76 else { return keysHandle?(event) ?? false }
                guard let card = board.columns.first(where: { $0.id == cursor.column })?.cards.first(where: { $0.id == cursor.card }) else { return false }
                open(card)
            }
            return true
        }
        .reportsFocus(keysHints.map(FocusedPane.keys) ?? .board, focused)
        .onChange(of: paneFocused) { _, value in
            if value, focusOwner == nil || focusOwner == node.id { focused = true }
        }
        .onChange(of: keysFocused, initial: true) { _, value in
            if value { focused = true }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Board")
    }

    private func open(_ card: SDUIBoardCard) {
        if let activity = card.activity { openActivity?(activity) }
        dispatch(node, .named(node.string("action") ?? "open", .string(card.id)))
    }
}

private struct BoardColumnView: View, Equatable {
    let column: SDUIBoardColumn
    let cursor: String?
    let here: Bool
    let focused: Bool
    let k: CGFloat
    let pick: (SDUIBoardCard?) -> Void

    @Environment(\.theme) private var theme

    nonisolated static func == (lhs: BoardColumnView, rhs: BoardColumnView) -> Bool {
        lhs.column == rhs.column && lhs.cursor == rhs.cursor && lhs.here == rhs.here && lhs.focused == rhs.focused && lhs.k == rhs.k
    }

    private var collapsed: Bool { column.rail && !here }

    var body: some View {
        Group {
            if collapsed {
                rail
            } else {
                full
            }
        }
        .background(theme.surface1, in: .rect(cornerRadius: theme.radius.l))
        .contentShape(.rect(cornerRadius: theme.radius.l))
        .onTapGesture { pick(nil) }
        .overlay {
            if here {
                RoundedRectangle(cornerRadius: theme.radius.l).strokeBorder(focused ? theme.accent : theme.border, lineWidth: focused ? theme.focusRing : 1)
            }
        }
        .frame(maxHeight: .infinity, alignment: .top)
        .testRow(column.id, label: "\(column.title) \(column.count)", selected: here, focused: here && focused)
    }

    private var rail: some View {
        VStack(spacing: theme.spacing.l) {
            Text("\(column.count)")
                .font(theme.count)
                .monospacedDigit()
                .foregroundStyle(theme.muted)
            VerticalLayout {
                Text(column.title)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
                    .fixedSize()
                    .rotationEffect(.degrees(-90))
            }
        }
        .padding(.vertical, theme.spacing.xl)
        .frame(width: 40 * k)
        .frame(maxHeight: .infinity, alignment: .top)
    }

    private var full: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: theme.spacing.m) {
                Image(systemName: Self.icon(column.kind))
                    .font(theme.uiSmall)
                    .foregroundStyle(column.kind == "needsYou" && column.count > 0 ? theme.warningInk : theme.muted)
                    .accessibilityHidden(true)
                Text(column.title)
                    .font(theme.uiSmallStrong)
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
                Spacer(minLength: 0)
                Text("\(column.count)")
                    .font(theme.count)
                    .monospacedDigit()
                    .foregroundStyle(column.kind == "needsYou" && column.count > 0 ? theme.warningInk : theme.muted)
            }
            .padding(.horizontal, theme.spacing.xl)
            .padding(.vertical, theme.spacing.l)
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: theme.spacing.m) {
                        ForEach(rows) { row in
                            switch row {
                            case .group(let group):
                                BoardGroupHeader(group: group)
                            case .card(let card):
                                BoardCardView(card: card, cursor: cursor == card.id, focused: focused, k: k) { pick(card) }
                                    .id(card.id)
                            }
                        }
                        if column.more > 0 {
                            Text("\(column.more) more")
                                .font(theme.uiSmall)
                                .foregroundStyle(theme.muted)
                                .padding(.horizontal, theme.spacing.xl)
                        }
                    }
                    .padding(.horizontal, theme.spacing.l)
                    .padding(.bottom, theme.spacing.l)
                }
                .onChange(of: cursor) { _, card in
                    if let card { proxy.scrollTo(card) }
                }
            }
        }
        .frame(width: 264 * k)
        .frame(maxHeight: .infinity, alignment: .top)
    }

    private static func icon(_ kind: String) -> String {
        switch kind {
        case "needsYou": "exclamationmark.circle"
        case "inProgress": "play.circle"
        default: "circle"
        }
    }

    private enum Row: Identifiable {
        case group(SDUIBoardGroup)
        case card(SDUIBoardCard)

        var id: String {
            switch self {
            case .group(let group): "group:" + group.id
            case .card(let card): card.id
            }
        }
    }

    private var rows: [Row] {
        guard !column.groups.isEmpty else { return column.cards.map(Row.card) }
        let known = Set(column.groups.map(\.id))
        let loose = column.cards.filter { $0.group.map(known.contains) != true }.map(Row.card)
        let grouped = column.groups.flatMap { group in
            [Row.group(group)] + column.cards.filter { $0.group == group.id }.map(Row.card)
        }
        return loose + grouped
    }
}

private struct BoardGroupHeader: View {
    let group: SDUIBoardGroup

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
            Text(group.title)
                .lineLimit(2)
                .truncationMode(.middle)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            Text(group.counts)
                .monospacedDigit()
                .lineLimit(1)
                .fixedSize()
        }
        .font(theme.uiSmallStrong)
        .foregroundStyle(theme.muted)
        .padding(.horizontal, theme.spacing.xl)
        .padding(.top, theme.spacing.m)
        .help(group.title)
        .accessibilityElement(children: .combine)
    }
}

private struct BoardCardView: View {
    let card: SDUIBoardCard
    let cursor: Bool
    let focused: Bool
    let k: CGFloat
    let open: () -> Void

    @Environment(\.theme) private var theme

    private var tone: Color? { theme.tone(card.tone == .neutral ? nil : card.tone.rawValue) }
    private var icon: String { tone == nil ? "circle" : "exclamationmark.circle" }
    private var indent: CGFloat { 12 * k + theme.spacing.m }

    var body: some View {
        Button(action: open) {
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                if let fallback = card.fallback {
                    BoardChip(fallback: fallback)
                }
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                    Image(systemName: icon)
                        .font(theme.uiSmall)
                        .foregroundStyle(tone ?? theme.muted)
                        .frame(width: 12 * k)
                        .accessibilityHidden(true)
                    Text(card.title)
                        .font(theme.ui)
                        .foregroundStyle(theme.foreground)
                        .lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if let number = card.number {
                        Text("#" + String(number))
                            .font(theme.uiSmall)
                            .monospacedDigit()
                            .foregroundStyle(theme.muted)
                            .lineLimit(1)
                            .fixedSize()
                    }
                }
                VStack(alignment: .leading, spacing: theme.spacing.s) {
                    BoardStateLine(card: card, ink: tone ?? theme.muted, k: k)
                    if !card.marks.isEmpty {
                        Text(card.marks.joined(separator: " · "))
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.muted)
                            .lineLimit(1)
                            .truncationMode(.label)
                    }
                    if let note = card.note {
                        Text(note)
                            .font(theme.uiSmall)
                            .foregroundStyle(card.live ? theme.text2 : theme.muted)
                            .lineLimit(2, reservesSpace: card.live)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .padding(.leading, indent)
            }
            .padding(.horizontal, theme.spacing.xl)
            .padding(.vertical, theme.spacing.l)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(cursor ? (focused ? theme.selected : theme.selectedIdle) : theme.surface2, in: .rect(cornerRadius: theme.radius.m))
            .overlay {
                RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(border, lineWidth: cursor && focused ? theme.focusRing : 1)
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .help(card.help ?? card.title)
        .accessibilityLabel(card.spoken())
        .testRow(card.id, label: card.title, selected: cursor, focused: cursor && focused)
    }

    private var border: Color {
        if cursor && focused { return theme.accent }
        if let tone { return theme.toneBorder(tone) }
        return theme.border
    }
}

private struct BoardStateLine: View {
    let card: SDUIBoardCard
    let ink: Color
    let k: CGFloat

    @Environment(\.theme) private var theme

    var body: some View {
        Group {
            if let parts = card.parts {
                ViewThatFits(in: .horizontal) {
                    HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                        Text(card.state).lineLimit(1)
                        Spacer(minLength: 0)
                        mark
                    }
                    VStack(alignment: .leading, spacing: 0) {
                        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                            Text(parts.who).lineLimit(1).truncationMode(.middle)
                            Spacer(minLength: 0)
                            mark
                        }
                        Text(parts.doing).lineLimit(1).minimumScaleFactor(0.9)
                    }
                }
            } else {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                    Text(card.state)
                        .lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    mark
                }
            }
        }
        .font(theme.uiSmall)
        .foregroundStyle(ink)
    }

    @ViewBuilder
    private var mark: some View {
        if !card.dots.isEmpty {
            BoardDots(dots: card.dots, k: k)
                .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 * k }
                .fixedSize()
        } else if let place = card.place {
            Text(place)
                .monospacedDigit()
                .foregroundStyle(theme.muted)
                .lineLimit(1)
                .fixedSize()
        }
    }
}

private struct BoardChip: View {
    let fallback: SDUIBoardFallback

    @Environment(\.theme) private var theme

    var body: some View {
        TimelineView(.everyMinute) { context in
            Text(fallback.chip(now: context.date))
                .font(theme.uiSmall.monospacedDigit())
                .foregroundStyle(theme.text2)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, theme.spacing.m)
                .padding(.vertical, 1)
                .background(theme.hover, in: .rect(cornerRadius: theme.radius.m))
        }
    }
}

private struct BoardDots: View {
    let dots: [SDUIBoardCard.Dot]
    let k: CGFloat

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: 3 * k) {
            ForEach(Array(dots.enumerated()), id: \.offset) { _, dot in
                switch dot {
                case .done: Circle().fill(theme.muted).frame(width: 6 * k, height: 6 * k)
                case .here: Circle().fill(theme.accent).frame(width: 7 * k, height: 7 * k)
                case .ahead: Circle().strokeBorder(theme.faint, lineWidth: 1).frame(width: 6 * k, height: 6 * k)
                case .skipped: Capsule().fill(theme.faint).frame(width: 6 * k, height: 1.5 * k)
                }
            }
        }
        .accessibilityHidden(true)
    }
}

private struct VerticalLayout: Layout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let size = subviews.first?.sizeThatFits(.unspecified) ?? .zero
        return CGSize(width: size.height, height: size.width)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: CGPoint(x: bounds.midX, y: bounds.midY), anchor: .center, proposal: .unspecified)
    }
}
