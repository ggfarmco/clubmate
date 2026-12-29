import SwiftUI

import CompanionKit

struct EventLabel: View {
    let item: SDUIItem
    let longestLead: String?
    var padding: CGFloat = 0
    var opens = false
    @Environment(\.rowFaintInk) private var faintInk

    @Environment(\.horizontalSizeClass) private var sizeClass

    private var journal: Bool { item.strong && item.lead?.hasPrefix("#") == true && !hasIcon }
    private var hasIcon: Bool { item.icon?.isEmpty == false }

    private var under: String? {
        let line = [hasIcon || journal ? item.lead : nil, item.detail].compactMap(\.self).filter { !$0.isEmpty }.joined(separator: SDUIItem.separator)
        return line.isEmpty ? nil : line
    }

    private var ink: AnyShapeStyle {
        if item.faint { return AnyShapeStyle(faintInk) }
        return AnyShapeStyle(item.strong ? Color.text : Color.captionInk)
    }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            if let icon = item.icon, hasIcon {
                Image(systemName: icon)
                    .foregroundStyle(Color.tone(item.tone) ?? (item.strong ? Color.text : Color.captionInk))
                    .frame(width: 28)
                    .accessibilityHidden(true)
            } else if !journal, let longestLead {
                Text(longestLead)
                    .hidden()
                    .overlay(alignment: .trailing) { Text(item.lead ?? "") }
                    .font(.footnote.monospacedDigit())
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
                    .fixedSize()
            }
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(item.label.textGlyphs)
                        .font(item.strong ? .subheadline.weight(.semibold) : .subheadline)
                        .foregroundStyle(ink)
                    if let badge = item.badge, !badge.isEmpty {
                        Spacer(minLength: 0)
                        BadgeView(text: badge, tone: item.tone)
                    }
                }
                if journal && PadLayout.on(sizeClass) {
                    ViewThatFits(in: .horizontal) {
                        HStack(alignment: .firstTextBaseline, spacing: 12) { details }.fixedSize()
                        VStack(alignment: .leading, spacing: 2) { details }
                    }
                } else {
                    details
                }
            }
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
            if opens {
                RowChevron(always: true)
            }
        }
        .padding(.leading, item.under ? 24 : 0)
        .padding(.vertical, padding)
        .frame(minHeight: 44)
        .contentShape(.rect)
    }

    @ViewBuilder private var details: some View {
        if let under {
            Text(under.textGlyphs).font(.footnote).foregroundStyle(Color.captionInk)
        }
        if let excerpt = item.excerpt {
            Text(excerpt.textGlyphs)
                .font(.footnote)
                .foregroundStyle(item.faint || item.excerptTone == "neutral" ? Color.captionInk : Color.tone(item.excerptTone) ?? Color.text)
                .lineLimit(2)
                .padding(.top, 2)
        }
    }

    static func longestLead(_ items: [SDUIItem]) -> String? {
        items.filter { $0.icon?.isEmpty != false }.compactMap(\.lead).max { $0.count < $1.count }
    }
}

extension String {
    var textGlyphs: String { replacing("↩", with: "↩\u{FE0E}") }
}

struct RouteNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.sduiInset) private var inset

    private var id: String { node.id ?? "" }
    private var views: SDUITimeViews { .shared }

    var body: some View {
        let title = node.string("title")
        let open = title == nil || views.isOpen(id, default: true)
        let rows = open ? node.routeRows { views.isOpen($0) } : []
        let columns = node.routeColumns()
        VStack(alignment: .leading, spacing: 0) {
            if let title {
                HeadPair {
                    FoldTitle(title: title, open: open) { views.toggle(id, default: true) }
                        .accessibilityIdentifier("sdui.route.fold")
                } trailing: {
                    if open, let columns {
                        NumberColumns(columns: columns, texts: columns.heads, level: .head).modifier(BesideOpenRow()).accessibilityHidden(true)
                    }
                }
            }
            if open, let plan = node.routePlan() {
                RoutePlan(id: id, summary: node.string("summary"), rows: plan)
            } else {
                steps(rows, columns: columns)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, inset)
        .environment(\.stepTimes, node.string("action").map { action in StepTimes { times in context.run { await $0.fire(node, .named(action, .string(times))) } } })
        .environment(\.stepOpens, node.string("open").map { action in StepTimes { session in context.run { await $0.fire(node, .named(action, .string(session))) } } })
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.route")
    }

    private func steps(_ rows: [SDUIRouteRow], columns: SDUIRouteColumns?) -> some View {
        let dots = rows.count { !$0.plain }
        return ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
            let first = index == 0, last = index == dots - 1
            switch row {
            case .step(let step):
                RouteStepRow(id: "\(id)/\(step.id)", step: step, columns: columns, first: first, last: last)
            case .fold(let key, let label):
                RouteRow(state: .unvisited, first: first, last: last) {
                    FoldLink(text: label, open: views.isOpen(key)) { views.toggle(key) }
                }
            }
        }
    }
}

struct StepTimes {
    let open: @MainActor (String) -> Void
}

extension EnvironmentValues {
    @Entry var stepTimes: StepTimes?
    @Entry var stepOpens: StepTimes?
}

private struct OpenMark: View {
    var body: some View {
        Image(systemName: "chevron.right")
            .font(.footnote.weight(.semibold))
            .foregroundStyle(Color.faint)
    }
}

private struct BesideOpenRow: ViewModifier {
    @Environment(\.stepOpens) private var opener

    func body(content: Content) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            content
            if opener != nil { OpenMark().hidden() }
        }
    }
}

private struct OpenRow: ViewModifier {
    let opens: SDUIStepSessions
    let label: String
    var open = false
    var unfold: (() -> Void)?

    @Environment(\.stepOpens) private var opener

    private var press: (@MainActor () -> Void)? {
        guard let opener else { return nil }
        if let unfold { return { withAnimation(.easeInOut(duration: 0.2), unfold) } }
        guard let session = opens.link.open else { return nil }
        return { opener.open(session) }
    }

    func body(content: Content) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            content.frame(maxWidth: .infinity, alignment: .leading)
            if let press {
                Button(action: press) {
                    OpenMark()
                        .rotationEffect(.degrees(open ? 90 : 0))
                        .padding(LinkText.reach)
                        .contentShape(.rect)
                        .padding(-LinkText.reach)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(unfold == nil ? "Open the session, \(label)" : "Sessions, \(label), \(open ? "open" : "folded")")
            } else if opener != nil {
                OpenMark().hidden()
            }
        }
        .contentShape(.rect)
        .gesture(TapGesture().onEnded { press?() }, isEnabled: press != nil)
    }
}

struct StepTime: View {
    let text: String
    let times: String?

    @Environment(\.stepTimes) private var opener

    var body: some View {
        if let times, let opener, !text.isEmpty {
            LinkText(text: text) { opener.open(times) }
                .accessibilityLabel("\(text), time and tokens")
        } else {
            Text(text)
        }
    }
}

struct LinkText: View {
    static let reach: CGFloat = 13

    let text: String
    let press: () -> Void

    var body: some View {
        Button(action: press) {
            Text(text)
                .underline()
                .padding(.vertical, Self.reach)
                .contentShape(.rect)
                .padding(.vertical, -Self.reach)
        }
        .buttonStyle(.plain)
    }
}

struct RouteRow<Content: View>: View {
    let state: SDUIRouteStep.State
    let first: Bool
    let last: Bool
    var plain = false
    var gate = false
    @ViewBuilder let content: Content
    @ScaledMetric(relativeTo: .subheadline) private var line: CGFloat = 20

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            ZStack(alignment: .top) {
                VStack(spacing: 0) {
                    (first ? Color.clear : Color.border).frame(width: 1, height: line / 2)
                    (last ? Color.clear : Color.border).frame(width: 1).frame(maxHeight: .infinity)
                }
                RouteDot(state: state, gate: gate)
                    .frame(height: line)
            }
            .frame(width: 20)
            .opacity(plain ? 0 : 1)
            content
                .frame(minHeight: line)
                .padding(.bottom, 12)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .fixedSize(horizontal: false, vertical: true)
    }
}

private struct RouteStepRow: View {
    let id: String
    let step: SDUIRouteStep
    let columns: SDUIRouteColumns?
    let first: Bool
    let last: Bool

    private var views: SDUITimeViews { .shared }
    private var visitsOpen: Bool { views.isOpen(id) }
    private var runs: String { id + "/sessions" }
    private var opensVisits: Bool { step.visits.contains { $0.opens.any } }
    private var unfold: (() -> Void)? {
        if opensVisits { return { views.toggle(id) } }
        return step.opens.several ? { views.toggle(runs) } : nil
    }

    private var current: Bool { [.here, .waits, .blocked].contains(step.state) }

    private var ink: Color {
        switch step.state {
        case .here, .blocked, .done: .text
        case .waits: .warningInk
        case .skipped, .ahead, .unvisited: .captionInk
        }
    }

    var body: some View {
        RouteRow(state: step.state, first: first, last: last, plain: step.plain) {
            VStack(alignment: .leading, spacing: 4) {
                top.modifier(OpenRow(opens: step.opens, label: step.name, open: opensVisits ? visitsOpen : views.isOpen(runs), unfold: unfold))
                if step.time == nil, let note = step.note { under(note) }
                if views.isOpen(runs) { sessions(step.opens.sessions) }
                if visitsOpen { visits }
                ForEach(Array(step.tail(open: visitsOpen).enumerated()), id: \.offset) { _, line in
                    NumberLine(label: line.label, texts: [line.value, line.spend, line.share], columns: columns, level: step.visits.isEmpty ? .part : .tail)
                        .modifier(BesideOpenRow())
                }
                ForEach(Array(step.parts.enumerated()), id: \.offset) { _, part in
                    NumberLine(label: part.label, texts: [part.value, part.spend, part.share], columns: columns)
                        .modifier(BesideOpenRow())
                }
                if let split = step.split { under(split) }
                if let usage = step.usage { under(usage) }
                if let gate = step.gate { under("◇ " + gate) }
                if let back = step.back { under(back) }
            }
            .fixedSize(horizontal: false, vertical: true)
        }
        .accessibilityElement(children: step.acts ? .contain : .ignore)
        .accessibilityLabel(step.spoken)
    }

    @ViewBuilder
    private var top: some View {
        if let columns, step.time != nil || step.spend != nil {
            let numbers = NumberColumns(columns: columns, texts: [step.time, step.spend, step.share], level: .step, times: step.times)
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    head.frame(minWidth: 90, idealWidth: 90, maxWidth: .infinity, alignment: .leading)
                    numbers
                }
                VStack(alignment: .trailing, spacing: 2) {
                    head.frame(maxWidth: .infinity, alignment: .leading)
                    numbers
                }
            }
        } else {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                head
                if let time = step.time {
                    Spacer(minLength: 0)
                    StepTime(text: time, times: step.times)
                        .font(.subheadline.weight(.semibold).monospacedDigit())
                        .foregroundStyle(Color.text)
                        .lineLimit(1)
                        .fixedSize()
                }
            }
        }
    }

    @ViewBuilder
    private var head: some View {
        if let count = step.count, step.visits.isEmpty || opensVisits {
            VStack(alignment: .leading, spacing: 2) {
                name
                under(count)
            }
        } else if let count = step.count {
            let link = FoldLink(text: count, open: visitsOpen) { views.toggle(id) }
                .accessibilityIdentifier("sdui.route.visits.\(step.id)")
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    name.fixedSize()
                    link
                }
                VStack(alignment: .leading, spacing: 2) {
                    name
                    link
                }
            }
        } else {
            name
        }
    }

    private var name: some View {
        let note = step.time == nil ? nil : step.note
        return Text([step.name, note].compactMap(\.self).joined(separator: SDUIItem.separator))
            .font(current ? .subheadline.weight(.semibold) : .subheadline)
            .foregroundStyle(ink)
    }

    private var visits: some View {
        let limit = views.limit(id), left = step.visits.count - limit
        return VStack(alignment: .leading, spacing: 4) {
            ForEach(Array(step.visits.prefix(limit).enumerated()), id: \.offset) { index, visit in
                let key = "\(id)/visit/\(index)"
                NumberLine(label: visit.span, texts: [visit.value, visit.spend, visit.share], columns: columns, times: visit.times)
                    .modifier(OpenRow(opens: visit.opens, label: visit.span, open: views.isOpen(key), unfold: visit.opens.several ? { views.toggle(key) } : nil))
                    .padding(.vertical, visit.opens.any ? 8 : 0)
                if views.isOpen(key) { sessions(visit.opens.sessions) }
                if let split = visit.split { under(split).padding(.leading, 12) }
            }
            if left > 0 {
                FoldLink(text: "Show \(min(left, SDUITimeViews.visitMore)) more visits", open: false) { views.showMore(id) }
                    .padding(.vertical, 8)
            }
        }
    }

    private func sessions(_ rows: [SDUIStepSession]) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, session in
                Text(session.label)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .modifier(OpenRow(opens: SDUIStepSessions(link: session.link), label: session.label))
                    .padding(.vertical, 8)
            }
        }
        .padding(.leading, 12)
    }

    private func under(_ text: String) -> some View {
        Text(text.textGlyphs)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
    }
}

struct RouteDot: View {
    let state: SDUIRouteStep.State
    var gate = false

    var body: some View {
        mark
            .frame(width: 12, height: 12)
            .background(Circle().fill(Color.ground).padding(-2))
    }

    @ViewBuilder
    private var mark: some View {
        switch state {
        case .done:
            Circle().fill(Color.captionInk).overlay {
                Image(systemName: "checkmark")
                    .font(.system(size: 7, weight: .heavy))
                    .foregroundStyle(Color.ground)
            }
        case .skipped, .unvisited:
            Circle().strokeBorder(Color.captionInk, style: StrokeStyle(lineWidth: 1.5, dash: [2, 2]))
        case .here:
            Circle().fill(Color.text).background(Circle().fill(Color.surface2).padding(-4))
        case .waits:
            Circle().fill(Color.warning)
        case .blocked:
            Circle().fill(Color.danger)
        case .ahead where gate:
            Rectangle().strokeBorder(Color.text, lineWidth: 1.5).scaleEffect(0.88).rotationEffect(.degrees(45))
        case .ahead:
            Circle().strokeBorder(Color.faint, lineWidth: 1.5)
        }
    }
}
