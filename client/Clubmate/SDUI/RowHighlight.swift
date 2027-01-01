import SwiftUI

import ClubmateShared

struct RowHighlight: View {
    let fill: Color
    var bar: Color?
    var ring: Color?
    var edge: Color?

    @Environment(\.theme) private var theme

    static let ringWidth: CGFloat = 1
    static let barWidth: CGFloat = 2

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: theme.radius.m)
        shape.fill(fill)
            .overlay { if let edge { RowEdge(edge).clipShape(shape) } }
            .overlay { if let ring { shape.strokeBorder(ring, lineWidth: Self.ringWidth) } }
            .overlay(alignment: .leading) {
                if let bar { Capsule().fill(bar).frame(width: Self.barWidth).padding(.vertical, theme.spacing.s) }
            }
            .padding(.vertical, 1)
    }
}

private struct RowHighlighted: ViewModifier {
    let highlight: RowHighlight
    let text: CGFloat?

    @Environment(\.theme) private var theme
    @Environment(\.rowText) private var rowText

    func body(content: Content) -> some View {
        content.background { highlight.padding(.horizontal, (text ?? rowText) - theme.spacing.m) }
    }
}

extension View {
    func rowHighlight(_ fill: Color, bar: Color? = nil, ring: Color? = nil, edge: Color? = nil, text: CGFloat? = nil) -> some View {
        modifier(RowHighlighted(highlight: RowHighlight(fill: fill, bar: bar, ring: ring, edge: edge), text: text))
    }
}

extension EnvironmentValues {
    var rowText: CGFloat { theme.gutter + (sidebarSlot == nil ? 0 : theme.spacing.m) }
}
