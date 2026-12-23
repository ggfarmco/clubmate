import SwiftUI

public struct LabelledRows: Layout {
    public enum Role: Sendable {
        case full
        case label
        case content
    }

    public struct RoleKey: LayoutValueKey {
        public static let defaultValue = Role.full
    }

    let rowGap: CGFloat
    let columnGap: CGFloat
    let labelGap: CGFloat
    let shortLabel: CGFloat

    static let narrow: CGFloat = 240

    public init(rowGap: CGFloat, columnGap: CGFloat, labelGap: CGFloat, shortLabel: CGFloat) {
        self.rowGap = rowGap
        self.columnGap = columnGap
        self.labelGap = labelGap
        self.shortLabel = shortLabel
    }

    public static func stacks(label: CGFloat, width: CGFloat, gap: CGFloat, short: CGFloat) -> Bool {
        label > short && width - label - gap < narrow
    }

    public func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let placed = frames(proposal.width, subviews)
        return CGSize(width: placed.map(\.maxX).max() ?? 0, height: placed.map(\.maxY).max() ?? 0)
    }

    public func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (subview, frame) in zip(subviews, frames(bounds.width, subviews)) {
            subview.place(at: CGPoint(x: bounds.minX + frame.minX, y: bounds.minY + frame.minY), proposal: ProposedViewSize(frame.size))
        }
    }

    public func explicitAlignment(of guide: VerticalAlignment, in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGFloat? {
        guard guide == .firstTextBaseline, let first = subviews.first, let frame = frames(bounds.width, subviews).first else { return nil }
        return bounds.minY + frame.minY + first.dimensions(in: ProposedViewSize(frame.size))[.firstTextBaseline]
    }

    private func frames(_ wanted: CGFloat?, _ subviews: Subviews) -> [CGRect] {
        let label = subviews.filter { $0[RoleKey.self] == .label }.map { $0.sizeThatFits(.unspecified).width }.max() ?? 0
        let width = wanted ?? .infinity
        let stacked = Self.stacks(label: label, width: width, gap: columnGap, short: shortLabel)
        var frames: [CGRect] = []
        var y: CGFloat = 0
        var index = 0
        while index < subviews.count {
            if index > 0 { y += rowGap }
            let first = subviews[index]
            guard first[RoleKey.self] == .label, index + 1 < subviews.count else {
                let size = first.sizeThatFits(Self.proposal(width))
                frames.append(CGRect(origin: CGPoint(x: 0, y: y), size: size))
                y += size.height
                index += 1
                continue
            }
            let content = subviews[index + 1]
            let head = first.sizeThatFits(Self.proposal(stacked ? width : label))
            if stacked {
                let size = content.sizeThatFits(Self.proposal(width))
                frames.append(CGRect(origin: CGPoint(x: 0, y: y), size: head))
                frames.append(CGRect(origin: CGPoint(x: 0, y: y + head.height + labelGap), size: size))
                y += head.height + labelGap + size.height
            } else {
                let proposal = Self.proposal(max(0, width - label - columnGap))
                let size = content.sizeThatFits(proposal)
                let up = first.dimensions(in: ProposedViewSize(head))[.firstTextBaseline]
                let across = content.dimensions(in: proposal)[.firstTextBaseline]
                let line = max(up, across)
                frames.append(CGRect(origin: CGPoint(x: 0, y: y + line - up), size: head))
                frames.append(CGRect(origin: CGPoint(x: label + columnGap, y: y + line - across), size: size))
                y += max(line - up + head.height, line - across + size.height)
            }
            index += 2
        }
        return frames
    }

    private static func proposal(_ width: CGFloat) -> ProposedViewSize {
        width.isFinite ? ProposedViewSize(width: width, height: nil) : .unspecified
    }
}
