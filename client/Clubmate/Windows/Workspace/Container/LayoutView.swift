import AppKit
import SwiftUI

import ClubmateKit

struct LayoutView: View {
    let store: WorkspaceUIStore
    let flash: (ContainerNote?) -> Void

    @State private var drag: (index: Int, ratio: Double)?
    @Environment(\.paneGap) private var gap
    @Environment(\.theme) private var theme

    private static let space = "container.layout"

    private var sheet: Bool {
        store.container.padShown && !store.narrow
    }

    var body: some View {
        GeometryReader { geo in
            let size = geo.size
            let layout = shown(in: size)
            ZStack(alignment: .topLeading) {
                if let solo = solo(layout) {
                    part(solo, in: layout, size: size)
                        .frame(width: size.width, height: size.height)
                } else {
                    let rect = CGRect(origin: .zero, size: size)
                    let frames = layout.frames(in: rect)
                    ForEach(layout.parts) { item in
                        let frame = inset(frames[item.id] ?? rect, in: rect)
                        part(item, in: layout, size: frame.size)
                            .frame(width: frame.width, height: frame.height)
                            .offset(x: frame.minX, y: frame.minY)
                    }
                    ForEach(layout.dividers(in: rect), id: \.index) { divider in
                        handle(divider, size: size)
                    }
                }
            }
            .coordinateSpace(.named(Self.space))
            .onChange(of: size, initial: true) { [store] _, size in store.partArea = size }
        }
        .padding(sheet ? theme.spacing.m : 0)
        .background {
            RoundedRectangle(cornerRadius: theme.radius.xl + theme.spacing.m, style: .continuous)
                .fill(theme.surface2)
                .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
                .opacity(sheet ? 1 : 0)
        }
        .padding(sheet ? theme.spacing.s : 0)
    }

    private func solo(_ layout: PartLayout) -> Part? {
        if store.narrow { return layout.keysPart ?? layout.parts.first }
        return layout.zoom.flatMap { layout.root?.part($0) }
    }

    private func part(_ item: Part, in layout: PartLayout, size: CGSize) -> some View {
        PartView(store: store, part: item, count: layout.parts.count, zoomed: layout.zoom == item.id, keys: layout.keys == item.id, width: size.width, flash: flash)
    }

    private func shown(in size: CGSize) -> PartLayout {
        guard let drag else { return store.container.active }
        return ContainerRules.resize(store.container, divider: drag.index, ratio: drag.ratio, in: size).0.active
    }

    private func inset(_ frame: CGRect, in rect: CGRect) -> CGRect {
        let half = gap / 2
        let left = frame.minX > rect.minX + 0.5 ? half : 0
        let right = frame.maxX < rect.maxX - 0.5 ? half : 0
        let top = frame.minY > rect.minY + 0.5 ? half : 0
        let bottom = frame.maxY < rect.maxY - 0.5 ? half : 0
        return CGRect(x: frame.minX + left, y: frame.minY + top, width: max(0, frame.width - left - right), height: max(0, frame.height - top - bottom))
    }

    private func handle(_ divider: ClubmateKit.Divider, size: CGSize) -> some View {
        let rect = divider.rect
        let across = max(gap, 7)
        let right = divider.axis == .right
        let frame = right
            ? CGRect(x: rect.minX + rect.width * divider.ratio - across / 2, y: rect.minY, width: across, height: rect.height)
            : CGRect(x: rect.minX, y: rect.minY + rect.height * divider.ratio - across / 2, width: rect.width, height: across)
        return DividerHandle(axis: divider.axis)
            .frame(width: frame.width, height: frame.height)
            .gesture(
                DragGesture(minimumDistance: 1, coordinateSpace: .named(Self.space))
                    .onChanged { value in
                        let ratio = right ? (value.location.x - rect.minX) / max(rect.width, 1) : (value.location.y - rect.minY) / max(rect.height, 1)
                        drag = (divider.index, Double(ratio))
                    }
                    .onEnded { [store] _ in
                        if let drag { store.change(ContainerRules.resize(store.container, divider: drag.index, ratio: drag.ratio, in: size), focus: false) }
                        drag = nil
                    }
            )
            .offset(x: frame.minX, y: frame.minY)
            .testNode("divider#\(divider.index + 1)", role: "divider", label: divider.axis.rawValue)
    }
}

private struct DividerHandle: View {
    let axis: ClubmateKit.Axis

    @State private var hovering = false

    var body: some View {
        Color.clear
            .contentShape(Rectangle())
            .onHover { inside in
                guard inside != hovering else { return }
                hovering = inside
                let cursor: NSCursor = axis == .right ? .resizeLeftRight : .resizeUpDown
                if inside { cursor.push() } else { NSCursor.pop() }
            }
            .onDisappear {
                if hovering { NSCursor.pop() }
                hovering = false
            }
    }
}
