import SwiftUI

import CompanionKit

struct EventLabel: View {
    let item: SDUIItem
    let longestLead: String?
    var padding: CGFloat = 0
    var opens = false
    @Environment(\.rowFaintInk) private var faintInk

    private var hasIcon: Bool { item.icon?.isEmpty == false }

    private var under: String? {
        let line = [hasIcon ? item.lead : nil, item.detail].compactMap(\.self).filter { !$0.isEmpty }.joined(separator: SDUIItem.separator)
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
            } else if let longestLead {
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
                if let under {
                    Text(under.textGlyphs)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
                if let excerpt = item.excerpt {
                    Text(excerpt.textGlyphs)
                        .font(.footnote)
                        .foregroundStyle(item.faint ? Color.captionInk : Color.text)
                        .lineLimit(2)
                        .padding(.top, 2)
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

    static func longestLead(_ items: [SDUIItem]) -> String? {
        items.filter { $0.icon?.isEmpty != false }.compactMap(\.lead).max { $0.count < $1.count }
    }
}

private extension String {
    var textGlyphs: String { replacing("↩", with: "↩\u{FE0E}") }
}

struct RouteNode: View {
    let node: SDUINode
    @Environment(\.sduiInset) private var inset

    var body: some View {
        let steps = node.routeSteps()
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(steps.enumerated()), id: \.element.id) { index, step in
                RouteStepRow(step: step, first: index == 0, last: index == steps.count - 1)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, inset)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.route")
    }
}

private struct RouteStepRow: View {
    let step: SDUIRouteStep
    let first: Bool
    let last: Bool
    @ScaledMetric(relativeTo: .subheadline) private var line: CGFloat = 20

    private var current: Bool { [.here, .waits, .blocked].contains(step.state) }

    private var ink: Color {
        switch step.state {
        case .here, .blocked, .done: .text
        case .waits: .warningInk
        case .skipped, .ahead: .captionInk
        }
    }

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            ZStack(alignment: .top) {
                VStack(spacing: 0) {
                    (first ? Color.clear : Color.border).frame(width: 1, height: line / 2)
                    (last ? Color.clear : Color.border).frame(width: 1).frame(maxHeight: .infinity)
                }
                RouteDot(state: step.state)
                    .frame(height: line)
            }
            .frame(width: 20)
            VStack(alignment: .leading, spacing: 2) {
                Text(step.name)
                    .font(current ? .subheadline.weight(.semibold) : .subheadline)
                    .foregroundStyle(ink)
                    .frame(minHeight: line)
                if let note = step.note { under(note) }
                if let gate = step.gate { under("◇ " + gate) }
                if let back = step.back { under(back) }
            }
            .fixedSize(horizontal: false, vertical: true)
            .padding(.bottom, 12)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .fixedSize(horizontal: false, vertical: true)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(step.spoken)
    }

    private func under(_ text: String) -> some View {
        Text(text.textGlyphs)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
    }
}

private struct RouteDot: View {
    let state: SDUIRouteStep.State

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
        case .skipped:
            Circle().strokeBorder(Color.captionInk, style: StrokeStyle(lineWidth: 1.5, dash: [2, 2]))
        case .here:
            Circle().fill(Color.text).background(Circle().fill(Color.surface2).padding(-4))
        case .waits:
            Circle().fill(Color.warning)
        case .blocked:
            Circle().fill(Color.danger)
        case .ahead:
            Circle().strokeBorder(Color.faint, lineWidth: 1.5)
        }
    }
}
