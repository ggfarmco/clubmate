import SwiftUI

import ClubmateKit

enum RowPart: Equatable {
    case plain
    case mark(resting: Bool)
    case words
    case short
    case total

    var isMark: Bool { self == .mark(resting: true) || self == .mark(resting: false) }
}

struct RowPartKey: LayoutValueKey {
    static let defaultValue = RowPart.plain
}

struct RowLayout: Layout {
    let hasDetail: Bool
    let lead: CGFloat
    let spacing: CGFloat
    let keptLabel: CGFloat
    let keptDetail: CGFloat
    var foldable: [Bool] = []

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let sizes = subviews.map { $0.sizeThatFits(.unspecified) }
        let height = sizes.map(\.height).max() ?? 0
        if let width = proposal.width, width.isFinite { return CGSize(width: max(width, 0), height: height) }
        let parts = parts(sizes.map(\.width))
        let detail = parts.detail.map { $0 + gap(parts) } ?? 0
        return CGSize(width: parts.label + trailing(parts) + detail, height: height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        guard let first = subviews.first else { return }
        guard subviews.allSatisfy({ $0[RowPartKey.self] == .plain }) else { return placeParts(in: bounds, subviews: subviews) }
        let all = parts(subviews.map { $0.sizeThatFits(.unspecified).width })
        let folds = !RowFit.badgesFit(available: bounds.width, label: all.label, badges: trailing(all), detail: all.detail, gap: gap(all), keptLabel: keptLabel, keptDetail: keptDetail)
        let fold = all.badges.indices.map { folds && foldable.indices.contains($0) && foldable[$0] }
        let parts = Parts(label: all.label, badges: all.badges.indices.filter { !fold[$0] }.map { all.badges[$0] }, detail: all.detail)
        let available = bounds.width - trailing(parts)
        let fit = RowFit.widths(available: available, label: parts.label, detail: parts.detail, gap: gap(parts), keptLabel: keptLabel, keptDetail: keptDetail)
        first.place(at: CGPoint(x: bounds.minX, y: bounds.midY), anchor: .leading, proposal: ProposedViewSize(width: fit.label, height: bounds.height))
        var x = bounds.maxX
        if hasDetail, let detail = subviews.last {
            detail.place(at: CGPoint(x: x, y: bounds.midY), anchor: .trailing, proposal: ProposedViewSize(width: fit.detail ?? 0, height: bounds.height))
            if let shown = fit.detail { x -= shown + spacing }
        }
        for (index, badge) in subviews.dropFirst().prefix(all.badges.count).enumerated().reversed() {
            if fold[index] {
                badge.place(at: CGPoint(x: bounds.maxX, y: bounds.midY), anchor: .trailing, proposal: .zero)
                continue
            }
            let size = badge.sizeThatFits(.unspecified)
            badge.place(at: CGPoint(x: x, y: bounds.midY), anchor: .trailing, proposal: ProposedViewSize(size))
            x -= size.width + spacing
        }
    }

    private func placeParts(in bounds: CGRect, subviews: Subviews) {
        let plain = subviews.filter { $0[RowPartKey.self] == .plain }
        let marks = subviews.filter { $0[RowPartKey.self].isMark }
        let words = subviews.first { $0[RowPartKey.self] == .words }
        let short = subviews.first { $0[RowPartKey.self] == .short }
        let total = subviews.first { $0[RowPartKey.self] == .total }
        guard let label = plain.first else { return }
        let badges = Array(plain.dropFirst())
        let width = label.sizeThatFits(.unspecified).width
        let resting = taken(marks.filter { $0[RowPartKey.self] == .mark(resting: true) })
        let fit = { (badges: [LayoutSubview]) in
            RowFit.waits(available: bounds.width - resting - taken(badges), label: width, keptLabel: keptLabel, words: words?.sizeThatFits(.unspecified).width ?? 0, short: short?.sizeThatFits(.unspecified).width ?? 0, total: total?.sizeThatFits(.unspecified).width, gap: spacing)
        }
        let lasting = badges.indices.filter { !foldable.indices.contains($0) || !foldable[$0] }.map { badges[$0] }
        let folds = fit(badges).short
        let form = fit(folds ? lasting : badges)
        let shown = (folds ? lasting : badges) + marks + [words == nil || form.short ? short : words, words != nil && !form.total ? nil : total].compactMap(\.self)
        var x = bounds.maxX
        for part in shown.reversed() {
            let size = part.sizeThatFits(.unspecified)
            part.place(at: CGPoint(x: x, y: bounds.midY), anchor: .trailing, proposal: ProposedViewSize(size))
            x -= size.width + spacing
        }
        label.place(at: CGPoint(x: bounds.minX, y: bounds.midY), anchor: .leading, proposal: ProposedViewSize(width: max(0, min(width, x - bounds.minX)), height: bounds.height))
        for part in subviews where part != label && !shown.contains(part) {
            part.place(at: CGPoint(x: bounds.maxX, y: bounds.midY), anchor: .trailing, proposal: .zero)
        }
    }

    private func taken(_ parts: [LayoutSubview]) -> CGFloat {
        parts.reduce(0) { $0 + $1.sizeThatFits(.unspecified).width + spacing }
    }

    private struct Parts {
        let label: CGFloat
        let badges: [CGFloat]
        let detail: CGFloat?
    }

    private func parts(_ widths: [CGFloat]) -> Parts {
        guard let label = widths.first else { return Parts(label: 0, badges: [], detail: nil) }
        let rest = Array(widths.dropFirst())
        return Parts(label: label, badges: hasDetail ? rest.dropLast() : rest, detail: hasDetail ? rest.last : nil)
    }

    private func trailing(_ parts: Parts) -> CGFloat {
        parts.badges.isEmpty ? 0 : lead + parts.badges.reduce(0, +) + spacing * CGFloat(parts.badges.count - 1)
    }

    private func gap(_ parts: Parts) -> CGFloat {
        parts.badges.isEmpty ? lead : spacing
    }
}
