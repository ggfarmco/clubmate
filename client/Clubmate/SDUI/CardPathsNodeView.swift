import AppKit
import SwiftUI

import ClubmateKit
import ClubmateShared

struct CardPathsNodeView: View {
    let node: SDUINode

    @State private var hovered: SDUIPathPick?
    @State private var hoveredCard: String?
    @FocusState private var focused: Bool
    @Environment(\.keysFocused) private var keysFocused
    @Environment(\.keysPane) private var keysPane
    @Environment(\.keysHandle) private var keysHandle
    @Environment(\.quietKeys) private var quietKeys
    @Environment(\.openActivity) private var openActivity
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    private var id: String { node.id ?? "" }
    @Environment(FactoryViews.self) private var windowViews: FactoryViews?
    private var views: SDUITimeViews { windowViews?.times ?? .shared }

    var body: some View {
        let paths = node.cardPaths()
        let open = views.isOpen(id, default: true)
        let pick = views.pick(id, in: paths)
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            HeadLine {
                FoldHeading(title: paths.title, note: paths.count, open: open) { toggle() }
                    .testRow(id, label: [paths.title, paths.count].compactMap(\.self).joined(separator: SDUIItem.separator), selected: open, focused: focused)
            } trailing: {
                if let period = paths.period {
                    PathPeriodMenu(id: id, period: period)
                } else {
                    Text(paths.span ?? "").font(theme.uiSmall).foregroundStyle(theme.muted)
                }
            }
            if open {
                if let week = paths.week {
                    Text(week).font(theme.ui).foregroundStyle(theme.text2).fixedSize(horizontal: false, vertical: true)
                }
                if let table = paths.table {
                    ViewThatFits(in: .horizontal) {
                        history(paths, table, picked: (hovered ?? pick)?.card, wide: true)
                        history(paths, table, picked: (hovered ?? pick)?.card, wide: false)
                    }
                } else if let summary = paths.summary {
                    PathSummaryView(id: id, summary: summary) { openActivity?($0) }
                    notes(paths)
                }
                if let note = pick.flatMap({ paths.card($0.card)?.note }) { SmallLine(text: note) }
                if !paths.cards.isEmpty {
                    PathChart(paths: paths, active: hovered ?? pick, card: hoveredCard, hovered: $hovered) { next in
                        focused = true
                        views.setPick(id, next)
                    }
                    .zIndex(1)
                    legend(paths)
                }
            }
            theme.border.frame(height: 1)
        }
        .padding(.top, theme.spacing.xl)
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .keyMonitor(active: focused) { handle($0, paths: paths, open: open, pick: pick) }
        .reportsFocus(keysPane ?? .list, focused)
        .onChange(of: keysFocused, initial: true) { _, value in
            if value { focused = true }
        }
    }

    private func history(_ paths: SDUICardPaths, _ table: SDUIPathTable, picked: String?, wide: Bool) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            if !wide, let summary = paths.summary {
                PathSummaryView(id: id, summary: summary) { openActivity?($0) }
            }
            PathLines(id: id, table: table, wide: wide, picked: picked, hovered: $hoveredCard) { openActivity?($0) }
            notes(paths)
            if !wide, let largest = paths.largest {
                Text(largest).font(theme.ui).foregroundStyle(theme.text2).fixedSize(horizontal: false, vertical: true)
            }
            if let agents = paths.agents {
                PathAgentsView(id: id, agents: agents, lead: wide ? paths.repeats : nil)
            } else if wide, let repeats = paths.repeats {
                Text(repeats).font(theme.ui).foregroundStyle(theme.text2)
            }
        }
    }

    @ViewBuilder
    private func notes(_ paths: SDUICardPaths) -> some View {
        if !paths.notes.isEmpty {
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                ForEach(Array(paths.notes.enumerated()), id: \.offset) { _, note in SmallLine(text: note) }
            }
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
        if !quietKeys, CardPathsKeys.folds(event, slot: dispatch.slot) {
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
        if node.type == "cardpaths" { return node.id }
        return node.children.lazy.compactMap { id(in: $0) }.first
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

    private var roomy: Bool { width >= 640 * k }
    private var side: SDUIPathSide? { (card ?? active?.card).flatMap { paths.card($0)?.side } ?? paths.side }
    private var ownSide: Bool { (card ?? active?.card).flatMap { paths.card($0)?.side } != nil }
    private var rows: CGFloat { CGFloat(paths.steps.count + (paths.tail == nil ? 0 : 1)) }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            if let caption = paths.caption {
                HeadLine {
                    Text(caption.label).foregroundStyle(theme.muted)
                } trailing: {
                    if roomy || side == nil {
                        Text(caption.value ?? "").foregroundStyle(theme.muted)
                    } else {
                        sideTitle
                    }
                }
                .font(theme.uiSmall)
            }
            picture
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("How the cards went through the steps")
        .accessibilityValue(active.flatMap(paths.visit).map { ([$0.title] + $0.lines).joined(separator: ", ") } ?? "")
    }

    private var sideTitle: some View {
        Text(side?.title ?? "")
            .font(ownSide ? theme.uiSmall.weight(.semibold) : theme.uiSmall)
            .foregroundStyle(ownSide ? theme.accentInk : theme.muted)
            .lineLimit(1)
            .fixedSize()
    }

    private var picture: some View {
        let tag = (paths.cards.map { small($0.tag).width }.max() ?? 0) + 8 * k
        let labels = paths.steps.map(\.label) + [paths.tail].compactMap(\.self)
        let names = min((labels.map { small($0).width }.max() ?? 0), max(90 * k, width * 0.3))
        return HStack(alignment: .top, spacing: 0) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(labels.enumerated()), id: \.offset) { row, label in
                    Text(label)
                        .font(theme.uiSmall)
                        .foregroundStyle(activeRow == row ? theme.foreground : theme.muted)
                        .lineLimit(1)
                        .truncationMode(.label)
                        .help(label)
                        .frame(height: rowHeight)
                }
            }
            .frame(width: names, alignment: .leading)
            .padding(.top, lineHeight)
            GeometryReader { geo in
                chart(SDUIPathPlot(paths: paths, width: max(geo.size.width - 2 * tag, 1), rowHeight: rowHeight, k: k))
                    .padding(.horizontal, tag)
            }
            if paths.hasSide { sideColumn }
        }
        .frame(height: rowHeight * rows + 2 * lineHeight)
    }

    private var sideColumn: some View {
        let sides = [paths.side].compactMap(\.self) + paths.cards.compactMap(\.side)
        let counts = PathText.width(sides.flatMap(\.rows).compactMap(\.count), theme: theme, small: true)
        let values = PathText.width(sides.flatMap(\.rows).map(\.value), theme: theme, small: true, bold: true)
        return VStack(alignment: .trailing, spacing: 0) {
            Group { if roomy { sideTitle } else { Color.clear } }
                .frame(height: lineHeight, alignment: .top)
            ForEach(0..<Int(rows), id: \.self) { row in
                HStack(spacing: theme.spacing.l) {
                    if let cell = side?.row(row) {
                        if roomy {
                            Text(cell.count ?? "").foregroundStyle(theme.muted).frame(width: counts, alignment: .trailing)
                            ShareBar(share: cell.bar).frame(width: 80 * k)
                        }
                        Text(cell.value).font(cell.main ? theme.uiSmall.weight(.bold) : theme.uiSmall).foregroundStyle(theme.foreground).frame(width: values, alignment: .trailing)
                    }
                }
                .font(theme.uiSmall)
                .lineLimit(1)
                .frame(height: rowHeight)
            }
        }
        .frame(width: roomy ? max(counts + 80 * k + values + 2 * theme.spacing.l, (sides.map { small($0.title).width * 1.08 }.max() ?? 0)) : values, alignment: .trailing)
        .padding(.leading, theme.spacing.s)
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
                .zIndex(1)
            if paths.tail != nil { Color.clear.frame(height: rowHeight) }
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
            let lines = visit.lines
            let wide = max(small(visit.title).width * 1.08, lines.map { small($0).width }.max() ?? 0) + 2 * theme.spacing.xl
            let high = CGFloat(1 + lines.count) * lineHeight + 2 * theme.spacing.m
            let below = box.minY - high - theme.spacing.l < -lineHeight
            VStack(alignment: .leading, spacing: 0) {
                Text(visit.title).font(theme.strong).foregroundStyle(theme.foreground).frame(height: lineHeight)
                ForEach(lines, id: \.self) { Text($0).font(theme.uiSmall).foregroundStyle(theme.text2).frame(height: lineHeight) }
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
        case .bar(let shape):
            if shape == .limit { context.fill(Path(box), with: .color(theme.background)) }
            TimeInk.draw(shape, in: box, context: &context, theme: theme, colour: ink)
        case .gap: context.fill(Path(box), with: .color(theme.background))
        case .dot: context.fill(Path(ellipseIn: CGRect(x: first.x - 3 * k, y: first.y - 3 * k, width: 6 * k, height: 6 * k)), with: line)
        case .link, .arrow, .slash:
            var path = Path()
            path.addLines(mark.points)
            context.stroke(path, with: line, lineWidth: 1)
        }
    }
}
