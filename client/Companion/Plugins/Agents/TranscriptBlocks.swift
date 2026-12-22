import SwiftUI

import CompanionKit

struct TranscriptBlocks: View, Equatable {
    let blocks: [[TranscriptRow]]
    let anchor: String?
    let space: String
    let moved: @MainActor (Double, Double) -> Void

    nonisolated static func == (a: Self, b: Self) -> Bool {
        a.blocks == b.blocks && a.anchor == b.anchor && a.space == b.space
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(blocks, id: \.[0].id) { block in
                Group {
                    if block.count == 2 {
                        HStack(alignment: .top, spacing: 10) {
                            RowView(row: block[0]).equatable()
                            RowView(row: block[1]).equatable()
                        }
                    } else {
                        RowView(row: block[0]).equatable()
                    }
                }
                .background {
                    if block.contains(where: { $0.id == anchor }) {
                        Color.clear.onGeometryChange(for: Double.self) { $0.frame(in: .named(space)).minY } action: { old, new in
                            moved(old, new)
                        }
                    }
                }
            }
        }
    }
}

extension View {
    func followingRows(_ count: Int, echoes: Int, atBottom: @escaping () -> Bool, follow: @escaping () -> Void) -> some View {
        onChange(of: count) {
            if atBottom() { follow() }
        }
        .onChange(of: echoes) { old, new in
            if new > old { follow() }
        }
    }

    func wholeWidth() -> some View {
        WholeWidth { self }
    }
}

private struct WholeWidth: Layout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        subviews.first?.sizeThatFits(ProposedViewSize(width: proposal.width?.rounded(.down), height: proposal.height)) ?? .zero
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(width: proposal.width?.rounded(.down), height: proposal.height))
    }
}
