import SwiftUI
import UIKit

import ClubmateShared
import CompanionKit

struct TimebarNode: View {
    let node: SDUINode
    @Environment(\.sduiInset) private var inset

    var body: some View {
        let rows = node.timeRows(), segments = node.timeSegments()
        VStack(alignment: .leading, spacing: 10) {
            if node.timeValues {
                TimeValues(node: node, rows: rows)
            } else {
                lines(rows, segments)
            }
            if let foot = node.timeFoot(), !node.timeValues { SmallLine(text: foot.words) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, inset)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.timebar")
    }

    @ViewBuilder
    private func lines(_ rows: [SDUITimeRow], _ segments: [SDUITimeSegment]) -> some View {
        HeadPair {
            Text(node.string("title") ?? "").font(.headline).foregroundStyle(Color.text)
        } trailing: {
            Text(node.string("span") ?? "").font(.footnote).foregroundStyle(Color.captionInk)
        }
        if !segments.isEmpty {
            TimeStrip(segments: segments)
                .frame(height: 8)
                .accessibilityHidden(true)
        }
        if let note = node.string("note"), !note.isEmpty { SmallLine(text: note) }
        if node.timeParts { TimeParts(rows: rows) } else if rows.contains(where: { $0.bar != nil }) { TimeBars(rows: rows) }
        ForEach(Array((node.timeParts ? [] : rows.filter { $0.bar == nil }).enumerated()), id: \.offset) { _, row in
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
}

struct SmallLine: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.footnote.monospacedDigit())
            .foregroundStyle(Color.captionInk)
            .fixedSize(horizontal: false, vertical: true)
    }
}

struct ShareBar: View {
    let share: Double

    var body: some View {
        Canvas { context, size in
            context.fill(Path(CGRect(x: 0, y: 0, width: max(size.width * min(max(share, 0), 1), 2), height: size.height)), with: .color(.captionInk))
        }
        .frame(height: 6)
        .accessibilityHidden(true)
    }
}

struct Widest: View {
    let texts: [String]
    let text: String
    var alignment = Alignment.trailing

    var body: some View {
        ZStack(alignment: alignment) {
            ForEach(texts, id: \.self) { Text($0).hidden() }
            Text(text)
        }
        .lineLimit(1)
        .fixedSize()
    }
}

struct TimeBars: View {
    let rows: [SDUITimeRow]

    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let labels = Array(Set(rows.map(\.label))), values = Array(Set(rows.compactMap(\.value))), amounts = Array(Set(rows.compactMap(\.amount)))
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                Group {
                    if typeSize.isAccessibilitySize {
                        VStack(alignment: .leading, spacing: 2) {
                            FlowLayout(spacing: 10) {
                                Text(row.label).foregroundStyle(Color.text)
                                if let value = row.value { Text(value).foregroundStyle(Color.text) }
                                if let amount = row.amount { Text(amount).foregroundStyle(values.isEmpty ? Color.text : .captionInk) }
                            }
                            ShareBar(share: row.bar ?? 0)
                        }
                    } else {
                        HStack(spacing: 10) {
                            Widest(texts: labels, text: row.label, alignment: .leading).foregroundStyle(Color.text)
                            ShareBar(share: row.bar ?? 0).frame(minWidth: 24)
                            if !values.isEmpty {
                                Widest(texts: values, text: row.value ?? "").foregroundStyle(Color.text)
                            }
                            Widest(texts: amounts, text: row.amount ?? "").foregroundStyle(values.isEmpty ? Color.text : .captionInk)
                        }
                    }
                }
                .font(.subheadline.monospacedDigit())
                .accessibilityElement(children: .ignore)
                .accessibilityLabel([row.label, row.value, row.amount].compactMap(\.self).joined(separator: ", "))
            }
        }
    }
}

struct TimeParts: View {
    let rows: [SDUITimeRow]

    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.horizontalSizeClass) private var sizeClass

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                Group {
                    if row.shape == .limit {
                        limit(row).padding(.top, 6)
                    } else if typeSize.isAccessibilitySize {
                        VStack(alignment: .leading, spacing: 4) {
                            FlowLayout(spacing: 10) {
                                label(row)
                                value(row)
                                share(row)
                            }
                            ShareBar(share: row.bar ?? 0)
                        }
                    } else if sizeClass == .regular {
                        HStack(spacing: 12) {
                            Widest(texts: texts(\.label), text: row.label, alignment: .leading).foregroundStyle(Color.text)
                            ShareBar(share: row.bar ?? 0).frame(minWidth: 24)
                            Widest(texts: texts(\.value), text: row.value ?? "").fontWeight(.semibold).foregroundStyle(Color.text)
                            Widest(texts: texts(\.amount), text: row.amount ?? "").foregroundStyle(Color.text)
                            if !texts(\.was).isEmpty {
                                Widest(texts: texts(\.was), text: row.was ?? "").font(.footnote).foregroundStyle(Color.captionInk)
                            }
                        }
                    } else {
                        VStack(alignment: .leading, spacing: 2) {
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                label(row)
                                Spacer(minLength: 0)
                                value(row).fixedSize()
                            }
                            HStack(spacing: 12) {
                                ShareBar(share: row.bar ?? 0)
                                ZStack(alignment: .trailing) {
                                    ForEach(Array(rows.enumerated()), id: \.offset) { _, row in share(row).hidden() }
                                    share(row)
                                }
                                .fixedSize()
                            }
                        }
                    }
                }
                .font(.subheadline)
                .monospacedDigit()
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(row.words)
            }
        }
    }

    private func limit(_ row: SDUITimeRow) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            if typeSize.isAccessibilitySize {
                TimeGlyph(shape: row.shape)
                FlowLayout(spacing: 10) {
                    label(row)
                    value(row)
                }
            } else if sizeClass == .regular {
                HStack(spacing: 12) {
                    Widest(texts: texts(\.label), text: row.label, alignment: .leading).foregroundStyle(Color.text)
                    TimeGlyph(shape: row.shape)
                    Spacer(minLength: 0)
                    Widest(texts: texts(\.value), text: row.value ?? "").fontWeight(.semibold).foregroundStyle(Color.text)
                    Widest(texts: texts(\.amount), text: "")
                    if !texts(\.was).isEmpty { Widest(texts: texts(\.was), text: "").font(.footnote) }
                }
            } else {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    TimeGlyph(shape: row.shape)
                    label(row)
                    Spacer(minLength: 0)
                    value(row).fixedSize()
                }
            }
            if let detail = row.detail { SmallLine(text: detail) }
        }
    }

    private func texts(_ field: (SDUITimeRow) -> String?) -> [String] { Array(Set(rows.compactMap(field))) }
    private func label(_ row: SDUITimeRow) -> some View { Text(row.label).foregroundStyle(Color.text) }
    private func value(_ row: SDUITimeRow) -> some View { Text(row.value ?? "").fontWeight(.semibold).foregroundStyle(Color.text) }

    private func share(_ row: SDUITimeRow) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(row.amount ?? "").foregroundStyle(Color.text)
            if let was = row.was { Text(was).foregroundStyle(Color.captionInk) }
        }
        .font(.footnote)
        .lineLimit(1)
    }
}

struct TimeValues: View {
    static let main = 3

    let node: SDUINode
    let rows: [SDUITimeRow]

    @Environment(\.dynamicTypeSize) private var typeSize

    private var views: SDUITimeViews { .shared }
    private var key: String { (node.id ?? "") + "/values" }
    private var folds: Bool { rows.count > Self.main }
    private var open: Bool { folds && views.isOpen(key) }
    private var side: String { [node.string("span"), folds ? node.string("note") : nil].compactMap(\.self).first { !$0.isEmpty } ?? "" }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if folds {
                Button { withAnimation(.easeInOut(duration: 0.2)) { views.toggle(key) } } label: { head.contentShape(.rect) }
                    .buttonStyle(.plain)
                    .accessibilityValue(open ? "open" : "folded")
                    .accessibilityIdentifier("sdui.timebar.values")
            } else {
                head
            }
            if open {
                table
            } else if rows.isEmpty {
                if let note = node.string("note") { SmallLine(text: note) }
            } else {
                numbers
            }
            if open || !folds, let foot = node.timeFoot() { SmallLine(text: foot.words) }
        }
    }

    private var head: some View {
        HeadPair {
            Text(node.string("title") ?? "").font(.headline).foregroundStyle(Color.text)
        } trailing: {
            HStack(spacing: 6) {
                if !open { Text(side).monospacedDigit() }
                if folds {
                    Image(systemName: "chevron.right")
                        .fontWeight(.semibold)
                        .rotationEffect(.degrees(open ? 90 : 0))
                }
            }
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
        }
        .frame(minHeight: folds ? 44 : nil)
    }

    private var numbers: some View {
        let first = Array(rows.prefix(Self.main).enumerated())
        return ViewThatFits(in: .horizontal) {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                ForEach(first, id: \.offset) { index, row in
                    if index > 0 { Spacer(minLength: 0) }
                    VStack(alignment: .leading, spacing: 2) {
                        Text(row.label).font(.footnote).foregroundStyle(Color.captionInk)
                        Text(row.value ?? "").font(.headline.monospacedDigit()).foregroundStyle(Color.text)
                    }
                    .lineLimit(1)
                    .fixedSize()
                    .accessibilityElement(children: .combine)
                }
            }
            .frame(maxWidth: 420)
            VStack(alignment: .leading, spacing: 6) {
                ForEach(first, id: \.offset) { _, row in TimePair(label: row.label, value: row.value, font: .subheadline, ink: .text) }
            }
        }
    }

    private var table: some View {
        let before = rows.contains { $0.was != nil }, heads = node.timeHeads().prefix(before ? 2 : 1)
        return Group {
            if typeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 10) {
                    ForEach(Array(rows.enumerated()), id: \.offset) { _, row in ValueLines(label: row.label, values: zip(heads, [row.value, row.was]).map { ($0, $1 ?? "") }) }
                }
            } else {
                ValueGrid(heads: Array(heads), rows: rows.map { ($0.label, before ? [$0.value ?? "", $0.was ?? ""] : [$0.value ?? ""]) })
            }
        }
    }
}

struct ValueGrid: View {
    let heads: [String]
    let rows: [(label: String, values: [String])]

    var body: some View {
        Grid(alignment: .trailing, horizontalSpacing: 12, verticalSpacing: 8) {
            if !heads.isEmpty {
                GridRow {
                    Color.clear.frame(height: 1).gridCellUnsizedAxes(.vertical)
                    ForEach(heads, id: \.self) { Text($0).fixedSize() }
                }
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
            }
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                GridRow(alignment: .firstTextBaseline) {
                    Text(row.label)
                        .foregroundStyle(Color.text)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    ForEach(Array(row.values.enumerated()), id: \.offset) { index, value in
                        Text(value)
                            .font(index == 0 ? .subheadline : .footnote)
                            .foregroundStyle(index == 0 ? Color.text : .captionInk)
                            .fixedSize()
                    }
                }
                .accessibilityElement(children: .combine)
            }
        }
        .font(.subheadline)
        .monospacedDigit()
    }
}

struct ValueLines: View {
    let label: String
    let values: [(head: String, value: String)]

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label).foregroundStyle(Color.text)
            ForEach(Array(values.filter { !$0.value.isEmpty }.enumerated()), id: \.offset) { _, value in
                FlowLayout(spacing: 8) {
                    if !value.head.isEmpty { Text(value.head).foregroundStyle(Color.captionInk) }
                    Text(value.value).foregroundStyle(Color.text)
                }
            }
        }
        .font(.subheadline)
        .monospacedDigit()
        .accessibilityElement(children: .combine)
    }
}

struct NumbersWrap: DynamicProperty {
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.horizontalSizeClass) private var sizeClass

    var on: Bool { typeSize.isAccessibilitySize && sizeClass != .regular }
}

struct NumberColumns: View {
    enum Level {
        case head, step, part, tail
    }

    let columns: SDUIRouteColumns
    let texts: [String?]
    let level: Level
    let times: String?

    private var wrap = NumbersWrap()

    init(columns: SDUIRouteColumns, texts: [String?], level: Level, times: String? = nil) {
        (self.columns, self.texts, self.level, self.times) = (columns, texts, level, times)
    }

    var body: some View {
        let wraps = wrap.on
        let layout = wraps ? AnyLayout(FlowLayout(spacing: 12)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 12))
        layout {
            ForEach(columns.heads.indices, id: \.self) { column in
                ZStack(alignment: .trailing) {
                    Text(columns.heads[column]).font(.footnote).hidden()
                    ForEach(columns.texts[column], id: \.self) { Text($0).font(.subheadline.weight(.semibold)).hidden() }
                    StepTime(text: texts.indices.contains(column) ? texts[column] ?? "" : "", times: column == 0 ? times : nil)
                        .font(level != .step ? .footnote : strong(column) ? .subheadline.weight(.semibold) : .subheadline)
                        .foregroundStyle(ink(column))
                }
                .lineLimit(1)
            }
        }
        .monospacedDigit()
        .fixedSize(horizontal: !wraps, vertical: true)
    }

    private func strong(_ column: Int) -> Bool { column != 1 || columns.heads.count < 3 }
    private func ink(_ column: Int) -> Color { (level == .step || level == .tail) && strong(column) ? .text : .captionInk }
}

struct NumberLine: View {
    let label: String
    let texts: [String?]
    let columns: SDUIRouteColumns?
    var level = NumberColumns.Level.part
    var times: String?
    var wrap = NumbersWrap()

    var body: some View {
        if let columns {
            let layout = wrap.on ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 8))
            layout {
                Text(label)
                    .font(level == .step ? .subheadline.weight(.semibold) : .footnote.monospacedDigit())
                    .foregroundStyle(level == .part ? Color.captionInk : .text)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                NumberColumns(columns: columns, texts: texts, level: level, times: times)
            }
            .padding(.top, level == .tail ? 2 : 0)
            .accessibilityElement(children: times == nil ? .combine : .contain)
        } else {
            TimePair(label: label, value: texts.first ?? nil, times: times)
        }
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
    var times: String?
    var font: Font = .footnote
    var ink = Color.captionInk

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(label)
                .foregroundStyle(ink)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            if let value {
                StepTime(text: value, times: times)
                    .fontWeight(ink == .text ? .semibold : .regular)
                    .foregroundStyle(ink)
                    .lineLimit(1)
                    .fixedSize()
            }
        }
        .font(font.monospacedDigit())
        .accessibilityElement(children: times == nil ? .combine : .contain)
    }
}

struct FoldTitle: View {
    let title: String
    var note: String?
    var link = false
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
                Text(title).font(link ? .subheadline.weight(.semibold) : .headline)
                if let note {
                    Text("· " + note).font(.subheadline.monospacedDigit()).foregroundStyle(link ? Color.text : .captionInk)
                }
            }
            .foregroundStyle(link ? Color.accent : .text)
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

    @Environment(\.dynamicTypeSize) private var typeSize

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
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: !typeSize.isAccessibilitySize, vertical: true)
            .padding(.vertical, 13)
            .contentShape(.rect)
            .padding(.vertical, -13)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(text)
        .accessibilityValue(open ? "open" : "folded")
    }
}

struct TimeStrip: View {
    let segments: [SDUITimeSegment]

    var body: some View {
        Canvas { context, size in
            for bar in SDUITimeBar.strip(segments, width: size.width) {
                TimeInk.draw(bar.shape, in: CGRect(x: bar.from, y: 0, width: bar.to - bar.from, height: size.height), context: &context)
            }
        }
    }
}

struct TimeGlyph: View {
    let shape: SDUITimeShape
    var colour: Color?

    var body: some View {
        Group {
            if shape == .back {
                Text("↑").font(.footnote).foregroundStyle(Color.captionInk)
            } else {
                Canvas { context, size in
                    TimeInk.draw(shape, in: CGRect(origin: .zero, size: size), context: &context, colour: colour)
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
        let ink = GraphicsContext.Shading.color(colour ?? (shape == .work || shape == .limit ? .text : .captionInk))
        switch shape {
        case .waited:
            clear(box, context: context)
            context.stroke(Path(roundedRect: box.insetBy(dx: min(0.5, box.width / 4), dy: 0.5), cornerRadius: 1), with: ink, lineWidth: 1)
        case .limit:
            var inside = context
            inside.clip(to: Path(box))
            var lines = Path()
            for line in SDUITimeHatch.lines(in: box) { lines.addLines(line) }
            inside.stroke(lines, with: ink, lineWidth: SDUITimeHatch.line)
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
                if let period = paths.period {
                    PathPeriodMenu(period: period) { value in
                        context.run { await $0.fire(node, .named(period.action, .string(value))) }
                    }
                } else {
                    Text(paths.span ?? "").font(.footnote).foregroundStyle(Color.captionInk)
                }
            }
            if open, paths.table != nil || paths.summary != nil {
                spend(paths, pick)
            } else if open {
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

    @ViewBuilder
    private func spend(_ paths: SDUICardPaths, _ pick: SDUIPathPick?) -> some View {
        if let week = paths.week {
            Text(week).font(.subheadline.monospacedDigit()).foregroundStyle(Color.text).fixedSize(horizontal: false, vertical: true)
        }
        ViewThatFits(in: .horizontal) {
            VStack(alignment: .leading, spacing: 16) {
                if let table = paths.table {
                    PathLineTable(id: id, table: table, picked: pick?.card) { context.openPage($0) }
                } else {
                    summary(paths)
                }
                PathNotes(notes: paths.notes)
                if let repeats = paths.repeats { line(repeats) }
                after(paths, pick, narrow: false)
            }
            .frame(minWidth: Self.wideFrom, maxWidth: .infinity, alignment: .leading)
            VStack(alignment: .leading, spacing: 16) {
                summary(paths)
                if let table = paths.table {
                    PathLineRows(id: id, table: table) { context.openPage($0) }
                }
                PathNotes(notes: paths.notes)
                if let largest = paths.largest { line(largest) }
                after(paths, pick, narrow: true)
            }
        }
    }

    @ViewBuilder
    private func summary(_ paths: SDUICardPaths) -> some View {
        if let summary = paths.summary {
            PathSummaryBlock(summary: summary) { context.openPage($0) }
        }
    }

    private func line(_ text: String) -> some View {
        Text(text).font(.subheadline.monospacedDigit()).foregroundStyle(Color.text).fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder
    private func after(_ paths: SDUICardPaths, _ pick: SDUIPathPick?, narrow: Bool) -> some View {
        if let agents = paths.agents { PathAgentsFold(id: id, agents: agents) }
        if !paths.cards.isEmpty {
            if !narrow, let note = pick.flatMap({ paths.card($0.card)?.note }) { SmallLine(text: note) }
            VStack(alignment: .leading, spacing: 8) {
                if let caption = paths.caption {
                    HeadPair {
                        Text(caption.label)
                    } trailing: {
                        Text(narrow ? paths.side(of: pick)?.title ?? caption.value ?? "" : caption.value ?? "")
                    }
                    .font(.footnote.monospacedDigit())
                    .foregroundStyle(Color.captionInk)
                }
                PathChart(paths: paths, pick: pick, narrow: narrow) { choose($0, over: pick) }
            }
            if narrow { PathCuts(cuts: paths.cuts) }
            PathLegend(keys: paths.legend)
            if narrow, let pick, let visit = paths.visit(pick) {
                PathPicked(paths: paths, pick: pick, row: visit.row) { views.setPick(id, $0) }
            }
        }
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
            PathCuts(cuts: paths.cuts)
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

private struct PathCuts: View {
    let cuts: [SDUICardPaths.Cut]

    var body: some View {
        if !cuts.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(Array(cuts.enumerated()), id: \.offset) { _, cut in
                    TimePair(label: [cut.span, cut.note].compactMap(\.self).joined(separator: SDUIItem.separator), value: cut.value)
                }
            }
        }
    }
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
                let sum = card.sum(in: row), columns = card.columns(in: row)
                VStack(alignment: .leading, spacing: 6) {
                    if let columns {
                        NumberLine(label: paths.steps[row].label, texts: [sum?.value, sum?.spend, sum?.share], columns: columns, level: .step)
                            .accessibilityIdentifier("sdui.paths.step")
                    } else {
                        TimePair(label: paths.steps[row].label, value: sum?.value, font: .subheadline, ink: .text)
                            .fontWeight(.semibold)
                            .accessibilityIdentifier("sdui.paths.step")
                    }
                    if let detail = sum?.detail {
                        Text(detail).font(.footnote).foregroundStyle(Color.captionInk)
                    }
                    ForEach(Array(card.visits(in: row).enumerated()), id: \.offset) { _, visit in
                        NumberLine(label: visit.span, texts: [visit.value, visit.spend, visit.share], columns: columns)
                        if let split = visit.breakdown {
                            Text(split).font(.footnote).foregroundStyle(Color.captionInk).padding(.leading, 12)
                        }
                        if let waited = visit.waited {
                            Text(waited).font(.footnote.monospacedDigit()).foregroundStyle(Color.captionInk).padding(.leading, 12)
                        }
                    }
                    ForEach(Array((sum?.tail ?? []).enumerated()), id: \.offset) { _, tail in
                        NumberLine(label: tail.label, texts: [tail.value, tail.spend, tail.share], columns: columns, level: .tail)
                    }
                    if let note = card.note { SmallLine(text: note) }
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
                if let tail = paths.tail {
                    Text(tail)
                        .font(.caption)
                        .foregroundStyle(Color.captionInk)
                        .padding(.leading, narrow ? 5 : 0)
                        .frame(height: rowHeight)
                }
            }
            .frame(width: names, alignment: .leading)
            .padding(.top, lineHeight)
            GeometryReader { geo in
                chart(SDUIPathPlot(paths: paths, width: max(geo.size.width - 2 * tag, 1), rowHeight: rowHeight, k: 1))
                    .padding(.horizontal, tag)
            }
            if paths.hasSide { sideColumn }
        }
        .background(alignment: .topLeading) { band }
        .frame(height: rowHeight * CGFloat(rows) + 2 * lineHeight)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
    }

    private var rows: Int { paths.steps.count + (paths.tail == nil ? 0 : 1) }

    private var sideColumn: some View {
        let side = paths.side(of: pick), own = pick.flatMap { paths.card($0.card)?.side } != nil
        let sides = [paths.side].compactMap(\.self) + paths.cards.compactMap(\.side)
        let counts = Array(Set(sides.flatMap(\.rows).compactMap(\.count))), values = Array(Set(sides.flatMap(\.rows).map(\.value)))
        return VStack(alignment: .trailing, spacing: 0) {
            Text(narrow ? "" : side?.title ?? "")
                .foregroundStyle(own ? Color.accent : .captionInk)
                .fixedSize()
                .frame(height: lineHeight, alignment: .top)
            ForEach(0..<rows, id: \.self) { row in
                HStack(spacing: 8) {
                    let cell = side?.row(row)
                    if !narrow {
                        Widest(texts: counts, text: cell?.count ?? "").foregroundStyle(Color.captionInk)
                        Group { if let cell { ShareBar(share: cell.bar) } else { Color.clear } }.frame(width: 90, height: 6)
                    }
                    Widest(texts: values, text: cell?.value ?? "")
                        .fontWeight(cell?.main == true ? .semibold : .regular)
                        .foregroundStyle(Color.text)
                }
                .frame(height: rowHeight)
            }
        }
        .font(.caption.monospacedDigit())
        .padding(.leading, narrow ? 0 : 8)
        .accessibilityHidden(true)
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
            card.sum(in: row).map { [card.tag + " " + $0.value, $0.detail, $0.spend.map { "$" + $0 }, $0.share].compactMap(\.self).joined(separator: ", ") }
        } + [paths.side].compactMap(\.self).compactMap { side in
            side.row(row).map { [side.title, $0.count, $0.value].compactMap(\.self).joined(separator: ", ") }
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
                    .padding(.top, paths.tail == nil ? 0 : rowHeight)
            } else {
                if paths.tail != nil { Color.clear.frame(height: rowHeight) }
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
            let lines = visit.lines
            let wide = max(size(visit.title).width * 1.1, lines.map { size($0).width }.max() ?? 0) + 24
            let high = CGFloat(1 + lines.count) * lineHeight + 12
            let below = box.minY - high - 8 < -lineHeight
            VStack(alignment: .leading, spacing: 0) {
                Text(visit.title).font(.caption.weight(.semibold)).foregroundStyle(Color.text).frame(height: lineHeight)
                ForEach(lines, id: \.self) { Text($0).font(.caption).foregroundStyle(Color.captionInk).frame(height: lineHeight) }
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
        case .bar(let shape):
            if shape == .limit { TimeInk.clear(box, context: context) }
            TimeInk.draw(shape, in: box, context: &context, colour: ink)
        case .gap: TimeInk.clear(box, context: context)
        case .dot: context.fill(Path(ellipseIn: CGRect(x: first.x - 3, y: first.y - 3, width: 6, height: 6)), with: line)
        case .link, .arrow, .slash:
            var path = Path()
            path.addLines(mark.points)
            context.stroke(path, with: line, lineWidth: 1)
        }
    }
}
