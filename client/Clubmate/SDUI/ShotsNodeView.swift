import AppKit
import SwiftUI

import ClubmateKit

struct ShotsNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme

    private var viewer: String { node.id ?? "shots" }

    var body: some View {
        let shots = node.shots
        let pictures = SDUIShot.pictures(shots)
        let sides = shots.contains { $0.before != nil }
        ShotsLayout(groups: shots.map(Self.aspects), label: theme.rowHeight, side: sides ? theme.rowHeight : 0, gap: theme.spacing.xl) {
            ForEach(Array(shots.enumerated()), id: \.offset) { index, shot in
                Text(shot.label)
                    .font(theme.ui)
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
                    .help(shot.label)
                    .accessibilityHidden(true)
                    .testNode("\(viewer)/label#\(index)", role: "text", label: shot.label)
            }
            ForEach(Array(pictures.enumerated()), id: \.offset) { index, picture in
                ImageButton(image: picture.image, open: { ImageViewer.shared.open(message: viewer, path: picture.image.path) }) { image, _ in
                    VStack(alignment: .leading, spacing: 0) {
                        image.frame(maxWidth: .infinity, maxHeight: .infinity)
                        if sides {
                            Text(picture.side?.rawValue ?? "")
                                .font(theme.ui)
                                .foregroundStyle(theme.muted)
                                .lineLimit(1)
                                .frame(height: theme.rowHeight, alignment: .leading)
                        }
                    }
                }
                .help(picture.name)
                .accessibilityLabel(picture.name)
                .testNode("\(viewer)#\(index)", role: "image", label: picture.name)
            }
        }
        .sheet(item: ImageViewer.shared.binding(message: viewer)) { shown in
            ShotViewer(pictures: pictures, first: pictures.firstIndex { $0.image.path == shown.path } ?? 0, size: NSApp.keyWindow?.contentLayoutRect.size)
        }
    }

    private static func aspects(_ shot: SDUIShot) -> [Double] {
        [shot.before, shot.after].compactMap { $0 }.map { $0.aspect ?? 1.6 }
    }
}

private struct ShotsLayout: Layout {
    let groups: [[Double]]
    let label: CGFloat
    let side: CGFloat
    let gap: CGFloat

    private static let ideal: CGFloat = 800

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width.flatMap { $0.isFinite ? $0 : nil } ?? Self.ideal
        let rows = ShotRows(groups: groups, width: width)
        return CGSize(width: width, height: CGFloat(rows.rows) * (label + rows.height + side) + CGFloat(max(0, rows.rows - 1)) * gap)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let rows = ShotRows(groups: groups, width: bounds.width)
        let step = label + rows.height + side + gap
        for (subview, tile) in zip(subviews, rows.labels) {
            subview.place(at: CGPoint(x: bounds.minX + tile.x, y: bounds.minY + CGFloat(tile.row) * step), proposal: ProposedViewSize(width: tile.width, height: label))
        }
        for (subview, tile) in zip(subviews.dropFirst(rows.labels.count), rows.tiles) {
            subview.place(at: CGPoint(x: bounds.minX + tile.x, y: bounds.minY + CGFloat(tile.row) * step + label), proposal: ProposedViewSize(width: tile.width, height: rows.height + side))
        }
    }
}

private struct ShotViewer: View {
    let pictures: [SDUIShot.Picture]
    let size: CGSize?

    @State private var index: Int
    @State private var loaded: [String: TranscriptImage] = [:]

    init(pictures: [SDUIShot.Picture], first: Int, size: CGSize?) {
        self.pictures = pictures
        self.size = size
        _index = State(initialValue: first)
    }

    var body: some View {
        if pictures.indices.contains(index) {
            let picture = pictures[index]
            let path = picture.image.path
            let shown = TranscriptImages.shared.cached(path: path) ?? loaded[path]
            let image: CGImage? = if case .image(let cg) = shown { cg } else { nil }
            let missing = if case .missing = shown { true } else { false }
            ZoomSheet(title: picture.label.isEmpty ? "Screenshot" : picture.label, image: image, missing: missing, scale: NSScreen.main?.backingScaleFactor ?? 2, size: size, gallery: ZoomGallery(index: index, count: pictures.count, side: picture.side, other: picture.other) { index = $0 })
                .task(id: path) { loaded[path] = await TranscriptImages.shared.image(path: path) }
        }
    }
}

struct ZoomGallery {
    let index: Int
    let count: Int
    let side: SDUIShot.Side?
    let other: Int?
    let show: @MainActor (Int) -> Void

    @MainActor
    func turn(_ event: NSEvent) -> Bool {
        guard event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty else { return false }
        switch event.keyCode {
        case 123: show((index + count - 1) % count)
        case 124: show((index + 1) % count)
        default: return false
        }
        return true
    }

    @MainActor @ViewBuilder var sides: some View {
        if let side, let other {
            SegmentedChoice(title: "Before or after", selection: side, options: [(.before, "Before"), (.after, "After")]) { _ in show(other) }
        }
        if count > 1 { GalleryNote(text: "\(index + 1) of \(count)") }
    }

    @MainActor @ViewBuilder var hint: some View {
        if count > 1 { GalleryNote(text: "← → all pictures") }
    }
}

private struct GalleryNote: View {
    let text: String

    @Environment(\.theme) private var theme

    var body: some View {
        Text(text)
            .font(theme.ui)
            .foregroundStyle(theme.muted)
            .lineLimit(1)
            .fixedSize()
            .padding(.horizontal, theme.spacing.s)
    }
}
