import AppKit
import SwiftUI

import ClubmateKit

struct EventRow: View {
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
                    .frame(width: 16)
            }
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                line
                    .fixedSize(horizontal: false, vertical: true)
                if let excerpt = item.excerpt {
                    Text(excerpt)
                        .foregroundStyle(item.faint ? theme.faint : theme.text2)
                        .lineLimit(2)
                        .truncationMode(.tail)
                        .fixedSize(horizontal: false, vertical: true)
                        .help(excerpt)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let badge = item.badge {
                BadgeLabel(text: badge, tone: theme.tone(item.tone) ?? theme.accentInk)
                    .fixedSize()
            }
        }
        .font(theme.ui)
        .padding(.horizontal, theme.gutter)
        .padding(.vertical, theme.spacing.s)
        .modifier(RowChrome(selected: selected, active: active, cursor: cursor, hovering: $hovering, action: action))
        .testRow(item.id, label: item.label, selected: selected, focused: cursor, keyCap: keyCap, hovered: hovering)
    }

    private var line: Text {
        let label = Text(item.label)
            .font(item.strong ? theme.strong : theme.ui)
            .foregroundStyle(item.faint ? theme.faint : item.strong ? theme.foreground : theme.muted)
        let detail = Text(item.detail.map { " " + $0 } ?? "")
            .foregroundStyle(item.faint ? theme.faint : item.strong ? theme.text2 : theme.muted)
        return Text("\(label)\(detail)")
    }

    static func leadWidth(_ items: [SDUIItem], theme: Theme) -> CGFloat? {
        guard let longest = items.compactMap(\.lead).max(by: { $0.count < $1.count }) else { return nil }
        let text = (longest as NSString).size(withAttributes: [.font: theme.nsFont(size: theme.uiSize - 1, bold: false)]).width
        return max(theme.uiSize * 3, text.rounded(.up) + 1)
    }
}

struct RowChrome: ViewModifier {
    let selected: Bool
    let active: Bool
    let cursor: Bool
    @Binding var hovering: Bool
    let action: () -> Void

    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        content
            .background(background, ignoresSafeAreaEdges: [])
            .overlay {
                if cursor && !selected { Rectangle().strokeBorder(theme.accent, lineWidth: theme.focusRing) }
            }
            .overlay(alignment: .leading) {
                if selected && active { theme.accent.frame(width: 2) }
            }
            .contentShape(Rectangle())
            .onTapGesture(perform: action)
            .onHover { hovering = $0 }
    }

    private var background: Color {
        if selected { return active ? theme.selected : theme.selectedIdle }
        return hovering ? theme.hover : .clear
    }
}
