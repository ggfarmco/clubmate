import AppKit
import SwiftUI

import ClubmateKit

struct EventRow: View {
    static let iconWidth: CGFloat = 16

    let item: SDUIItem
    let leadWidth: CGFloat?
    let selected: Bool
    let active: Bool
    let cursor: Bool
    let keyCap: Bool
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
            if let leadWidth {
                Text(item.lead ?? "")
                    .font(theme.uiSmall.monospacedDigit())
                    .foregroundStyle(theme.faint)
                    .lineLimit(1)
                    .frame(width: leadWidth, alignment: .trailing)
            }
            if let icon = item.icon, !icon.isEmpty {
                Image(systemName: SymbolName.resolve(icon))
                    .foregroundStyle(theme.tone(item.tone) ?? (item.strong ? theme.foreground : theme.faint))
                    .frame(width: Self.iconWidth)
            }
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                line
                    .fixedSize(horizontal: false, vertical: true)
                if let excerpt = item.excerpt {
                    Text(excerpt)
                        .foregroundStyle(item.faint ? theme.faint : item.excerptTone == "neutral" ? theme.muted : theme.tone(item.excerptTone) ?? theme.text2)
                        .lineLimit(2)
                        .truncationMode(.tail)
                        .fixedSize(horizontal: false, vertical: true)
                        .help(excerpt)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let badge = item.badge {
                BadgeLabel(text: badge, tone: item.tone == "neutral" ? nil : theme.tone(item.tone) ?? theme.accentInk)
                    .fixedSize()
            }
        }
        .font(theme.ui)
        .padding(.leading, item.under ? theme.spacing.section : 0)
        .padding(.horizontal, theme.gutter)
        .padding(.vertical, theme.spacing.s)
        .modifier(RowChrome(selected: selected, active: active, cursor: cursor, hovering: $hovering, action: action))
        .testRow(item.id, label: item.label, selected: selected, focused: cursor, keyCap: keyCap, hovered: hovering)
    }

    private var line: Text {
        let label = Text(item.label)
            .font(item.strong ? theme.strong : theme.ui)
            .foregroundStyle(item.faint ? theme.faint : item.strong ? theme.foreground : theme.muted)
        let detail = Text(item.detail.map { (item.under ? SDUIItem.separator : " ") + $0 } ?? "")
            .foregroundStyle(item.faint ? theme.faint : item.strong ? theme.text2 : theme.muted)
        return Text("\(label)\(detail)")
    }

    static func leadWidth(_ items: [SDUIItem], widest: String?, theme: Theme) -> CGFloat? {
        guard let longest = (items.compactMap(\.lead) + [widest].compactMap(\.self)).max(by: { $0.count < $1.count }) else { return nil }
        let text = (longest as NSString).size(withAttributes: [.font: theme.nsFont(size: theme.uiSize - 1, bold: false)]).width
        return max(theme.eventLead, text.rounded(.up) + 1)
    }
}

struct CellColumns: Layout {
    var wideFirst = false

    private static let gap: CGFloat = 12

    private func widths(_ count: Int, _ total: CGFloat) -> [CGFloat] {
        guard wideFirst else { return shares(count, total) }
        let all = shares(count + 1, total)
        return [all[0] + Self.gap + all[1]] + all.dropFirst(2)
    }

    private func shares(_ count: Int, _ total: CGFloat) -> [CGFloat] {
        let room = max(0, total - Self.gap * CGFloat(max(0, count - 1)))
        let share = room / CGFloat(max(1, count * 3 - 1))
        return (0 ..< count).map { share * ($0 == 0 ? 2 : 3) }
    }

    private func height(_ subviews: Subviews, _ widths: [CGFloat]) -> CGFloat {
        zip(subviews, widths).map { $0.sizeThatFits(.init(width: $1, height: nil)).height }.max() ?? 0
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache _: inout Void) -> CGSize {
        let width = proposal.replacingUnspecifiedDimensions(by: CGSize(width: 480, height: 0)).width
        return CGSize(width: width, height: height(subviews, widths(subviews.count, width)))
    }

    func placeSubviews(in bounds: CGRect, proposal _: ProposedViewSize, subviews: Subviews, cache _: inout Void) {
        var x = bounds.minX
        for (view, width) in zip(subviews, widths(subviews.count, bounds.width)) {
            view.place(at: CGPoint(x: x, y: bounds.minY), proposal: .init(width: width, height: nil))
            x += width + Self.gap
        }
    }
}

struct CellsRow: View {
    let item: SDUIItem
    let ruled: Bool
    let selected: Bool
    let active: Bool
    let cursor: Bool
    let keyCap: Bool
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        CellColumns {
            Text(item.label)
                .font(theme.strong)
                .foregroundStyle(item.faint ? theme.muted : theme.foreground)
                .fixedSize(horizontal: false, vertical: true)
            ForEach(Array(item.cells.enumerated()), id: \.offset) { _, cell in
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    Text(cell.text)
                        .foregroundStyle(theme.tone(cell.tone) ?? (item.faint ? theme.muted : theme.foreground))
                        .fixedSize(horizontal: false, vertical: true)
                    if let detail = cell.detail {
                        Text(detail)
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.muted)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
        }
        .font(theme.ui)
        .padding(.horizontal, theme.gutter)
        .padding(.vertical, theme.spacing.l)
        .modifier(RowChrome(selected: selected, active: active, cursor: cursor, hovering: $hovering, action: action))
        .overlay(alignment: .top) {
            if ruled { theme.border.frame(height: 1).padding(.horizontal, theme.gutter) }
        }
        .testRow(item.id, label: item.label, selected: selected, focused: cursor, keyCap: keyCap, hovered: hovering)
    }
}

extension EnvironmentValues {
    @Entry var rowOutset: CGFloat = 0
}

struct RowChrome: ViewModifier {
    let selected: Bool
    let active: Bool
    let cursor: Bool
    var soft = false
    var inside = false
    @Binding var hovering: Bool
    let action: () -> Void

    @Environment(\.theme) private var theme
    @Environment(\.rowOutset) private var outset
    @Environment(\.sidebarSlot) private var sidebarSlot

    func body(content: Content) -> some View {
        content
            .background { background.padding(.horizontal, -outset) }
            .overlay {
                if cursor && !selected { Rectangle().strokeBorder(theme.accent, lineWidth: theme.focusRing) }
            }
            .overlay(alignment: .leading) {
                if selected && !soft && (active || sidebarSlot != nil) { theme.accent.frame(width: 2).offset(x: -outset) }
            }
            .contentShape(Rectangle())
            .onTapGesture(perform: action)
            .onHover { hovering = $0 }
    }

    private var background: Color {
        if selected { return active && !soft ? theme.selected : theme.selectedIdle }
        if inside { return theme.selectedIdle }
        return hovering ? theme.hover : .clear
    }
}
