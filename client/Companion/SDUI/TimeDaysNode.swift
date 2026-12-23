import SwiftUI
import UIKit

import ClubmateShared
import CompanionKit

struct TimeDaysNode: View {
    let node: SDUINode
    let context: SDUIContext

    @ScaledMetric(relativeTo: .caption) private var line: CGFloat = 18
    @Environment(\.sduiInset) private var inset
    @Environment(\.dynamicTypeSize) private var typeSize

    private static let height: CGFloat = 120
    private static let gap: CGFloat = 6

    private var id: String { node.id ?? "" }
    private var views: SDUITimeViews { .shared }
    private var axisWidth: CGFloat { SDUITimeDaysPlot.axis.map(measure).max() ?? 0 }

    var body: some View {
        let days = node.timeDays()
        VStack(alignment: .leading, spacing: 10) {
            VStack(alignment: .leading, spacing: 4) {
                Text(Self.whole(days.title)).font(.headline).foregroundStyle(Color.text).fixedSize(horizontal: false, vertical: true)
                    .accessibilityAddTraits(.isHeader)
                if !days.lines.isEmpty { SmallLine(text: days.lines.joined(separator: SDUIItem.separator)) }
            }
            if let shown = days.index(of: views.day(id)) {
                chart(days, shown: shown)
                legend(days, day: days.days[shown])
            }
            if !days.stops.isEmpty { stops(days) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, inset)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.timedays")
    }

    static func whole(_ title: String) -> String {
        guard let cut = title.range(of: SDUIItem.separator, options: .backwards) else { return title }
        return title[..<cut.lowerBound] + "\u{a0}· " + title[cut.upperBound...].replacing(" ", with: "\u{a0}")
    }

    private func measure(_ text: String) -> CGFloat {
        let traits = UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(typeSize))
        return (text as NSString).size(withAttributes: [.font: UIFont.preferredFont(forTextStyle: .caption1, compatibleWith: traits)]).width.rounded(.up) + 1
    }

    private func chart(_ days: SDUITimeDays, shown: Int) -> some View {
        GeometryReader { geo in
            let plot = SDUITimeDaysPlot(days: days.days, width: max(geo.size.width - axisWidth - Self.gap, 1), height: Self.height, lane: 0.42, gap: 1)
            HStack(alignment: .top, spacing: Self.gap) {
                axis(month: plot.long(width: measure) ? nil : days.month)
                picture(plot, days: days, shown: shown)
            }
        }
        .frame(height: Self.height + line)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(days.title)
        .accessibilityValue(days.spoken(shown))
        .accessibilityAdjustableAction { direction in
            views.setDay(id, days.moved(views.day(id), by: direction == .increment ? 1 : -1))
        }
        .accessibilityIdentifier("sdui.timedays.chart")
    }

    private func axis(month: String?) -> some View {
        VStack(alignment: .trailing, spacing: 0) {
            Text(SDUITimeDaysPlot.axis[0])
            Spacer(minLength: 0)
            Text(SDUITimeDaysPlot.axis[1])
            Spacer(minLength: 0)
            Text(SDUITimeDaysPlot.axis[2])
        }
        .frame(width: axisWidth, height: Self.height, alignment: .trailing)
        .overlay(alignment: .bottomTrailing) {
            if let month { Text(month).frame(height: line).fixedSize().offset(y: line) }
        }
        .font(.caption)
        .foregroundStyle(Color.captionInk)
    }

    private func picture(_ plot: SDUITimeDaysPlot, days: SDUITimeDays, shown: Int) -> some View {
        Canvas { context, _ in draw(plot, shown: shown, context: &context) }
            .frame(width: plot.width, height: Self.height + line)
            .overlay(alignment: .topLeading) {
                ForEach(plot.labels(width: measure), id: \.day) { label in
                    Text(label.text)
                        .font(.caption.weight(label.day == shown ? .semibold : .regular))
                        .foregroundStyle(label.day == shown ? Color.text : .captionInk)
                        .fixedSize()
                        .position(x: label.x, y: Self.height + line / 2)
                }
            }
            .contentShape(.rect)
            .onTapGesture { point in
                if let day = plot.day(at: point.x) { views.setDay(id, days.days[day].title) }
            }
    }

    private func draw(_ plot: SDUITimeDaysPlot, shown: Int, context: inout GraphicsContext) {
        context.fill(Path(CGRect(x: plot.column * CGFloat(shown), y: 0, width: plot.column, height: Self.height + line)), with: .color(.chipFill))
        var grid = Path()
        for y in [0.5, Self.height / 2, Self.height - 0.5] {
            grid.move(to: CGPoint(x: 0, y: y))
            grid.addLine(to: CGPoint(x: plot.width, y: y))
        }
        context.stroke(grid, with: .color(.border), lineWidth: 0.5)
        let bars = plot.bars()
        context.fill(Path { $0.addRects(bars.filter { $0.shape == .work }.map(\.frame)) }, with: .color(.captionInk))
        for bar in bars where bar.shape != .work { TimeInk.draw(bar.shape, in: bar.frame, context: &context) }
    }

    private func legend(_ days: SDUITimeDays, day: SDUITimeDays.Day) -> some View {
        FlowLayout(spacing: 14, rowSpacing: 2) {
            Text(day.title).fontWeight(.semibold).foregroundStyle(Color.text)
            key(.work, days.workLabel, day.work)
            key(.limit, days.stopLabel, day.stopped)
        }
        .font(.footnote.monospacedDigit())
        .accessibilityHidden(true)
    }

    private func key(_ shape: SDUITimeShape, _ label: String, _ value: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 7) {
            TimeGlyph(shape: shape, colour: shape == .work ? .captionInk : nil)
            Text("\(Text(label).foregroundStyle(Color.captionInk))  \(Text(value.replacing(" ", with: "\u{a0}")).foregroundStyle(Color.text))")
        }
    }

    private func stops(_ days: SDUITimeDays) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(days.stops.enumerated()), id: \.element.id) { index, stop in
                if index > 0 { Color.border.frame(height: 1) }
                TimeStopRow(stop: stop, opens: days.open != nil) {
                    context.run { await $0.fire(node, stop.expanded ? .collapse(stop.id) : .expand(stop.id)) }
                } open: { member in
                    guard let open = days.open else { return }
                    context.run { await $0.fire(node, .named(open, .string(member))) }
                }
            }
            if let more = days.more {
                Color.border.frame(height: 1)
                FoldLink(text: more.label, open: more.expanded) {
                    context.run { await $0.fire(node, more.expanded ? .collapse(more.id) : .expand(more.id)) }
                }
                .frame(minHeight: 44)
                .accessibilityIdentifier("sdui.timedays.more")
            }
        }
        .padding(.horizontal, 14)
        .background(Color.surface1, in: .rect(cornerRadius: 22))
        .padding(.top, 4)
    }
}

private struct TimeStopRow: View {
    let stop: SDUITimeDays.Stop
    let opens: Bool
    let toggle: () -> Void
    let open: (String) -> Void

    @ScaledMetric(relativeTo: .subheadline) private var chevron: CGFloat = 16

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button(action: toggle) { head }
                .buttonStyle(.plain)
                .accessibilityElement(children: .combine)
                .accessibilityValue(stop.expanded ? "open" : "folded")
                .accessibilityIdentifier("sdui.timedays.stop.\(stop.id)")
            if stop.expanded {
                details
                    .padding(.leading, chevron)
                    .padding(.bottom, 10)
            }
        }
    }

    private var head: some View {
        HStack(alignment: .firstTextBaseline, spacing: 0) {
            Image(systemName: "chevron.right")
                .font(.caption.weight(.semibold))
                .foregroundStyle(Color.captionInk)
                .rotationEffect(.degrees(stop.expanded ? 90 : 0))
                .frame(width: chevron, alignment: .leading)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                HeadPair {
                    Text(stop.title).foregroundStyle(Color.text)
                } trailing: {
                    Text(stop.value).fontWeight(.semibold).foregroundStyle(Color.text)
                }
                .font(.subheadline.monospacedDigit())
                ForEach(stop.lines, id: \.self) { SmallLine(text: $0) }
            }
        }
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .contentShape(.rect)
    }

    private var details: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let note = stop.note { SmallLine(text: note) }
            ForEach(Array(stop.facts.enumerated()), id: \.offset) { _, fact in
                HeadPair {
                    Text(fact.label).foregroundStyle(Color.captionInk)
                } trailing: {
                    Text(fact.value ?? "").foregroundStyle(Color.text)
                }
                .font(.subheadline.monospacedDigit())
                .accessibilityElement(children: .combine)
            }
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(stop.members.enumerated()), id: \.offset) { _, member in
                    if opens, !member.gone {
                        Button { open(member.id) } label: { row(member, link: true) }
                            .buttonStyle(.plain)
                            .accessibilityIdentifier("sdui.timedays.member.\(member.id)")
                    } else {
                        row(member, link: false).accessibilityElement(children: .combine)
                    }
                }
            }
            .padding(.top, 2)
        }
    }

    private func row(_ member: SDUITimeDays.Stop.Member, link: Bool) -> some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 0) {
                Text(member.title).font(.subheadline).foregroundStyle(Color.text).lineLimit(2).multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true)
                if let detail = member.detail { SmallLine(text: detail) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if link { RowChevron(always: true) }
        }
        .padding(.vertical, 4)
        .frame(minHeight: 44)
        .contentShape(.rect)
    }
}
