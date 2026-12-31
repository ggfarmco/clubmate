import SwiftUI

/// Gives its view the width it wants, up to a limit. A frame with maxWidth takes the limit also when the view is narrower.
public struct AtMostWidth: Layout {
    let limit: CGFloat

    public init(_ limit: CGFloat) {
        self.limit = limit
    }

    public func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let view = subviews.first else { return .zero }
        let width = min(view.sizeThatFits(.unspecified).width, limit, proposal.width ?? .infinity)
        return view.sizeThatFits(ProposedViewSize(width: width, height: proposal.height))
    }

    public func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
    }
}
