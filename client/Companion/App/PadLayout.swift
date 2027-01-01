import SwiftUI
import UIKit

import CompanionKit

enum PadLayout {
    static let measure: CGFloat = 780
    static let margin: CGFloat = 28
    /// The one column of a card, with its margins.
    static let cardColumn: CGFloat = 720 + 2 * margin
    static let aside: CGFloat = 240
    static let asideGap: CGFloat = 40
    static let wide: CGFloat = measure + asideGap + aside
    static let asideFrom: CGFloat = wide + 2 * margin
    static let headerIdeal: CGFloat = 2000

    static func on(_ sizeClass: UserInterfaceSizeClass?) -> Bool {
        UIDevice.current.userInterfaceIdiom == .pad && sizeClass == .regular
    }

    /// The message field has the row of the iPhone: on each iPhone, and in a narrow window of the iPad.
    /// The size class of a sheet is compact also in a wide window, so the layout of the window decides.
    static func phoneRow(_ layout: CompanionLayout) -> Bool {
        UIDevice.current.userInterfaceIdiom != .pad || layout == .compact
    }

    static func prose(_ detail: CGFloat) -> CGFloat {
        max(0, min(measure, detail - 2 * margin))
    }

    static func asideShown(_ detail: CGFloat, aside: Bool) -> Bool {
        aside && detail >= asideFrom
    }

    static func proseLeft(_ detail: CGFloat, aside: Bool) -> CGFloat {
        asideShown(detail, aside: aside) ? (detail - wide) / 2 : max(0, (detail - prose(detail)) / 2)
    }

    static func hasAside(_ html: String?) -> Bool {
        html?.contains("<aside class=\"wiki-margin\"") == true
    }
}

private struct ChatColumn: ViewModifier {
    @Environment(\.horizontalSizeClass) private var sizeClass

    func body(content: Content) -> some View {
        content
            .frame(maxWidth: PadLayout.on(sizeClass) ? PadLayout.measure + 2 * PadLayout.margin : nil)
            .frame(maxWidth: .infinity)
    }
}

extension View {
    /// The one column of a chat, in the middle: the messages, the cards over the field and the field. Its margins are in it.
    func chatColumn() -> some View { modifier(ChatColumn()) }
}

struct PadProse: Layout {
    let aside: Bool

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? PadLayout.measure + 2 * PadLayout.margin
        let height = subviews.map { $0.sizeThatFits(ProposedViewSize(width: PadLayout.prose(width), height: nil)).height }.max() ?? 0
        return CGSize(width: width, height: height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let origin = CGPoint(x: bounds.minX + PadLayout.proseLeft(bounds.width, aside: aside), y: bounds.minY)
        for subview in subviews {
            subview.place(at: origin, proposal: ProposedViewSize(width: PadLayout.prose(bounds.width), height: bounds.height))
        }
    }
}
