import AppKit
import SwiftUI

import ClubmateKit
import ClubmateShared

struct TimeDaysNodeView: View {
    let node: SDUINode

    @State private var hovered: Int?
    @FocusState private var focused: Bool
    @Environment(\.theme) private var theme

    private var id: String { node.id ?? "" }
    private var views: SDUITimeViews { .shared }
    private var k: CGFloat { theme.uiSize / 12 }
    private var height: CGFloat { (120 * k).rounded() }
    private var axisWidth: CGFloat { PathText.width(SDUITimeDaysPlot.axis, theme: theme, small: true) }

    var body: some View {
        let days = node.timeDays()
        let shown = hovered.flatMap { days.days.indices.contains($0) ? $0 : nil } ?? days.index(of: views.day(id))
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            VStack(alignment: .leading, spacing: theme.spacing.m) {
                head(days)
                if !days.lines.isEmpty { SmallLine(text: days.lines.joined(separator: SDUIItem.separator)) }
                if let shown {
                    chart(days, shown: shown)
                    legend(days, day: days.days[shown])
                }
            }
            .padding(.horizontal, theme.gutter)
            SDUIChildren(node: node)
        }
        .frame(maxWidth: .infinity, alignment: .topLeading)
    }

    private func head(_ days: SDUITimeDays) -> some View {
        let title = Text(days.title).font(theme.strong).foregroundStyle(theme.foreground)
        let hints = Text(days.hints.joined(separator: "  ·  ")).font(theme.uiSmall).foregroundStyle(theme.muted)
        return ViewThatFits(in: .horizontal) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                title.fixedSize()
                Spacer(minLength: theme.spacing.l)
                hints.fixedSize()
            }
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                title.wholeText()
                hints.wholeText()
            }
        }
    }

    private func chart(_ days: SDUITimeDays, shown: Int) -> some View {
        GeometryReader { geo in
            let plot = SDUITimeDaysPlot(days: days.days, width: max(geo.size.width - axisWidth - theme.spacing.l, 1), height: height, lane: 0.38, gap: 2 * k, k: k)
            HStack(alignment: .top, spacing: theme.spacing.l) {
                axis(month: plot.long(width: small) ? nil : days.month)
                picture(plot, days: days, shown: shown)
            }
        }
        .frame(height: height + theme.pill)
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .keyMonitor(active: focused) { handle($0, days: days) }
        .reportsFocus(.list, focused)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(days.title)
        .accessibilityValue(days.spoken(shown))
        .testRow(id, label: days.spoken(shown), selected: views.day(id) != nil, focused: focused, hovered: hovered != nil)
    }

    private func axis(month: String?) -> some View {
        VStack(alignment: .trailing, spacing: 0) {
            Text(SDUITimeDaysPlot.axis[0])
            Spacer(minLength: 0)
            Text(SDUITimeDaysPlot.axis[1])
            Spacer(minLength: 0)
            Text(SDUITimeDaysPlot.axis[2])
        }
        .frame(width: axisWidth, height: height, alignment: .trailing)
        .overlay(alignment: .bottomTrailing) {
            if let month { Text(month).frame(height: theme.pill).fixedSize().offset(y: theme.pill) }
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
    }

    private func picture(_ plot: SDUITimeDaysPlot, days: SDUITimeDays, shown: Int) -> some View {
        Canvas { context, _ in draw(plot, shown: shown, context: &context) }
            .frame(width: plot.width, height: height + theme.pill)
            .overlay(alignment: .topLeading) {
                ForEach(plot.labels(width: small), id: \.day) { label in
                    Text(label.text)
                        .font(theme.uiSmall)
                        .foregroundStyle(label.day == shown ? theme.foreground : theme.muted)
                        .fixedSize()
                        .position(x: label.x, y: height + theme.pill / 2)
                }
            }
            .contentShape(Rectangle())
            .onContinuousHover { phase in
                switch phase {
                case .active(let point): hovered = plot.day(at: point.x)
                case .ended: hovered = nil
                }
            }
            .onTapGesture { point in
                focused = true
                if let day = plot.day(at: point.x) { views.setDay(id, days.days[day].title) }
            }
    }

    private func legend(_ days: SDUITimeDays, day: SDUITimeDays.Day) -> some View {
        FlowLayout(spacing: theme.spacing.xl, rowSpacing: theme.spacing.xs) {
            Text(day.title).font(theme.uiSmall.weight(.semibold)).foregroundStyle(theme.foreground)
            key(.work, days.workLabel, day.work)
            key(.limit, days.stopLabel, day.stopped)
        }
        .lineLimit(1)
        .padding(.leading, axisWidth + theme.spacing.l)
        .accessibilityHidden(true)
    }

    private func key(_ shape: SDUITimeShape, _ label: String, _ value: String) -> some View {
        HStack(spacing: theme.spacing.m) {
            TimeGlyph(shape: shape, colour: shape == .work ? theme.muted : nil)
            Text(label).foregroundStyle(theme.muted)
            Text(value).foregroundStyle(theme.foreground)
        }
        .font(theme.uiSmall.monospacedDigit())
    }

    private func small(_ text: String) -> CGFloat { PathText.width([text], theme: theme, small: true) }

    private func draw(_ plot: SDUITimeDaysPlot, shown: Int, context: inout GraphicsContext) {
        let column = CGRect(x: plot.column * CGFloat(shown), y: 0, width: plot.column, height: height + theme.pill)
        context.fill(Path(column), with: .color(focused ? theme.selected : theme.selectedIdle))
        var grid = Path()
        for y in [0.5, (height / 2).rounded() + 0.5, height - 0.5] {
            grid.move(to: CGPoint(x: 0, y: y))
            grid.addLine(to: CGPoint(x: plot.width, y: y))
        }
        context.stroke(grid, with: .color(theme.border), lineWidth: 1)
        let bars = plot.bars()
        context.fill(Path { $0.addRects(bars.filter { $0.shape == .work }.map(\.frame)) }, with: .color(theme.muted))
        for bar in bars where bar.shape != .work { TimeInk.draw(bar.shape, in: bar.frame, context: &context, theme: theme) }
    }

    private func handle(_ event: NSEvent, days: SDUITimeDays) -> Bool {
        guard event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty else { return false }
        switch event.keyCode {
        case 123: views.setDay(id, days.moved(views.day(id), by: -1))
        case 124: views.setDay(id, days.moved(views.day(id), by: 1))
        case 53 where views.day(id) != nil: views.setDay(id, nil)
        default: return false
        }
        hovered = nil
        return true
    }
}
