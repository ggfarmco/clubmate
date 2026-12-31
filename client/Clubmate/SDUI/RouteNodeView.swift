import SwiftUI

import ClubmateKit

struct RouteNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch

    private var id: String { node.id ?? "" }
    @Environment(FactoryViews.self) private var windowViews: FactoryViews?
    private var views: SDUITimeViews { windowViews?.times ?? .shared }

    var body: some View {
        let title = node.string("title")
        let open = title == nil || views.isOpen(id, default: true)
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            let widths = self.widths
            if let title {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.xl) {
                    FoldHeading(title: title, open: open) { views.toggle(id, default: true) }
                        .testRow(id, label: title, selected: open)
                    Spacer(minLength: 0)
                    if open, let heads = node.routeColumns()?.heads {
                        RouteNumbers(widths: widths, texts: heads, level: .head)
                    }
                }
            }
            if open { steps(widths) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .environment(\.stepTimes, node.string("action").map { action in StepTimes { dispatch(node, .named(action, .string($0))) } })
        .environment(\.stepOpens, node.string("open").map { action in StepTimes { dispatch(node, .named(action, .string($0))) } })
    }

    private var widths: [CGFloat] {
        node.routeColumns()?.widths { PathText.width([$0], theme: theme, small: true) } text: { PathText.width([$0], theme: theme, bold: true) } ?? []
    }

    private func steps(_ widths: [CGFloat]) -> some View {
        let rows = node.routeRows(isOpen: { views.isOpen($0) })
        let dots = rows.count { !$0.plain }
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
                let first = index == 0, last = index == dots - 1
                switch row {
                case .step(let step):
                    RouteStepRow(id: "\(id)/\(step.id)", step: step, widths: widths, roomy: node.string("title") != nil, first: first, last: last)
                        .testRow("\(id)/\(step.id)", label: step.spoken, selected: step.state == .here)
                case .fold(let key, let label):
                    RouteFoldRow(label: label, open: views.isOpen(key), first: first, last: last) { views.toggle(key) }
                        .testRow(key, label: label, selected: views.isOpen(key))
                }
            }
        }
    }
}

struct StepTimes: Equatable {
    let open: @MainActor (String) -> Void

    nonisolated static func == (_: StepTimes, _: StepTimes) -> Bool { true }
}

extension EnvironmentValues {
    @Entry var stepTimes: StepTimes?
    @Entry var stepOpens: StepTimes?
    @Entry var openMark: OpenMark?
}

struct OpenMark: Equatable {
    let open: @MainActor () -> Void

    nonisolated static func == (_: OpenMark, _: OpenMark) -> Bool { true }
}

private struct OpenMarked: ViewModifier {
    @Environment(\.openMark) private var mark
    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        content.overlay(alignment: .leading) {
            if let mark {
                Button(action: mark.open) {
                    Text("Open").font(theme.uiSmall).underline().foregroundStyle(theme.accentInk)
                }
                .buttonStyle(.plain)
                .focusable(false)
                .fixedSize()
                .padding(.horizontal, theme.spacing.l)
                .background { theme.background.overlay(theme.hover) }
                .frame(width: 0, alignment: .trailing)
            }
        }
    }
}

private struct OpenRow: ViewModifier {
    let opens: SDUIStepSessions
    var unfold: (() -> Void)?

    @State private var hovering = false
    @Environment(\.stepOpens) private var opener
    @Environment(\.theme) private var theme

    private var open: (@MainActor () -> Void)? {
        guard let opener, let session = opens.link.open else { return nil }
        return { opener.open(session) }
    }

    private var press: (@MainActor () -> Void)? {
        if let unfold { return { Motion.disclose(unfold) } }
        return open
    }

    func body(content: Content) -> some View {
        if let press {
            content
                .environment(\.openMark, hovering && unfold == nil && !opens.link.selected ? OpenMark(open: press) : nil)
                .background {
                    RoundedRectangle(cornerRadius: theme.radius.s)
                        .fill(opens.link.selected ? theme.selected : hovering ? theme.hover : .clear)
                        .padding(.horizontal, -theme.spacing.m)
                        .padding(.vertical, -theme.spacing.xs / 2)
                }
                .contentShape(Rectangle().inset(by: -theme.spacing.xs / 2))
                .onHover { hovering = $0 }
                .onTapGesture(perform: press)
                .accessibilityAction(named: unfold == nil ? "Open session" : "Show sessions", press)
        } else if let help = opens.link.help {
            content.help(help)
        } else {
            content
        }
    }
}

private struct StepSessionRows: View {
    let sessions: [SDUIStepSession]

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            ForEach(Array(sessions.enumerated()), id: \.offset) { _, session in
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                    Text(session.label)
                        .lineLimit(1)
                        .truncationMode(.label)
                    Spacer(minLength: 0)
                    Color.clear.frame(width: 1, height: 1).modifier(OpenMarked())
                }
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .modifier(OpenRow(opens: SDUIStepSessions(link: session.link)))
                .testRow(session.link.open ?? session.label, label: session.label, selected: session.link.selected)
            }
        }
        .padding(.leading, theme.spacing.xl)
    }
}

private struct StepTime: View {
    let text: String
    let times: String?
    var ink: Color?

    @Environment(\.stepTimes) private var opener

    var body: some View {
        if let times, let opener, !text.isEmpty {
            TextLink(text: text, ink: ink) { opener.open(times) }
                .accessibilityLabel("\(text), time and tokens")
        } else {
            Text(text)
        }
    }
}

struct FoldHeading: View {
    let title: String
    var note: String?
    var quiet = false
    let open: Bool
    let toggle: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button { Motion.disclose(toggle) } label: {
            HStack(spacing: theme.spacing.m) {
                DisclosureChevron(expanded: open).foregroundStyle(theme.muted)
                Text(title).font(quiet ? theme.ui : theme.strong).foregroundStyle(hovering ? theme.accentInk : theme.foreground)
                if let note {
                    Text("· " + note).font(theme.uiSmall).foregroundStyle(theme.muted)
                }
            }
            .lineLimit(1)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .accessibilityLabel([title, note, open ? "open" : "folded"].compactMap(\.self).joined(separator: ", "))
    }
}

private struct FoldLink: View {
    let text: String
    let open: Bool
    let toggle: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button { Motion.disclose(toggle) } label: {
            Text(text)
                .font(theme.uiSmall)
                .fixedSize()
                .padding(.trailing, theme.uiSize)
                .overlay(alignment: .trailing) { DisclosureChevron(expanded: open) }
                .foregroundStyle(hovering ? theme.foreground : theme.muted)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .accessibilityLabel("\(text), \(open ? "open" : "folded")")
    }
}

private struct RouteFoldRow: View {
    let label: String
    let open: Bool
    let first: Bool
    let last: Bool
    let toggle: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .top, spacing: theme.spacing.m) {
            RouteRail(state: .unvisited, first: first, last: last)
            FoldLink(text: label, open: open, toggle: toggle)
                .frame(minHeight: theme.pill)
                .padding(.bottom, theme.spacing.s)
            Spacer(minLength: 0)
        }
        .fixedSize(horizontal: false, vertical: true)
    }
}

private struct RouteRail: View {
    let state: SDUIRouteStep.State
    let first: Bool
    let last: Bool

    @Environment(\.theme) private var theme

    var body: some View {
        let gap = theme.pill / 2, k = theme.uiSize / 12
        ZStack(alignment: .top) {
            VStack(spacing: 0) {
                (first ? Color.clear : theme.borderStrong).frame(width: 1, height: gap)
                (last ? Color.clear : theme.borderStrong).frame(width: 1).frame(maxHeight: .infinity)
            }
            RouteDot(state: state, k: k)
                .frame(height: gap * 2)
        }
        .frame(width: 18 * k)
    }
}

private struct RouteStepRow: View {
    let id: String
    let step: SDUIRouteStep
    let widths: [CGFloat]
    let roomy: Bool
    let first: Bool
    let last: Bool

    @Environment(\.theme) private var theme

    private var k: CGFloat { theme.uiSize / 12 }
    @Environment(FactoryViews.self) private var windowViews: FactoryViews?
    private var views: SDUITimeViews { windowViews?.times ?? .shared }
    private var timed: Bool { step.time != nil }
    private var visitsOpen: Bool { views.isOpen(id, default: step.visitSelected) }
    private var unfold: (() -> Void)? {
        if step.visits.contains(where: \.opens.any) { return toggleVisits }
        return step.opens.several ? { toggle(id + "/sessions", step.opens) } : nil
    }

    private func toggleVisits() { views.toggle(id, default: step.visitSelected) }
    private func toggle(_ key: String, _ opens: SDUIStepSessions) { views.toggle(key, default: opens.selected) }
    private func shows(_ key: String, _ opens: SDUIStepSessions) -> Bool { opens.several && views.isOpen(key, default: opens.selected) }

    var body: some View {
        HStack(alignment: .top, spacing: theme.spacing.m) {
            if step.plain {
                Color.clear.frame(width: 18 * k, height: 1)
            } else {
                RouteRail(state: step.state, first: first, last: last)
            }
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                top
                    .modifier(OpenRow(opens: step.opens, unfold: unfold))
                    .padding(.vertical, inset)
                if shows(id + "/sessions", step.opens) { StepSessionRows(sessions: step.opens.sessions) }
                if visitsOpen { visits }
                ForEach(Array(step.tail(open: visitsOpen).enumerated()), id: \.offset) { _, line in
                    TimePair(label: line.label, texts: [line.value, line.spend, line.share], widths: widths, level: step.visits.isEmpty ? .part : .tail)
                }
                ForEach(Array(step.parts.enumerated()), id: \.offset) { _, part in
                    TimePair(label: part.label, texts: [part.value, part.spend, part.share], widths: widths)
                }
                if let split = step.split { under(split) }
                if let usage = step.usage { under(usage) }
                if let gate = step.gate {
                    GateLine(text: gate, k: k)
                }
                if let back = step.back { under(back) }
            }
            .padding(.bottom, (bare ? 0 : theme.spacing.s) + (roomy ? theme.spacing.s : 0))
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .fixedSize(horizontal: false, vertical: true)
        .accessibilityElement(children: step.acts ? .contain : .ignore)
        .accessibilityLabel(step.spoken)
    }

    private var inset: CGFloat {
        let font = theme.nsFont(size: theme.typeSize, bold: false)
        return max((theme.pill - (font.ascender - font.descender + font.leading).rounded(.up)) / 2, 0)
    }

    private var bare: Bool { step.gate == nil && step.back == nil && step.split == nil && step.usage == nil && step.parts.isEmpty && step.tail(open: visitsOpen).isEmpty && !visitsOpen }

    @ViewBuilder
    private var top: some View {
        if widths.isEmpty {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                head
                if let time = step.time {
                    Spacer(minLength: 0)
                    StepTime(text: time, times: step.times).font(theme.strong).foregroundStyle(theme.foreground).lineLimit(1).fixedSize().modifier(OpenMarked())
                }
            }
        } else if step.time == nil, step.spend == nil {
            head
        } else {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                    HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                        line.lineLimit(1)
                        if let count = step.count { link(count) }
                    }
                    Spacer(minLength: 0)
                    numbers
                }
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                    head.frame(minWidth: 150 * k, idealWidth: 150 * k, maxWidth: .infinity, alignment: .leading)
                    numbers
                }
                VStack(alignment: .trailing, spacing: theme.spacing.xs) {
                    head.frame(maxWidth: .infinity, alignment: .leading)
                    numbers
                }
            }
        }
    }

    private var numbers: some View {
        RouteNumbers(widths: widths, texts: [step.time, step.spend, step.share], level: .step, times: step.times)
    }

    @ViewBuilder
    private var head: some View {
        if let count = step.count {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                    line
                    link(count)
                }
                VStack(alignment: .leading, spacing: 0) {
                    line
                    link(count)
                }
            }
        } else {
            line
        }
    }

    @ViewBuilder
    private func link(_ count: String) -> some View {
        if step.visits.isEmpty {
            Text(count).font(theme.uiSmall).foregroundStyle(theme.muted).lineLimit(1).fixedSize()
        } else {
            FoldLink(text: count, open: visitsOpen) { toggleVisits() }
                .testRow(id + "/visits", label: count, selected: visitsOpen)
        }
    }

    private var visits: some View {
        let limit = max(views.limit(id), (step.visits.firstIndex { $0.opens.selected } ?? -1) + 1)
        let left = step.visits.count - limit
        return VStack(alignment: .leading, spacing: theme.spacing.xs) {
            ForEach(Array(step.visits.prefix(limit).enumerated()), id: \.offset) { index, visit in
                let key = "\(id)/visit/\(index)"
                TimePair(label: visit.span, texts: [visit.value, visit.spend, visit.share], widths: widths, times: visit.times)
                    .modifier(OpenRow(opens: visit.opens, unfold: visit.opens.several ? { toggle(key, visit.opens) } : nil))
                    .testRow(key, label: visit.span, selected: visit.opens.selected)
                if shows(key, visit.opens) { StepSessionRows(sessions: visit.opens.sessions) }
                if let split = visit.split {
                    under(split).padding(.leading, theme.spacing.xl)
                }
            }
            if left > 0 {
                FoldLink(text: "Show \(min(left, SDUITimeViews.visitMore)) more visits", open: false) { views.showMore(id) }
            }
        }
    }

    private func under(_ text: String) -> some View {
        Text(text)
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .fixedSize(horizontal: false, vertical: true)
    }

    private var line: some View {
        let strong = step.state == .here || step.state == .waits || step.state == .blocked
        let name = Text(step.label)
            .font(strong ? theme.strong : theme.ui)
            .foregroundStyle(ink)
        let role = Text(step.role.map { SDUIItem.separator + $0 } ?? "")
            .font(timed ? theme.uiSmall : strong ? theme.strong : theme.ui)
            .foregroundStyle(timed ? theme.muted : ink)
        let note = Text(step.note.map { SDUIItem.separator + $0 } ?? "")
            .font(timed && step.state == .waits ? theme.strong : theme.uiSmall)
            .foregroundStyle(timed && step.state == .waits ? ink : theme.muted)
        return Text("\(name)\(role)\(note)")
            .fixedSize(horizontal: false, vertical: true)
    }

    private var ink: Color {
        switch step.state {
        case .here, .blocked: theme.foreground
        case .waits: theme.warningInk
        case .done: theme.text2
        case .skipped, .ahead, .unvisited: theme.muted
        }
    }
}

private struct TimePair: View {
    let label: String
    let texts: [String?]
    let widths: [CGFloat]
    var level = RouteNumbers.Level.part
    var times: String?

    @Environment(\.theme) private var theme

    private var numbers: some View {
        RouteNumbers(widths: widths, texts: texts, level: level, times: times)
    }

    private var k: CGFloat { theme.uiSize / 12 }

    var body: some View {
        Group {
            if widths.isEmpty {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                    Text(label).fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 0)
                    if let value = texts.first ?? nil { StepTime(text: value, times: times, ink: theme.muted).lineLimit(1).fixedSize().modifier(OpenMarked()) }
                }
            } else {
                ViewThatFits(in: .horizontal) {
                    HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                        Text(label).lineLimit(1)
                        Spacer(minLength: 0)
                        numbers
                    }
                    HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                        Text(label).fixedSize(horizontal: false, vertical: true)
                            .frame(minWidth: 150 * k, idealWidth: 150 * k, maxWidth: .infinity, alignment: .leading)
                        numbers
                    }
                    VStack(alignment: .trailing, spacing: theme.spacing.xs) {
                        Text(label).fixedSize(horizontal: false, vertical: true).frame(maxWidth: .infinity, alignment: .leading)
                        numbers
                    }
                }
            }
        }
        .font(theme.uiSmall)
        .foregroundStyle(level == .tail ? theme.text2 : theme.muted)
        .padding(.top, level == .tail ? theme.spacing.xs : 0)
    }
}

private struct RouteNumbers: View {
    enum Level {
        case head, step, part, tail
    }

    let widths: [CGFloat]
    let texts: [String?]
    let level: Level
    var times: String?

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.xl) {
            ForEach(Array(widths.enumerated()), id: \.offset) { column, width in
                StepTime(text: texts.indices.contains(column) ? texts[column] ?? "" : "", times: column == 0 ? times : nil, ink: ink(column))
                    .font(level != .step ? theme.uiSmall : strong(column) ? theme.strong : theme.ui)
                    .foregroundStyle(ink(column))
                    .lineLimit(1)
                    .frame(width: width, alignment: .trailing)
            }
        }
        .fixedSize()
        .modifier(OpenMarked())
    }

    private func strong(_ column: Int) -> Bool { column != 1 || widths.count < 3 }

    private func ink(_ column: Int) -> Color {
        switch level {
        case .head, .part: theme.muted
        case .step: strong(column) ? theme.foreground : theme.muted
        case .tail: strong(column) ? theme.text2 : theme.muted
        }
    }
}

private struct RouteDot: View {
    let state: SDUIRouteStep.State
    let k: CGFloat

    @Environment(\.theme) private var theme

    var body: some View {
        mark
            .frame(width: 10 * k, height: 10 * k)
            .background(Circle().fill(theme.background).padding(-2 * k))
    }

    @ViewBuilder
    private var mark: some View {
        switch state {
        case .done:
            Circle().fill(theme.muted).overlay {
                Image(systemName: "checkmark")
                    .font(.system(size: 6 * k, weight: .heavy))
                    .foregroundStyle(theme.background)
            }
        case .skipped, .unvisited:
            Circle().strokeBorder(theme.muted, style: StrokeStyle(lineWidth: 1.5 * k, dash: [2 * k, 2 * k]))
        case .here:
            Circle().fill(theme.foreground).background(Circle().fill(theme.selectedIdle).padding(-3 * k))
        case .waits:
            Circle().fill(theme.warning)
        case .blocked:
            Circle().fill(theme.danger)
        case .ahead:
            Circle().strokeBorder(theme.borderStrong, lineWidth: 1.5 * k)
        }
    }
}
