import SwiftUI

import ClubmateKit

struct RouteNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme

    private var id: String { node.id ?? "" }
    private var views: SDUITimeViews { .shared }

    var body: some View {
        let title = node.string("title")
        let open = title == nil || views.isOpen(id, default: true)
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            if let title {
                FoldHeading(title: title, open: open) { views.toggle(id, default: true) }
                    .testRow(id, label: title, selected: open)
            }
            if open { steps }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var steps: some View {
        let rows = node.routeRows(isOpen: { views.isOpen($0) })
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
                let first = index == 0, last = index == rows.count - 1
                switch row {
                case .step(let step):
                    RouteStepRow(id: "\(id)/\(step.id)", step: step, roomy: node.string("title") != nil, first: first, last: last)
                        .testRow("\(id)/\(step.id)", label: step.spoken, selected: step.state == .here)
                case .fold(let key, let label):
                    RouteFoldRow(label: label, open: views.isOpen(key), first: first, last: last) { views.toggle(key) }
                        .testRow(key, label: label, selected: views.isOpen(key))
                }
            }
        }
    }
}

struct FoldHeading: View {
    let title: String
    var note: String?
    let open: Bool
    let toggle: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button { Motion.disclose(toggle) } label: {
            HStack(spacing: theme.spacing.m) {
                DisclosureChevron(expanded: open).foregroundStyle(theme.muted)
                Text(title).font(theme.strong).foregroundStyle(hovering ? theme.accentInk : theme.foreground)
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
    let roomy: Bool
    let first: Bool
    let last: Bool

    @Environment(\.theme) private var theme

    private var k: CGFloat { theme.uiSize / 12 }
    private var views: SDUITimeViews { .shared }
    private var timed: Bool { step.time != nil }
    private var visitsOpen: Bool { views.isOpen(id) }

    var body: some View {
        HStack(alignment: .top, spacing: theme.spacing.m) {
            RouteRail(state: step.state, first: first, last: last)
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                    head
                    if let time = step.time {
                        Spacer(minLength: 0)
                        Text(time).font(theme.strong).foregroundStyle(theme.foreground).lineLimit(1).fixedSize()
                    }
                }
                .padding(.vertical, inset)
                if visitsOpen { visits }
                ForEach(Array(step.parts.enumerated()), id: \.offset) { _, part in
                    TimePair(label: part.label, value: part.value)
                }
                if let split = step.split { under(split) }
                if let gate = step.gate {
                    GateLine(text: gate, k: k)
                }
                if let back = step.back { under(back) }
            }
            .padding(.bottom, (bare ? 0 : theme.spacing.s) + (roomy ? theme.spacing.s : 0))
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .fixedSize(horizontal: false, vertical: true)
        .accessibilityElement(children: step.count == nil ? .ignore : .contain)
        .accessibilityLabel(step.spoken)
    }

    private var inset: CGFloat {
        let font = theme.nsFont(size: theme.typeSize, bold: false)
        return max((theme.pill - (font.ascender - font.descender + font.leading).rounded(.up)) / 2, 0)
    }

    private var bare: Bool { step.gate == nil && step.back == nil && step.split == nil && step.parts.isEmpty && !visitsOpen }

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

    private func link(_ count: String) -> some View {
        FoldLink(text: count, open: visitsOpen) { views.toggle(id) }
            .testRow(id + "/visits", label: count, selected: visitsOpen)
    }

    private var visits: some View {
        let limit = views.limit(id)
        let left = step.visits.count - limit
        return VStack(alignment: .leading, spacing: theme.spacing.xs) {
            ForEach(Array(step.visits.prefix(limit).enumerated()), id: \.offset) { _, visit in
                TimePair(label: visit.span, value: visit.value)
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
    let value: String?

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
            Text(label).fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            if let value { Text(value).lineLimit(1).fixedSize() }
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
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
