import SwiftUI

import ClubmateProtocol

struct RoutePlan: View {
    let id: String
    let summary: String?
    let rows: [SDUIRoutePlanRow]

    var body: some View {
        let last = rows.lastIndex { if case .step = $0 { true } else { false } } ?? 0
        let refs = Dictionary(rows.flatMap(\.steps).map { ($0.id, $0) }) { first, _ in first }
        VStack(alignment: .leading, spacing: 0) {
            if let summary {
                Text(summary)
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                    .padding(.bottom, 18)
            }
            ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
                switch row {
                case .step(let step):
                    RouteRow(state: step.state, first: index == 0, last: index == last, gate: step.marks.decides != nil) {
                        PlanStep(id: "\(id)/\(step.id)", step: step, refs: refs)
                    }
                case .tray(let tray, let steps):
                    PlanTray(id: "\(id)/\(row.id)", tray: tray, steps: steps, refs: refs, last: index > last)
                }
            }
        }
        .frame(maxWidth: 740, alignment: .leading)
    }
}

private extension SDUIRoutePlanRow {
    var steps: [SDUIRouteStep] {
        switch self {
        case .step(let step): [step]
        case .tray(_, let steps): steps
        }
    }
}

private struct PlanTray: View {
    let id: String
    let tray: SDUIStepTray
    let steps: [SDUIRouteStep]
    let refs: [String: SDUIRouteStep]
    let last: Bool

    private var views: SDUITimeViews { .shared }

    var body: some View {
        let open = tray.title == nil || views.isOpen(id)
        HStack(alignment: .top, spacing: 12) {
            (last ? Color.clear : Color.border)
                .frame(width: 1)
                .frame(maxHeight: .infinity)
                .frame(width: 20)
            HStack(alignment: .top, spacing: 16) {
                Color.border.frame(width: 1).frame(maxHeight: .infinity)
                VStack(alignment: .leading, spacing: 10) {
                    if let title = tray.title {
                        PlanFold(open: open) {
                            views.toggle(id)
                        } label: {
                            Text(title).font(.subheadline).foregroundStyle(Color.text)
                            if !open { PlanLine(steps.map(\.label).joined(separator: ", ")) }
                            if let note = tray.note { PlanLine(note) }
                        }
                        .accessibilityIdentifier("sdui.route.tray")
                    }
                    if open {
                        ForEach(steps) { step in
                            PlanStep(id: "\(id)/\(step.id)", step: step, refs: refs, note: tray.title == nil ? tray.note : nil)
                        }
                    }
                }
            }
            .padding(.bottom, 16)
        }
        .fixedSize(horizontal: false, vertical: true)
    }
}

private struct PlanStep: View {
    let id: String
    let step: SDUIRouteStep
    let refs: [String: SDUIRouteStep]
    var note: String?

    private var views: SDUITimeViews { .shared }

    var body: some View {
        let open = step.marks.pick != nil && views.isOpen(id)
        VStack(alignment: .leading, spacing: 8) {
            if step.marks.pick != nil {
                PlanFold(open: open) { views.toggle(id) } label: { words(open) }
                    .accessibilityLabel([step.spokenPlan, note].compactMap(\.self).joined(separator: ", "))
                    .accessibilityIdentifier("sdui.route.step.\(step.id)")
            } else {
                VStack(alignment: .leading, spacing: 2) { words(false) }
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(step.spokenPlan)
            }
            if open, let pick = step.marks.pick { PlanMoves(pick: pick, refs: refs) }
        }
    }

    @ViewBuilder
    private func words(_ open: Bool) -> some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 8) {
                name(open).fixedSize()
                tag
            }
            VStack(alignment: .leading, spacing: 2) {
                name(open)
                tag
            }
        }
        who(open).font(.footnote)
        if !open {
            if let also = step.marks.also { PlanLine(also) }
            if step.marks.pick == nil, let back = step.back { PlanLine(back) }
            if let note { PlanLine(note) }
        }
    }

    private func name(_ open: Bool) -> some View {
        let number = Text(step.marks.no.map { "\($0)  " } ?? "").foregroundStyle(Color.captionInk)
        return Text("\(number)\(Text(step.name).foregroundStyle(Color.text))")
            .font(open ? .subheadline.weight(.semibold) : .subheadline)
    }

    @ViewBuilder
    private var tag: some View {
        if let tag = step.tag { BadgeView(text: tag, tone: "warning") }
    }

    private func who(_ open: Bool) -> Text {
        var parts: [Text] = []
        if let who = step.marks.short ?? step.note { parts.append(Text(who).foregroundStyle(step.marks.vacant ? Color.warningInk : .captionInk)) }
        if let decides = step.marks.decides { parts.append(Text("◇ " + decides).foregroundStyle(Color.text)) }
        if !open, let counts = step.marks.counts { parts.append(Text(counts).foregroundStyle(Color.captionInk)) }
        let dot = Text(SDUIItem.separator).foregroundStyle(Color.captionInk)
        return parts.dropFirst().reduce(parts.first ?? Text("")) { Text("\($0)\(dot)\($1)") }
    }
}

private struct PlanLine: View {
    let text: String

    init(_ text: String) { self.text = text }

    var body: some View {
        Text(text.textGlyphs)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
    }
}

private struct PlanFold<Label: View>: View {
    let open: Bool
    let toggle: () -> Void
    @ViewBuilder let label: Label

    var body: some View {
        Button {
            withAnimation(.easeInOut(duration: 0.2), toggle)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                VStack(alignment: .leading, spacing: 2) { label }
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                RowChevron(always: true)
                    .environment(\.rowFaintInk, .faint)
                    .rotationEffect(.degrees(open ? 90 : 0))
            }
            .padding(.vertical, 5)
            .contentShape(.rect)
            .padding(.vertical, -5)
        }
        .buttonStyle(.plain)
        .accessibilityValue(open ? "Expanded" : "Collapsed")
    }
}

private struct PlanMoves: View {
    let pick: SDUIStepPick
    let refs: [String: SDUIRouteStep]

    @ScaledMetric(relativeTo: .subheadline) private var column: CGFloat = 190
    @ScaledMetric(relativeTo: .subheadline) private var number: CGFloat = 20
    private static let across = 3

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ForEach(Array(pick.lines.enumerated()), id: \.offset) { _, line in PlanLine(line) }
            ViewThatFits(in: .horizontal) {
                columns
                VStack(alignment: .leading, spacing: 12) {
                    ForEach(Array(pick.groups.enumerated()), id: \.offset) { _, group in moves(group) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 11)
        .background(Color.surface1, in: .rect(cornerRadius: 12))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.route.moves")
    }

    private var columns: some View {
        VStack(alignment: .leading, spacing: 12) {
            ForEach(Array(stride(from: 0, to: pick.groups.count, by: Self.across)), id: \.self) { start in
                HStack(alignment: .top, spacing: 22) {
                    ForEach(start..<(start + Self.across), id: \.self) { index in
                        Group {
                            if pick.groups.indices.contains(index) { moves(pick.groups[index]) } else { Color.clear.frame(height: 0) }
                        }
                        .frame(minWidth: column, idealWidth: column, maxWidth: .infinity, alignment: .topLeading)
                    }
                }
            }
        }
    }

    private func moves(_ group: SDUIStepGroup) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(group.title).font(.subheadline.weight(.semibold)).foregroundStyle(Color.text).accessibilityAddTraits(.isHeader)
            if let note = group.note { PlanLine(note) }
            ForEach(Array(group.steps.enumerated()), id: \.offset) { _, ref in
                let step = ref.id.flatMap { refs[$0] }
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(step?.marks.no.map(String.init) ?? "")
                        .monospacedDigit()
                        .foregroundStyle(Color.captionInk)
                        .frame(minWidth: number, alignment: .trailing)
                    Text(name(ref, step))
                        .foregroundStyle(Color.text)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .font(.subheadline)
                .accessibilityElement(children: .combine)
            }
        }
    }

    private func name(_ ref: SDUIStepRef, _ step: SDUIRouteStep?) -> String {
        let label = ref.label ?? step?.label ?? ""
        return [(step?.marks.decides == nil ? "" : "◇ ") + label, ref.note].compactMap(\.self).joined(separator: SDUIItem.separator)
    }
}
