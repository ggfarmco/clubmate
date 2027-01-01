import SwiftUI

import ClubmateShared

struct ChatSheet: Layout {
    let column: CGFloat
    let inset: CGFloat
    let bleed: CGFloat
    let full: Bool

    init(_ theme: Theme, bleed: Bool = false, full: Bool = false) {
        column = theme.readingColumn
        inset = Self.inset(theme)
        self.bleed = bleed ? inset : 0
        self.full = full
    }

    static func inset(_ theme: Theme) -> CGFloat {
        theme.gutter * 2
    }

    static func width(pane: CGFloat, theme: Theme) -> CGFloat {
        ReadingColumn.sheet(pane: pane, column: theme.readingColumn, inset: inset(theme))
    }

    static func css(_ theme: Theme) -> String {
        ReadingColumn.sheetCSS(column: theme.readingColumn, inset: inset(theme))
    }

    private func inner(_ pane: CGFloat) -> CGFloat {
        (full ? max(0, pane - inset * 2) : ReadingColumn.sheet(pane: pane, column: column, inset: inset)) + bleed * 2
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let child = subviews.first else { return .zero }
        guard let pane = proposal.width, pane.isFinite else {
            let size = child.sizeThatFits(proposal)
            return CGSize(width: size.width + (inset - bleed) * 2, height: size.height)
        }
        return CGSize(width: pane, height: child.sizeThatFits(ProposedViewSize(width: inner(pane), height: proposal.height)).height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let width = inner(bounds.width)
        let x = bounds.minX + ((bounds.width - width) / 2).rounded(.down)
        for child in subviews {
            child.place(at: CGPoint(x: x, y: bounds.minY), proposal: ProposedViewSize(width: width, height: bounds.height))
        }
    }
}

/// A column of a page starts where the text of a chat starts.
struct OnChatSheet: ViewModifier {
    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        ChatSheet(theme) { content.frame(maxWidth: .infinity, alignment: .leading) }
    }
}

struct ChatSheetDock: ViewModifier {
    let on: Bool

    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        if on {
            ChatSheet(theme, bleed: true) { content.frame(maxWidth: .infinity, alignment: .leading) }
        } else {
            content
        }
    }
}
