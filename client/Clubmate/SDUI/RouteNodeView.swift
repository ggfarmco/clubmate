import SwiftUI

import ClubmateKit

struct RouteNodeView: View {
    let node: SDUINode

    var body: some View {
        let steps = node.routeSteps()
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(steps.enumerated()), id: \.element.id) { index, step in
                RouteStepRow(step: step, first: index == 0, last: index == steps.count - 1)
                    .testRow("\(node.id ?? "")/\(step.id)", label: step.name, selected: step.state == .here)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

private struct RouteStepRow: View {
    let step: SDUIRouteStep
    let first: Bool
    let last: Bool

    @Environment(\.theme) private var theme

    private var k: CGFloat { theme.uiSize / 12 }

    var body: some View {
        HStack(alignment: .top, spacing: theme.spacing.m) {
            rail
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                line
                    .frame(minHeight: theme.pill)
                if let gate = step.gate {
                    GateLine(text: gate, k: k)
                }
                if let back = step.back {
                    Text(back)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .padding(.bottom, step.gate == nil && step.back == nil ? 0 : theme.spacing.s)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .fixedSize(horizontal: false, vertical: true)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(step.spoken)
    }

    private var line: some View {
        let name = Text(step.name)
            .font(step.state == .here || step.state == .waits || step.state == .blocked ? theme.strong : theme.ui)
            .foregroundStyle(ink)
        let note = Text(step.note.map { SDUIItem.separator + $0 } ?? "")
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
        return Text("\(name)\(note)")
            .fixedSize(horizontal: false, vertical: true)
    }

    private var ink: Color {
        switch step.state {
        case .here, .blocked: theme.foreground
        case .waits: theme.warningInk
        case .done: theme.text2
        case .skipped, .ahead: theme.muted
        }
    }

    private var rail: some View {
        let gap = theme.pill / 2
        return ZStack(alignment: .top) {
            VStack(spacing: 0) {
                (first ? Color.clear : theme.borderStrong).frame(width: 1, height: gap)
                (last ? Color.clear : theme.borderStrong).frame(width: 1).frame(maxHeight: .infinity)
            }
            RouteDot(state: step.state, k: k)
                .frame(height: gap * 2)
        }
        .frame(width: 18 * k)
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
        case .skipped:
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
