import AppKit
import SwiftUI

import ClubmateKit

struct CardPathsNodeView: View {
    let node: SDUINode

    @State private var hovered: SDUIPathPick?
    @State private var hoveredCard: String?
    @FocusState private var focused: Bool
    @Environment(\.keysFocused) private var keysFocused
    @Environment(\.keysHints) private var keysHints
    @Environment(\.keysHandle) private var keysHandle
    @Environment(\.openActivity) private var openActivity
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    private var id: String { node.id ?? "" }
    private var views: SDUITimeViews { .shared }

    var body: some View {
        let paths = node.cardPaths()
        let open = views.isOpen(id, default: true)
        let pick = views.pick(id, in: paths)
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            HeadLine {
                FoldHeading(title: paths.title, note: paths.count, open: open) { toggle() }
                    .testRow(id, label: [paths.title, paths.count].compactMap(\.self).joined(separator: SDUIItem.separator), selected: open, focused: focused)
            } trailing: {
                Text(paths.span ?? "").font(theme.uiSmall).foregroundStyle(theme.muted)
            }
            if open {
                PathCardRows(id: id, cards: paths.cards, picked: hoveredCard ?? (hovered ?? pick)?.card, hovered: $hoveredCard) { show($0) }
                PathChart(paths: paths, active: hovered ?? pick, card: hoveredCard, hovered: $hovered) { next in
                    focused = true
                    views.setPick(id, next)
                }
                legend(paths)
            }
            theme.border.frame(height: 1)
        }
        .padding(.top, theme.spacing.xl)
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .keyMonitor(active: focused) { handle($0, paths: paths, open: open, pick: pick) }
        .reportsFocus(keysHints.map(FocusedPane.keys) ?? .list, focused)
        .onChange(of: keysFocused, initial: true) { _, value in
            if value { focused = true }
        }
    }

    private func legend(_ paths: SDUICardPaths) -> some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: theme.spacing.xl) { keys(paths) }
            FlowLayout(spacing: theme.spacing.xl) { keys(paths) }
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
    }

    private func keys(_ paths: SDUICardPaths) -> some View {
        ForEach(Array(paths.legend.enumerated()), id: \.offset) { _, key in
            HStack(spacing: theme.spacing.m) {
                TimeGlyph(shape: key.shape)
                Text(key.label).font(theme.uiSmall).foregroundStyle(theme.muted).lineLimit(1).fixedSize()
            }
            .accessibilityElement(children: .combine)
        }
    }

    private func toggle() {
        Motion.disclose { views.toggle(id, default: true) }
    }

    private func show(_ card: SDUIPathCard) {
        if let activity = card.activity { openActivity?(activity) }
    }

    private func handle(_ event: NSEvent, paths: SDUICardPaths, open: Bool, pick: SDUIPathPick?) -> Bool {
        if CardPathsKeys.folds(event, slot: dispatch.slot) {
            toggle()
            return true
        }
        guard open, event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty else { return keysHandle?(event) ?? false }
        hovered = nil
        hoveredCard = nil
        switch (event.keyCode, event.charactersIgnoringModifiers) {
        case (125, _), (_, "j"): views.setPick(id, paths.moved(pick, rows: 1))
        case (126, _), (_, "k"): views.setPick(id, paths.moved(pick, rows: -1))
        case (124, _): views.setPick(id, paths.moved(pick, visits: 1))
        case (123, _): views.setPick(id, paths.moved(pick, visits: -1))
        case (53, _) where pick != nil: views.setPick(id, nil)
        case (36, _), (76, _):
            guard let card = pick.flatMap({ paths.card($0.card) }) else { return keysHandle?(event) ?? false }
            show(card)
        default: return keysHandle?(event) ?? false
        }
        return true
    }
}

@MainActor
enum CardPathsKeys {
    static func folds(_ event: NSEvent, slot: String) -> Bool {
        ShortcutOverrides.shared.combos("h", slot: slot).contains { $0.fires(on: event, overMenu: true) }
    }

    static func id(in node: SDUINode) -> String? {
        let node = node.newest
        if node.type == "cardpaths" { return node.id }
        return node.children.lazy.compactMap { id(in: $0) }.first
    }
}

private struct PathCardRows: View {
    let id: String
    let cards: [SDUIPathCard]
    let picked: String?
    @Binding var hovered: String?
    let open: (SDUIPathCard) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        let totals = cards.map { width($0.total, bold: false) }.max() ?? 0
        let details = cards.map { width($0.detail ?? "", bold: false) }.max() ?? 0
        ViewThatFits(in: .horizontal) {
            rows { card in
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.section) {
                    name(card).frame(minWidth: 220 * theme.uiSize / 12, maxWidth: .infinity, alignment: .leading)
                    Text(card.total).foregroundStyle(theme.text2).frame(width: totals, alignment: .trailing)
                    Text(card.detail ?? "").foregroundStyle(theme.muted).frame(width: details, alignment: .trailing)
                }
            }
            rows { card in
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    name(card)
                    Text([card.total, card.detail].compactMap(\.self).joined(separator: SDUIItem.separator))
                        .font(theme.uiSmall).foregroundStyle(theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private func rows(@ViewBuilder _ content: @escaping (SDUIPathCard) -> some View) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            ForEach(cards) { card in
                Button { open(card) } label: {
                    content(card)
                        .font(theme.ui)
                        .lineLimit(1)
                        .padding(.vertical, theme.spacing.s)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .focusable(false)
                .onHover { inside in
                    if inside { hovered = card.id } else if hovered == card.id { hovered = nil }
                }
                .help("Open \(card.tag) \(card.title)")
                .accessibilityLabel([card.tag + " " + card.title, card.total, card.detail].compactMap(\.self).joined(separator: ", "))
                .testRow("\(id)/\(card.id)", label: [card.tag + " " + card.title, card.total, card.detail].compactMap(\.self).joined(separator: SDUIItem.separator), selected: picked == card.id)
            }
        }
    }

    private func name(_ card: SDUIPathCard) -> some View {
        let ink = picked == card.id ? theme.accentInk : picked == nil ? theme.foreground : theme.muted
        return Text("\(Text(card.tag).font(theme.strong)) \(card.title)")
            .foregroundStyle(ink)
            .truncationMode(.label)
    }

    private func width(_ text: String, bold: Bool) -> CGFloat {
        PathText.size(text, theme: theme, size: theme.typeSize, bold: bold).width
    }
}

private enum PathText {
    static func size(_ text: String, theme: Theme, size: CGFloat, bold: Bool = false) -> CGSize {
        let size = (text as NSString).size(withAttributes: [.font: theme.nsFont(size: size, bold: bold)])
        return CGSize(width: size.width.rounded(.up) + 1, height: size.height.rounded(.up))
    }
}

private struct PathChart: View {
    let paths: SDUICardPaths
    let active: SDUIPathPick?
    let card: String?
    @Binding var hovered: SDUIPathPick?
    let pick: (SDUIPathPick?) -> Void

    @State private var width: CGFloat = 0
    @Environment(\.theme) private var theme

    private var k: CGFloat { theme.uiSize / 12 }
    private var rowHeight: CGFloat { (24 * k).rounded() }
    private var lineHeight: CGFloat { theme.pill }
    private var smallSize: CGFloat { theme.typeSize - 1 }

    private func small(_ text: String) -> CGSize { PathText.size(text, theme: theme, size: smallSize) }

    var body: some View {
        let tag = (paths.cards.map { small($0.tag).width }.max() ?? 0) + 8 * k
        let names = min((paths.steps.map { small($0.label).width }.max() ?? 0), max(90 * k, width * 0.3))
        HStack(alignment: .top, spacing: 0) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(paths.steps.enumerated()), id: \.element.id) { row, step in
                    Text(step.label)
                        .font(theme.uiSmall)
                        .foregroundStyle(activeRow == row ? theme.foreground : theme.muted)
                        .lineLimit(1)
                        .truncationMode(.label)
                        .help(step.label)
                        .frame(height: rowHeight)
                }
            }
            .frame(width: names, alignment: .leading)
            .padding(.top, lineHeight)
            GeometryReader { geo in
                chart(SDUIPathPlot(paths: paths, width: max(geo.size.width - 2 * tag, 1), rowHeight: rowHeight, k: k))
                    .padding(.horizontal, tag)
            }
        }
        .frame(height: rowHeight * CGFloat(paths.steps.count) + 2 * lineHeight)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("How the cards went through the steps")
        .accessibilityValue(active.flatMap(paths.visit).map { $0.title + ", " + $0.detail } ?? "")
    }

    private var activeRow: Int? { active.flatMap(paths.visit)?.row }
    private var emphasised: Int? {
        (card ?? active?.card).flatMap { id in paths.cards.firstIndex { $0.id == id } }
    }

    private func chart(_ plot: SDUIPathPlot) -> some View {
        let ticks = plot.tickLabels(gap: 8 * k) { small($0).width }
        let cuts = plot.cutLabels(gap: 8 * k) { small($0).width }
        return VStack(alignment: .leading, spacing: 0) {
            labels(ticks)
            Canvas { context, _ in draw(plot, ticks: ticks, context: &context) }
                .frame(width: plot.width, height: plot.height)
                .overlay(alignment: .topLeading) { tags(plot) }
                .overlay(alignment: .topLeading) { tip(plot) }
                .contentShape(Rectangle())
                .onContinuousHover { phase in
                    switch phase {
                    case .active(let point): hovered = plot.pick(at: point, reach: 10 * k)
                    case .ended: hovered = nil
                    }
                }
                .onTapGesture { point in pick(plot.pick(at: point, reach: 10 * k)) }
            labels(cuts)
        }
        .frame(width: plot.width, alignment: .leading)
    }

    private func labels(_ labels: [SDUIPathPlot.Label]) -> some View {
        ZStack(alignment: .topLeading) {
            Color.clear
            ForEach(Array(labels.enumerated()), id: \.offset) { _, label in
                Text(label.text).fixedSize().offset(x: label.x)
            }
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
        .frame(height: lineHeight)
    }

    private func tags(_ plot: SDUIPathPlot) -> some View {
        ZStack(alignment: .topLeading) {
            Color.clear
            ForEach(Array(plot.tags(size: small).enumerated()), id: \.offset) { _, tag in
                Text(tag.text)
                    .font(theme.uiSmall)
                    .foregroundStyle(emphasised == tag.card ? theme.accentInk : emphasised == nil ? theme.text2 : theme.muted)
                    .fixedSize()
                    .offset(x: tag.frame.minX, y: tag.frame.minY)
            }
        }
        .allowsHitTesting(false)
    }

    @ViewBuilder
    private func tip(_ plot: SDUIPathPlot) -> some View {
        if let active, let card = paths.card(active.card), let visit = paths.visit(active) {
            let box = plot.frame(card, visit)
            let wide = max(small(visit.title).width * 1.08, small(visit.detail).width) + 2 * theme.spacing.xl
            let high = 2 * lineHeight + 2 * theme.spacing.m
            let below = box.minY - high - theme.spacing.l < -lineHeight
            VStack(alignment: .leading, spacing: 0) {
                Text(visit.title).font(theme.strong).foregroundStyle(theme.foreground).frame(height: lineHeight)
                Text(visit.detail).font(theme.uiSmall).foregroundStyle(theme.text2).frame(height: lineHeight)
            }
            .fixedSize()
            .padding(.horizontal, theme.spacing.xl)
            .padding(.vertical, theme.spacing.m)
            .background(theme.surface3, in: RoundedRectangle(cornerRadius: theme.radius.m))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.borderStrong, lineWidth: 1))
            .offset(x: min(max(box.minX, 0), max(plot.width - wide, 0)), y: below ? box.maxY + theme.spacing.l : box.minY - high - theme.spacing.l)
            .allowsHitTesting(false)
        }
    }

    private func draw(_ plot: SDUIPathPlot, ticks: [SDUIPathPlot.Label], context: inout GraphicsContext) {
        var grid = Path()
        for row in 0...paths.steps.count {
            let y = min(max(CGFloat(row) * rowHeight, 0.5), plot.height - 0.5)
            grid.move(to: CGPoint(x: 0, y: y))
            grid.addLine(to: CGPoint(x: plot.width, y: y))
        }
        context.stroke(grid, with: .color(theme.border), lineWidth: 1)
        var lines = Path()
        for tick in ticks where tick.text != "//" {
            let x = min(max(tick.at, 0.5), plot.width - 0.5)
            lines.move(to: CGPoint(x: x, y: 0))
            lines.addLine(to: CGPoint(x: x, y: plot.height))
        }
        context.stroke(lines, with: .color(theme.borderStrong), style: StrokeStyle(lineWidth: 1, dash: [2, 3]))
        let marks = plot.marks()
        for mark in marks where mark.card != emphasised { draw(mark, context: &context) }
        for mark in marks where mark.card == emphasised { draw(mark, context: &context) }
        if let active, let card = paths.card(active.card), let visit = paths.visit(active) {
            let box = plot.frame(card, visit).insetBy(dx: -2, dy: -3)
            context.stroke(Path(roundedRect: box, cornerRadius: 2), with: .color(theme.accent), lineWidth: 1)
        }
    }

    private func draw(_ mark: SDUIPathPlot.Mark, context: inout GraphicsContext) {
        let ink: Color? = emphasised.map { $0 == mark.card ? theme.accent : theme.faint }
        let line = GraphicsContext.Shading.color(ink ?? theme.muted)
        guard let first = mark.points.first, let last = mark.points.last else { return }
        let box = CGRect(x: first.x, y: first.y, width: last.x - first.x, height: last.y - first.y)
        switch mark.ink {
        case .bar(let shape): TimeInk.draw(shape, in: box, context: &context, theme: theme, colour: ink)
        case .gap: context.fill(Path(box), with: .color(theme.background))
        case .dot: context.fill(Path(ellipseIn: CGRect(x: first.x - 3 * k, y: first.y - 3 * k, width: 6 * k, height: 6 * k)), with: line)
        case .link, .arrow, .slash:
            var path = Path()
            path.addLines(mark.points)
            context.stroke(path, with: line, lineWidth: 1)
        }
    }
}
