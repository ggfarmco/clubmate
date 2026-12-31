import SwiftUI

public struct FlowLayout: Layout {
    let spacing: CGFloat
    let rowSpacing: CGFloat
    let centred: Bool
    let hugs: Bool

    /// `centred` puts the views of one row on one middle line, not on one top edge. `hugs` takes the width of the widest row, not
    /// the width it is offered.
    public init(spacing: CGFloat, rowSpacing: CGFloat? = nil, centred: Bool = false, hugs: Bool = false) {
        self.spacing = spacing
        self.hugs = hugs
        self.rowSpacing = rowSpacing ?? spacing
        self.centred = centred
    }

    public func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let frames = frames(subviews, width: proposal.width ?? .infinity)
        let width = frames.map(\.maxX).max() ?? 0
        return CGSize(width: hugs ? width : proposal.width ?? width, height: frames.map(\.maxY).max() ?? 0)
    }

    public func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (subview, frame) in zip(subviews, frames(subviews, width: bounds.width)) {
            subview.place(at: CGPoint(x: bounds.minX + frame.minX, y: bounds.minY + frame.minY), proposal: ProposedViewSize(frame.size))
        }
    }

    private func frames(_ subviews: Subviews, width: CGFloat) -> [CGRect] {
        var frames: [CGRect] = []
        var x: CGFloat = 0
        var y: CGFloat = 0
        var row: CGFloat = 0
        var first = 0
        func centre() {
            guard centred else { return }
            for index in first..<frames.count { frames[index].origin.y += (row - frames[index].height) / 2 }
            first = frames.count
        }
        for subview in subviews {
            var size = subview.sizeThatFits(.unspecified)
            if size.width > width {
                size = subview.sizeThatFits(ProposedViewSize(width: width, height: nil))
                #if os(iOS)
                size.width = min(size.width, width)
                #endif
            }
            if x > 0, x + size.width > width {
                centre()
                x = 0
                y += row + rowSpacing
                row = 0
            }
            frames.append(CGRect(origin: CGPoint(x: x, y: y), size: size))
            x += size.width + spacing
            row = max(row, size.height)
        }
        centre()
        return frames
    }
}
