import SwiftUI
import UIKit

import CompanionKit

struct TimebarNode: View {
    let node: SDUINode
    @Environment(\.sduiInset) private var inset

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HeadPair {
                Text(node.string("title") ?? "").font(.headline).foregroundStyle(Color.text)
            } trailing: {
                Text(node.string("span") ?? "").font(.footnote).foregroundStyle(Color.captionInk)
            }
            Canvas { context, size in
                for segment in node.timeSegments() {
                    let from = size.width * segment.from, to = size.width * segment.to
                    TimeInk.draw(segment.shape, in: CGRect(x: from, y: 0, width: max(to - from, 1), height: size.height), context: &context)
                }
            }
            .frame(height: 8)
            .accessibilityHidden(true)
            ForEach(Array(node.timeRows().enumerated()), id: \.offset) { _, row in
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    TimeGlyph(shape: row.shape)
                    VStack(alignment: .leading, spacing: 2) {
                        TimePair(label: row.label, value: row.value, font: .subheadline, ink: .text)
                        if let detail = row.detail {
                            Text(detail).font(.footnote).foregroundStyle(Color.captionInk)
                        }
                    }
                }
                .accessibilityElement(children: .combine)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, inset)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.timebar")
    }
}

struct HeadPair<Leading: View, Trailing: View>: View {
    @ViewBuilder let leading: Leading
    @ViewBuilder let trailing: Trailing

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                leading.lineLimit(1)
                Spacer(minLength: 8)
                trailing.lineLimit(1)
            }
            VStack(alignment: .leading, spacing: 2) {
                leading
                trailing
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

struct TimePair: View {
    let label: String
    let value: String?
    var font: Font = .footnote
    var ink = Color.captionInk

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(label)
                .foregroundStyle(ink)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            if let value {
                Text(value)
                    .fontWeight(ink == .text ? .semibold : .regular)
                    .foregroundStyle(ink)
                    .lineLimit(1)
                    .fixedSize()
            }
        }
        .font(font.monospacedDigit())
        .accessibilityElement(children: .combine)
    }
}

struct FoldTitle: View {
    let title: String
    var note: String?
    let open: Bool
    let toggle: () -> Void

    var body: some View {
        Button {
            withAnimation(.easeInOut(duration: 0.2), toggle)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .rotationEffect(.degrees(open ? 90 : 0))
                Text(title).font(.headline)
                if let note {
                    Text("· " + note).font(.subheadline).foregroundStyle(Color.captionInk)
                }
            }
            .foregroundStyle(Color.text)
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityLabel([title, note].compactMap(\.self).joined(separator: ", "))
        .accessibilityValue(open ? "open" : "folded")
    }
}

struct FoldLink: View {
    let text: String
    let open: Bool
    let toggle: () -> Void

    var body: some View {
        Button {
            withAnimation(.easeInOut(duration: 0.2), toggle)
        } label: {
            HStack(spacing: 4) {
                Text(text)
                Image(systemName: "chevron.right")
                    .imageScale(.small)
                    .rotationEffect(.degrees(open ? 90 : 0))
            }
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .fixedSize()
            .padding(.vertical, 13)
            .contentShape(.rect)
            .padding(.vertical, -13)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(text)
        .accessibilityValue(open ? "open" : "folded")
    }
}

struct TimeGlyph: View {
    let shape: SDUITimeShape

    var body: some View {
        Group {
            if shape == .back {
                Text("↑").font(.footnote).foregroundStyle(Color.captionInk)
            } else {
                Canvas { context, size in
                    TimeInk.draw(shape, in: CGRect(origin: .zero, size: size), context: &context)
                }
                .frame(width: 16, height: 7)
                .alignmentGuide(.firstTextBaseline) { $0[.bottom] + 1 }
            }
        }
        .accessibilityHidden(true)
    }
}

enum TimeInk {
    static func clear(_ box: CGRect, context: GraphicsContext) {
        var context = context
        context.blendMode = .clear
        context.fill(Path(box), with: .color(.ground))
    }

    static func draw(_ shape: SDUITimeShape, in box: CGRect, context: inout GraphicsContext, colour: Color? = nil) {
        let ink = GraphicsContext.Shading.color(colour ?? (shape == .work ? .text : .captionInk))
        switch shape {
        case .waited:
            clear(box, context: context)
            context.stroke(Path(roundedRect: box.insetBy(dx: min(0.5, box.width / 4), dy: 0.5), cornerRadius: 1), with: ink, lineWidth: 1)
        case .pause:
            context.fill(Path(CGRect(x: box.minX, y: box.midY - 0.75, width: box.width, height: 1.5)), with: ink)
        case .work, .unknown, .back:
            context.fill(Path(box), with: ink)
        }
    }
}

struct CardPathsNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.sduiInset) private var inset

    private static let wideFrom: CGFloat = 620

    private var id: String { node.id ?? "" }
    private var views: SDUITimeViews { .shared }

    var body: some View {
        let paths = node.cardPaths()
        let open = views.isOpen(id, default: true)
        let pick = views.pick(id, in: paths)
        VStack(alignment: .leading, spacing: 12) {
            HeadPair {
                FoldTitle(title: paths.title, note: paths.count, open: open) { views.toggle(id, default: true) }
                    .accessibilityIdentifier("sdui.paths.fold")
            } trailing: {
                Text(paths.span ?? "").font(.footnote).foregroundStyle(Color.captionInk)
            }
            if open {
                ViewThatFits(in: .horizontal) {
                    wide(paths, pick)
                        .frame(minWidth: Self.wideFrom, maxWidth: .infinity, alignment: .leading)
                    narrow(paths, pick)
                }
            }
            Color.border.frame(height: 1)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, inset)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.paths")
    }

    private func wide(_ paths: SDUICardPaths, _ pick: SDUIPathPick?) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            PathCardTable(cards: paths.cards, picked: pick?.card, open: open)
            PathChart(paths: paths, pick: pick, narrow: false) { choose($0, over: pick) }
            PathLegend(keys: paths.legend)
        }
    }

    private func narrow(_ paths: SDUICardPaths, _ pick: SDUIPathPick?) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            PathChart(paths: paths, pick: pick, narrow: true) { choose($0, over: pick) }
            if !paths.cuts.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Shortened spans").font(.footnote.weight(.semibold)).foregroundStyle(Color.captionInk)
                    ForEach(Array(paths.cuts.enumerated()), id: \.offset) { _, cut in
                        TimePair(label: [cut.span, cut.note].compactMap(\.self).joined(separator: SDUIItem.separator), value: cut.value)
                    }
                }
            }
            PathLegend(keys: paths.legend)
            if let pick, let visit = paths.visit(pick) {
                PathPicked(paths: paths, pick: pick, row: visit.row) { views.setPick(id, $0) }
            }
            PathCardGroup(cards: paths.cards, open: open)
        }
    }

    private func choose(_ next: SDUIPathPick?, over pick: SDUIPathPick?) {
        views.setPick(id, next == pick ? nil : next)
    }

    private func open(_ card: SDUIPathCard) { context.openPage(card.activity) }
}

private struct PathLegend: View {
    let keys: [SDUICardPaths.Key]

    var body: some View {
        FlowLayout(spacing: 12) {
            ForEach(Array(keys.enumerated()), id: \.offset) { _, key in
                HStack(alignment: .firstTextBaseline, spacing: 5) {
                    TimeGlyph(shape: key.shape)
                    Text(key.label).font(.footnote).foregroundStyle(Color.captionInk).lineLimit(1)
                }
                .accessibilityElement(children: .combine)
            }
        }
    }
}

private struct PathPicked: View {
    let paths: SDUICardPaths
    let pick: SDUIPathPick
    let row: Int
    let choose: (SDUIPathPick?) -> Void

    var body: some View {
        if let card = paths.card(pick.card) {
            VStack(alignment: .leading, spacing: 12) {
                if paths.cards.count > 1 {
                    Picker("Card", selection: Binding(get: { pick.card }, set: { choose(paths.picked(card: $0, row: row)) })) {
                        ForEach(paths.cards) { Text($0.tag).tag($0.id) }
                    }
                    .pickerStyle(.segmented)
                    .accessibilityIdentifier("sdui.paths.card")
                }
                VStack(alignment: .leading, spacing: 6) {
                    TimePair(label: paths.steps[row].label, value: card.sum(in: row)?.value, font: .subheadline, ink: .text)
                        .fontWeight(.semibold)
                        .accessibilityIdentifier("sdui.paths.step")
                    if let detail = card.sum(in: row)?.detail {
                        Text(detail).font(.footnote).foregroundStyle(Color.captionInk)
                    }
                    ForEach(Array(card.visits(in: row).enumerated()), id: \.offset) { _, visit in
                        TimePair(label: visit.span, value: visit.value)
                        if let split = visit.breakdown {
                            Text(split).font(.footnote).foregroundStyle(Color.captionInk).padding(.leading, 12)
                        }
                    }
                }
            }
        }
    }
}

private struct PathCardGroup: View {
    let cards: [SDUIPathCard]
    let open: (SDUIPathCard) -> Void

    var body: some View {
        VStack(spacing: 0) {
            ForEach(Array(cards.enumerated()), id: \.element.id) { index, card in
                if index > 0 { Color.border.frame(height: 1).padding(.leading, 12) }
                Button { open(card) } label: {
                    HStack(spacing: 8) {
                        VStack(alignment: .leading, spacing: 2) {
                            PathCardName(card: card)
                            Text([card.total, card.detail].compactMap(\.self).joined(separator: SDUIItem.separator))
                                .font(.footnote)
                                .foregroundStyle(Color.captionInk)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        RowChevron(always: true)
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 10)
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("sdui.paths.open.\(card.id)")
            }
        }
        .background(Color.surface1, in: .rect(cornerRadius: 16))
    }
}

private struct PathCardTable: View {
    let cards: [SDUIPathCard]
    let picked: String?
    let open: (SDUIPathCard) -> Void

    var body: some View {
        VStack(spacing: 0) {
            ForEach(cards) { card in
                Button { open(card) } label: {
                    HStack(alignment: .firstTextBaseline, spacing: 24) {
                        PathCardName(card: card)
                            .foregroundStyle(picked == card.id ? Color.accent : Color.text)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        column(card.total, of: cards.map(\.total)).foregroundStyle(Color.text)
                        HStack(spacing: 10) {
                            column(card.detail ?? "", of: cards.compactMap(\.detail)).foregroundStyle(Color.captionInk)
                            RowChevron(always: true)
                        }
                    }
                    .font(.subheadline.monospacedDigit())
                    .frame(minHeight: 44)
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("sdui.paths.open.\(card.id)")
            }
        }
    }

    private func column(_ text: String, of all: [String]) -> some View {
        ZStack(alignment: .trailing) {
            ForEach(Array(all.enumerated()), id: \.offset) { _, other in Text(other).hidden() }
            Text(text)
        }
        .lineLimit(1)
        .fixedSize()
    }
}

private struct PathCardName: View {
    let card: SDUIPathCard

    var body: some View {
        Text("\(Text(card.tag).fontWeight(.semibold)) \(card.title)")
            .font(.subheadline)
            .lineLimit(1)
    }
}

private struct PathChart: View {
    let paths: SDUICardPaths
    let pick: SDUIPathPick?
    let narrow: Bool
    let choose: (SDUIPathPick?) -> Void

    @State private var width: CGFloat = 0
    @ScaledMetric(relativeTo: .caption) private var k: CGFloat = 1
    @Environment(\.dynamicTypeSize) private var typeSize

    private var rowHeight: CGFloat { ((narrow ? 36 : 26) * k).rounded() }
    private var lineHeight: CGFloat { (20 * k).rounded() }

    private func size(_ text: String) -> CGSize {
        let traits = UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(typeSize))
        let size = (text as NSString).size(withAttributes: [.font: UIFont.preferredFont(forTextStyle: .caption1, compatibleWith: traits)])
        return CGSize(width: size.width.rounded(.up) + 1, height: size.height.rounded(.up))
    }

    var body: some View {
        let tag = (paths.cards.map { size($0.tag).width }.max() ?? 0) + 8
        let widest = (paths.steps.map { size($0.label).width }.max() ?? 0) + 8
        let names = narrow ? min(widest, max(width * 0.33, 96)) : min(widest, width * 0.3)
        HStack(alignment: .top, spacing: 0) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(paths.steps.enumerated()), id: \.element.id) { row, step in
                    name(row, step)
                }
            }
            .frame(width: names, alignment: .leading)
            .padding(.top, lineHeight)
            GeometryReader { geo in
                chart(SDUIPathPlot(paths: paths, width: max(geo.size.width - 2 * tag, 1), rowHeight: rowHeight, k: 1))
                    .padding(.horizontal, tag)
            }
        }
        .background(alignment: .topLeading) { band }
        .frame(height: rowHeight * CGFloat(paths.steps.count) + 2 * lineHeight)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
    }

    private var row: Int? { pick.flatMap(paths.visit)?.row }
    private var emphasised: Int? { pick.flatMap { pick in paths.cards.firstIndex { $0.id == pick.card } } }

    @ViewBuilder
    private var band: some View {
        if narrow, let row {
            Color.accentWashSteady
                .overlay(alignment: .leading) { Color.accent.frame(width: 2) }
                .frame(height: rowHeight)
                .offset(y: lineHeight + CGFloat(row) * rowHeight)
        }
    }

    private func name(_ row: Int, _ step: SDUICardPaths.Step) -> some View {
        Button {
            let from = pick.flatMap(paths.visit)
            choose(paths.nearest(row: row, at: from.map { ($0.from + $0.to) / 2 } ?? 0, preferring: pick?.card))
        } label: {
            Text(step.label)
                .font(.caption.weight(self.row == row ? .semibold : .regular))
                .foregroundStyle(self.row == row ? Color.text : Color.captionInk)
                .lineLimit(narrow ? 2 : 1)
                .minimumScaleFactor(0.85)
                .multilineTextAlignment(.leading)
                .padding(.leading, narrow ? 5 : 0)
                .padding(.trailing, 4)
                .frame(maxWidth: .infinity, alignment: .leading)
                .frame(height: rowHeight)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(spoken(row, step))
        .accessibilityAddTraits(self.row == row ? .isSelected : [])
        .accessibilityIdentifier("sdui.paths.row.\(step.id)")
    }

    private func spoken(_ row: Int, _ step: SDUICardPaths.Step) -> String {
        let sums = paths.cards.compactMap { card in
            card.sum(in: row).map { [card.tag + " " + $0.value, $0.detail].compactMap(\.self).joined(separator: ", ") }
        }
        return ([step.label] + (sums.isEmpty ? ["no card was here"] : sums)).joined(separator: ". ")
    }

    private func chart(_ plot: SDUIPathPlot) -> some View {
        let ticks = plot.tickLabels(gap: narrow ? 5 : 8, end: !narrow) { size($0).width }
        return VStack(alignment: .leading, spacing: 0) {
            labels(ticks)
            Canvas { context, _ in draw(plot, ticks: ticks, context: &context) }
                .frame(width: plot.width, height: plot.height)
                .overlay(alignment: .topLeading) { tags(plot) }
                .overlay(alignment: .topLeading) { if !narrow { tip(plot) } }
                .contentShape(.rect)
                .onTapGesture { point in choose(plot.pick(at: point)) }
            if narrow {
                Text(paths.ticks.last?.label ?? "")
                    .font(.caption)
                    .foregroundStyle(Color.captionInk)
                    .frame(width: plot.width, height: lineHeight, alignment: .trailing)
            } else {
                labels(plot.cutLabels(gap: 8) { size($0).width })
            }
        }
        .frame(width: plot.width, alignment: .leading)
        .accessibilityHidden(true)
    }

    private func labels(_ labels: [SDUIPathPlot.Label]) -> some View {
        ZStack(alignment: .topLeading) {
            Color.clear
            ForEach(Array(labels.enumerated()), id: \.offset) { _, label in
                Text(label.text).fixedSize().offset(x: label.x)
            }
        }
        .font(.caption)
        .foregroundStyle(Color.captionInk)
        .frame(height: lineHeight)
    }

    private func tags(_ plot: SDUIPathPlot) -> some View {
        ZStack(alignment: .topLeading) {
            Color.clear
            ForEach(Array(plot.tags(size: size).enumerated()), id: \.offset) { _, tag in
                Text(tag.text)
                    .font(.caption)
                    .foregroundStyle(emphasised == tag.card ? Color.accent : Color.captionInk)
                    .fixedSize()
                    .offset(x: tag.frame.minX, y: tag.frame.minY)
            }
        }
        .allowsHitTesting(false)
    }

    @ViewBuilder
    private func tip(_ plot: SDUIPathPlot) -> some View {
        if let pick, let card = paths.card(pick.card), let visit = paths.visit(pick) {
            let box = plot.frame(card, visit)
            let wide = max(size(visit.title).width * 1.1, size(visit.detail).width) + 24
            let high = 2 * lineHeight + 12
            let below = box.minY - high - 8 < -lineHeight
            VStack(alignment: .leading, spacing: 0) {
                Text(visit.title).font(.caption.weight(.semibold)).foregroundStyle(Color.text).frame(height: lineHeight)
                Text(visit.detail).font(.caption).foregroundStyle(Color.captionInk).frame(height: lineHeight)
            }
            .fixedSize()
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .background(Color.surface2, in: .rect(cornerRadius: 10))
            .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Color.border, lineWidth: 1))
            .offset(x: min(max(box.minX, 0), max(plot.width - wide, 0)), y: below ? box.maxY + 8 : box.minY - high - 8)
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
        context.stroke(grid, with: .color(.border), lineWidth: 0.5)
        var lines = Path()
        for at in ticks.filter({ $0.text != "//" }).map(\.at) + (narrow ? [plot.width] : []) {
            let x = min(max(at, 0.5), plot.width - 0.5)
            lines.move(to: CGPoint(x: x, y: 0))
            lines.addLine(to: CGPoint(x: x, y: plot.height))
        }
        context.stroke(lines, with: .color(.faint), style: StrokeStyle(lineWidth: 1, dash: [2, 3]))
        let marks = plot.marks()
        for mark in marks where mark.card != emphasised { draw(mark, context: &context) }
        for mark in marks where mark.card == emphasised { draw(mark, context: &context) }
        if let pick, let card = paths.card(pick.card), let visit = paths.visit(pick) {
            context.stroke(Path(roundedRect: plot.frame(card, visit).insetBy(dx: -2, dy: -3), cornerRadius: 2), with: .color(.accent), lineWidth: 1)
        }
    }

    private func draw(_ mark: SDUIPathPlot.Mark, context: inout GraphicsContext) {
        let ink: Color? = emphasised.map { $0 == mark.card ? .accent : .faint }
        let line = GraphicsContext.Shading.color(ink ?? .captionInk)
        guard let first = mark.points.first, let last = mark.points.last else { return }
        let box = CGRect(x: first.x, y: first.y, width: last.x - first.x, height: last.y - first.y)
        switch mark.ink {
        case .bar(let shape): TimeInk.draw(shape, in: box, context: &context, colour: ink)
        case .gap: TimeInk.clear(box, context: context)
        case .dot: context.fill(Path(ellipseIn: CGRect(x: first.x - 3, y: first.y - 3, width: 6, height: 6)), with: line)
        case .link, .arrow, .slash:
            var path = Path()
            path.addLines(mark.points)
            context.stroke(path, with: line, lineWidth: 1)
        }
    }
}
