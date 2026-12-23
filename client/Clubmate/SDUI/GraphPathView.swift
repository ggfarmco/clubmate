import SwiftUI

import ClubmateKit

struct GraphPathView: View {
    let graph: SDUIGraph
    let layout: GraphPathLayout
    let scale: CGFloat
    let zoom: CGFloat
    let picked: String?
    let target: String?
    let select: (String) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        let near = picked.map { graph.flow.neighbours(of: $0) }
        let nodes = Dictionary(graph.nodes.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        let look = { (id: String) in StepLook(id, picked: picked, target: target, near: near) }
        let type = PathType(layout: layout, scale: scale, zoom: zoom, theme: theme)
        ZStack(alignment: .topLeading) {
            Canvas { context, _ in draw(&context) }
            ForEach(Array(layout.trays.enumerated()), id: \.offset) { _, tray in
                PathTray(tray: tray.tray, nodes: nodes, type: type, look: look, select: select)
                    .frame(width: tray.rect.width * scale, height: tray.rect.height * scale)
                    .position(x: tray.rect.midX * scale, y: tray.rect.midY * scale)
            }
            ForEach(graph.path?.main ?? [], id: \.self) { id in
                if let card = nodes[id], let rect = layout.cards[id] {
                    PathCard(card: card, type: type, look: look(id)) { select(id) }
                        .frame(width: rect.width * scale, height: rect.height * scale)
                        .testRow("card/\(id)", label: card.label, selected: picked == id)
                        .position(x: rect.midX * scale, y: rect.midY * scale)
                }
            }
        }
        .frame(width: layout.size.width * scale, height: layout.size.height * scale, alignment: .topLeading)
    }

    private struct Hop: Hashable {
        let from: String
        let to: String
    }

    private func draw(_ context: inout GraphicsContext) {
        guard let picked else {
            for link in layout.links { stroke(&context, link.points, theme.text2, 1.4) }
            return
        }
        let hops = Set(graph.edges.filter { $0.state != .never && ($0.from == picked || $0.to == picked) }.map { Hop(from: $0.from, to: $0.to) })
        var lit: [(points: [CGPoint], out: Bool)] = []
        for link in layout.links {
            if link.from.contains(where: { from in link.to.contains { hops.contains(Hop(from: from, to: $0)) } }) {
                lit.append((link.points, link.from.contains(picked)))
            } else {
                stroke(&context, link.points, theme.borderStrong, 1.4)
            }
        }
        for link in lit { stroke(&context, link.points, ink(link.out), link.out ? 1.9 : 1.6) }
        for tree in layout.trees(for: picked, edges: graph.edges) {
            let width: CGFloat = tree.kind.out ? 1.9 : 1.6
            for segment in tree.segments { line(&context, segment, ink(tree.kind.out), width, dashed: tree.kind.dashed) }
            for arrow in tree.arrows {
                let tip = scaled(arrow.at)
                FlowArrow.draw(&context, tip: tip, from: CGPoint(x: tip.x - arrow.toward.dx, y: tip.y - arrow.toward.dy), size: 5 * scale, color: ink(tree.kind.out), width: width * scale)
            }
        }
    }

    private func ink(_ out: Bool) -> Color { out ? theme.accent : theme.foreground }

    private func scaled(_ point: CGPoint) -> CGPoint { CGPoint(x: point.x * scale, y: point.y * scale) }

    private func stroke(_ context: inout GraphicsContext, _ points: [CGPoint], _ color: Color, _ width: CGFloat) {
        line(&context, points, color, width, dashed: false)
        FlowArrow.draw(&context, tip: scaled(points[points.count - 1]), from: scaled(points[points.count - 2]), size: 5 * scale, color: color, width: width * scale)
    }

    private func line(_ context: inout GraphicsContext, _ points: [CGPoint], _ color: Color, _ width: CGFloat, dashed: Bool) {
        let points = points.map(scaled)
        var path = Path()
        path.move(to: points[0])
        for i in points.indices.dropFirst().dropLast() {
            let a = points[i - 1], b = points[i], c = points[i + 1]
            let radius = min(7 * scale, hypot(b.x - a.x, b.y - a.y) / 2, hypot(c.x - b.x, c.y - b.y) / 2)
            path.addArc(tangent1End: b, tangent2End: c, radius: radius)
        }
        path.addLine(to: points[points.count - 1])
        context.stroke(path, with: .color(color), style: StrokeStyle(lineWidth: width * scale, lineCap: .round, lineJoin: .round, dash: dashed ? [3 * scale, 4 * scale] : []))
    }
}

private struct PathType {
    let scale: CGFloat
    let text: CGFloat
    let line: CGFloat
    let row: CGFloat
    let large: Bool
    let names: Bool
    let detail: GraphPathLayout.Detail
    let markBeside: Bool
    let title: Font
    let small: Font

    init(layout: GraphPathLayout, scale: CGFloat, zoom: CGFloat, theme: Theme) {
        self.scale = scale
        text = layout.text * scale
        line = layout.line * scale
        row = layout.trayRow * scale
        large = layout.large
        detail = layout.detail
        names = layout.detail == .names
        markBeside = layout.scale >= 0.75
        title = layout.large ? theme.scaled(text + scale).strong : theme.scaled(text).ui
        small = theme.scaled(text).ui
    }
}

private struct PathCard: View {
    let card: SDUIFlow.Card
    let type: PathType
    let look: StepLook
    let select: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: theme.radius.l * min(1, type.scale))
        let gate = card.marks.decides != nil
        Button(action: select) {
            Group {
                if type.names { name } else { full }
            }
            .opacity(look.fade)
            .padding(.horizontal, (type.names ? 4 : type.large ? 10 : 8) * type.scale)
            .padding(.vertical, (type.names ? 0 : type.large ? 7 : 5) * type.scale)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: type.names ? .leading : .topLeading)
            .background(shape.fill(look == .picked ? theme.selected : hovering ? theme.hover : .clear))
            .background(shape.fill(card.pending || look == .picked ? .clear : theme.surface2))
            .background(shape.fill(theme.background))
            .overlay {
                shape.strokeBorder(
                    look == .target ? theme.foreground : look == .dim ? theme.border : gate ? theme.muted : theme.borderStrong,
                    style: StrokeStyle(lineWidth: 1, dash: card.pending ? [4 * type.scale, 3 * type.scale] : [])
                )
            }
            .overlay {
                if look == .picked {
                    shape.stroke(theme.accent, lineWidth: theme.focusRing).padding(-theme.focusRing / 2)
                }
            }
            .overlay(alignment: .topTrailing) {
                if type.names, let tag = card.tag { StepTag(text: tag, k: type.scale).environment(\.theme, theme.scaled(type.text)).offset(x: -4 * type.scale, y: -type.text * 0.7) }
            }
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help(card.tooltip ?? card.label)
        .accessibilityLabel(card.spokenStep)
        .accessibilityAddTraits(look == .picked ? .isSelected : [])
    }

    private var number: some View {
        Text(card.marks.no.map(String.init) ?? "")
            .font(type.large ? type.title.weight(.regular) : type.title)
            .foregroundStyle(theme.muted)
            .fixedSize()
    }

    private func title(_ lines: Int) -> some View {
        Text(card.label)
            .font(type.title)
            .foregroundStyle(theme.foreground)
            .lineLimit(lines)
            .truncationMode(.tail)
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
    }

    private var name: some View {
        let gate = card.marks.decides != nil
        return HStack(alignment: .top, spacing: 4 * type.scale) {
            VStack(alignment: .trailing, spacing: 0) {
                number
                if gate, !type.markBeside { GateMark(size: type.text * 0.46, ink: theme.foreground).frame(height: type.line) }
            }
            HStack(alignment: .firstTextBaseline, spacing: 3 * type.scale) {
                if gate, type.markBeside { GateMark(size: type.text * 0.46, ink: theme.foreground) }
                title(2)
            }
        }
        .lineHeight(.exact(points: type.line))
        .offset(y: -type.text * 0.08)
    }

    private var full: some View {
        let marks = card.marks
        return VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .top, spacing: (type.large ? 7 : 6) * type.scale) {
                number
                title(2)
                if let tag = card.tag {
                    Spacer(minLength: 0)
                    StepTag(text: tag, k: type.scale).environment(\.theme, theme.scaled(type.text))
                }
            }
            if type.large || marks.vacant, let who = marks.short {
                line(who, marks.vacant ? theme.warningInk : theme.muted)
            }
            if let decides = marks.decides {
                HStack(spacing: 4 * type.scale) {
                    GateMark(size: type.text * 0.5, ink: theme.foreground)
                    ViewThatFits(in: .horizontal) {
                        line("gate · " + decides, theme.foreground)
                        line(decides, theme.foreground)
                    }
                }
            }
            Spacer(minLength: 0)
            if type.detail == .all, let also = marks.also { line(also, theme.muted) }
            if type.detail < .noCounts, let counts = marks.counts { line(counts, theme.muted) }
        }
        .lineHeight(.exact(points: type.line))
    }

    private func line(_ text: String, _ ink: Color) -> some View {
        Text(text)
            .font(type.small)
            .foregroundStyle(ink)
            .lineLimit(1)
            .truncationMode(.tail)
    }
}

private struct PathTray: View {
    let tray: SDUIStepTray
    let nodes: [String: SDUIFlow.Card]
    let type: PathType
    let look: (String) -> StepLook
    let select: (String) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: theme.radius.l * min(1, type.scale))
        let dim = tray.steps.allSatisfy { look($0) == .dim }
        VStack(alignment: .leading, spacing: 0) {
            ForEach(tray.steps, id: \.self) { id in
                if let card = nodes[id] {
                    PathTrayRow(card: card, type: type, look: look(id)) { select(id) }
                        .frame(height: type.row)
                        .testRow("card/\(id)", label: card.label, selected: look(id) == .picked)
                }
            }
            if type.detail == .all, let also = tray.also {
                Text(also)
                    .font(type.small)
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .help(also)
                    .padding(.horizontal, 10 * type.scale)
                    .frame(height: type.row)
                    .opacity(dim ? StepLook.dim.fade : 1)
            }
        }
        .padding(.vertical, 6 * type.scale)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(shape.fill(theme.background))
        .overlay { shape.strokeBorder(theme.border, lineWidth: 1).allowsHitTesting(false) }
    }
}

private struct PathTrayRow: View {
    let card: SDUIFlow.Card
    let type: PathType
    let look: StepLook
    let select: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: theme.radius.m * min(1, type.scale))
        let marks = card.marks
        Button(action: select) {
            HStack(spacing: 9 * type.scale) {
                Text(card.label)
                    .foregroundStyle(theme.foreground)
                    .layoutPriority(1)
                if let tag = card.tag {
                    StepTag(text: tag, k: type.scale).environment(\.theme, theme.scaled(type.text))
                }
                if type.large || marks.vacant, !type.names, let who = marks.short {
                    Text(who).foregroundStyle(marks.vacant ? theme.warningInk : theme.muted)
                }
                Spacer(minLength: 0)
                if let decides = marks.decides {
                    HStack(spacing: 4 * type.scale) {
                        GateMark(size: type.text * 0.5, ink: theme.foreground)
                        if !type.names { Text(decides).foregroundStyle(theme.foreground) }
                    }
                }
                if type.detail < .noCounts, let counts = marks.counts {
                    Text(counts)
                        .foregroundStyle(theme.muted)
                        .fixedSize()
                }
            }
            .font(type.small)
            .lineLimit(1)
            .truncationMode(.tail)
            .opacity(look.fade)
            .padding(.horizontal, 6 * type.scale)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(shape.fill(look == .picked ? theme.selected : hovering ? theme.hover : .clear))
            .overlay {
                if look == .picked {
                    shape.strokeBorder(theme.accent, lineWidth: theme.focusRing)
                } else if look == .target {
                    shape.strokeBorder(theme.foreground, lineWidth: 1)
                } else if card.pending {
                    shape.strokeBorder(theme.borderStrong, style: StrokeStyle(lineWidth: 1, dash: [4 * type.scale, 3 * type.scale]))
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .padding(.horizontal, 4 * type.scale)
        .onHover { hovering = $0 }
        .help(card.tooltip ?? card.label)
        .accessibilityLabel(card.spokenStep)
        .accessibilityAddTraits(look == .picked ? .isSelected : [])
    }
}

extension SDUIFlow.Card {
    var spokenStep: String {
        [marks.no.map { "step \($0)" }, label, tag, marks.short ?? detail, marks.decides.map { "gate, " + $0 } ?? kindLabel, marks.also, marks.counts].compactMap(\.self).joined(separator: ", ")
    }
}
