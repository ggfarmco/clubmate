import SwiftUI

import ClubmateKit
import ClubmateShared

struct SessionHeaderRow: View {
    let node: SDUINode

    @State private var detailsShown = false
    @Environment(\.theme) private var theme
    @Environment(\.chatScreen) private var screen

    private struct Fold: Hashable {
        var titleWidth: CGFloat?
        var allBadges = true
        var words = true
        var below = false
        var inline: Int
        var percent = true
        var iconsOnly = false
        var under = false
    }

    static let titleMin: CGFloat = 160
    static let titleMinNarrow: CGFloat = 120
    static let titleMinColumn: CGFloat = 64

    var body: some View {
        ViewThatFits(in: .horizontal) {
            ForEach(folds, id: \.self) { fold in
                if fold.under {
                    VStack(alignment: .leading, spacing: theme.spacing.xs) {
                        row(fold)
                        statusFlow
                            // Its own width must not choose the fold.
                            .frame(idealWidth: 0, maxWidth: .infinity, alignment: .leading)
                    }
                    .padding(.vertical, theme.spacing.xs)
                } else {
                    row(fold)
                }
            }
        }
        .frame(minHeight: theme.control)
    }

    private var actions: [SDUIChild] {
        node.headerBar.filter { $0.node.bool("rest") != true }
    }

    private var forcedMore: [SDUIChild] {
        node.headerButtons.filter { $0.node.bool("overflow") == true }
    }

    private var named: Bool { !node.titleMenu.isEmpty }

    private var folds: [Fold] {
        let n = actions.count
        var out = [Fold(inline: n), Fold(titleWidth: Self.titleMin, inline: n)]
        if named {
            out.append(Fold(titleWidth: Self.titleMin, words: false, inline: n))
            out.append(Fold(titleWidth: Self.titleMin, allBadges: false, words: false, inline: n))
            out.append(Fold(titleWidth: Self.titleMin, allBadges: false, words: false, below: true, inline: n))
            out.append(Fold(titleWidth: Self.titleMinNarrow, allBadges: false, words: false, below: true, inline: n, iconsOnly: true))
            out.append(Fold(titleWidth: Self.titleMinColumn, allBadges: false, words: false, below: true, inline: n, iconsOnly: true))
            if !segments.isEmpty { out.append(Fold(titleWidth: Self.titleMinColumn, allBadges: false, words: false, inline: n, iconsOnly: true, under: true)) }
            return out
        }
        for k in stride(from: n, through: 0, by: -1) {
            out.append(Fold(titleWidth: Self.titleMin, allBadges: false, inline: k))
        }
        out.append(Fold(titleWidth: Self.titleMinNarrow, allBadges: false, inline: 0))
        out.append(Fold(titleWidth: Self.titleMinNarrow, allBadges: false, words: false, inline: 0, percent: false))
        out.append(Fold(titleWidth: Self.titleMinNarrow, allBadges: false, words: false, inline: 0, percent: false, iconsOnly: true))
        out.append(Fold(titleWidth: Self.titleMinColumn, allBadges: false, words: false, inline: 0, percent: false, iconsOnly: true))
        if !segments.isEmpty { out.append(Fold(titleWidth: Self.titleMinColumn, allBadges: false, words: false, inline: 0, percent: false, iconsOnly: true, under: true)) }
        return out
    }

    private func row(_ fold: Fold) -> some View {
        HStack(spacing: theme.spacing.m) {
            if let icon = node.string("icon") {
                Image(systemName: SymbolName.resolve(icon))
                    .foregroundStyle(theme.tone(node.headerStatusTone) ?? theme.muted)
            }
            if fold.under {
                HeaderTitleMenu(node: node) { title(fold.titleWidth) }
                    .layoutPriority(1)
            } else if fold.below, !segments.isEmpty {
                VStack(alignment: .leading, spacing: 0) {
                    HeaderTitleMenu(node: node) { title(fold.titleWidth) }
                    status.lineLimit(1)
                }
                .layoutPriority(1)
            } else {
                HeaderTitleMenu(node: node) { title(fold.titleWidth) }
                    .layoutPriority(1)
                if !segments.isEmpty { status.lineLimit(1).fixedSize() }
            }
            if let pill = node.headerPill {
                HeaderPillView(node: pill.node)
            }
            badges(all: fold.allBadges)
            Spacer(minLength: theme.spacing.m)
            trailing(fold)
        }
    }

    @ViewBuilder
    private func trailing(_ fold: Fold) -> some View {
        if let materials = node.headerMaterials {
            MaterialsButton(materials: materials, compact: !fold.words)
        }
        if let log = node.headerFullLog, hasChat { FullLogButton(node: log.node) }
        ContextRing(node: node, percent: fold.percent, shown: $detailsShown)
        let shown = Array(actions.prefix(fold.inline))
        let more = Array(actions.dropFirst(fold.inline)) + forcedMore
        if !shown.isEmpty || !more.isEmpty {
            rule
        }
        ForEach(shown) { child in
            SDUINodeView(node: named && !fold.iconsOnly ? child.node : Self.compact(child.node))
                .equatable()
                .fixedSize()
        }
        if !more.isEmpty {
            HeaderMoreMenu(id: "\(node.id ?? "header").more", actions: more.map(\.node))
        }
        ForEach(node.headerRest) { child in
            SDUINodeView(node: fold.iconsOnly && child.node.string("icon") != nil ? Self.iconOnly(child.node) : child.node)
                .equatable()
                .fixedSize()
        }
        if let corner = node.headerCorner {
            SDUINodeView(node: corner.node)
                .equatable()
                .fixedSize()
        }
    }

    private func title(_ width: CGFloat?) -> some View {
        let text = node.string("title") ?? ""
        return NameLayout(least: width) {
            Text(text)
                .font(theme.title)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.label)
        }
        .help(text)
    }

    private var statusInk: Color? {
        node.headerStatusTone.flatMap { ["warning", "danger"].contains($0) ? theme.tone($0) : nil }
    }

    /// The status under the title: each of its parts stays whole, and the rows of them need no dots.
    private var statusFlow: some View {
        let whole = segments.joined(separator: " · ")
        return FlowLayout(spacing: theme.spacing.xl, rowSpacing: theme.spacing.xs) {
            ForEach(Array(segments.enumerated()), id: \.offset) { index, segment in
                Text(segment)
                    .foregroundStyle(index == 0 ? statusInk ?? theme.text2 : theme.text2)
            }
        }
        .font(theme.uiSmall)
        .help(whole)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(whole)
        .testNode("header.status", role: "text", label: whole)
    }

    private var status: some View {
        let tone = statusInk
        return (Text(segments[0]).foregroundStyle(tone ?? theme.text2) + Text(segments.dropFirst().map { " · " + $0 }.joined()).foregroundStyle(theme.text2))
            .font(theme.uiSmall)
            .help(segments.joined(separator: " · "))
            .testNode("header.status", role: "text", label: segments.joined(separator: " · "))
    }

    private var segments: [String] {
        let segments = node.headerSegments()
        guard let said = node.string("workingSegment"), let log = node.headerFullLog, hasChat, screen?.model.status ?? .live == .live, !FullLog.shared.shows(ComposerDrafts.session(of: log.id)) else { return segments }
        return segments.filter { $0 != said }
    }

    private var hasChat: Bool { node.hasChat(in: screen) }

    @ViewBuilder
    private func badges(all: Bool) -> some View {
        let list = node.headerBadges().filter(\.waits) + node.headerBadges().filter { !$0.waits }
        let shown = all ? list : Array(list.prefix(1))
        ForEach(Array(shown.enumerated()), id: \.offset) { _, badge in
            HeaderBadge(badge: badge)
        }
        if shown.count < list.count {
            BadgeLabel(text: "+\(list.count - shown.count)", tone: nil)
                .fixedSize()
                .help(list.dropFirst(shown.count).map(\.text).joined(separator: "\n"))
        }
    }

    private var rule: some View {
        theme.border.frame(width: 1, height: theme.uiSize + 2)
    }

    static func compact(_ button: SDUINode) -> SDUINode {
        let variant = button.string("variant")
        guard button.string("icon") != nil, variant == nil || variant == "ghost" else { return button }
        return iconOnly(button)
    }

    static func iconOnly(_ button: SDUINode) -> SDUINode {
        var props = button.props
        props["iconOnly"] = .bool(true)
        return SDUINode(type: button.type, id: button.id, props: props, children: button.children)
    }
}

private struct NameLayout: Layout {
    let least: CGFloat?

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let name = subviews.first else { return .zero }
        let whole = name.sizeThatFits(.unspecified)
        guard let least else { return whole }
        let floor = min(whole.width, least)
        return CGSize(width: min(whole.width, max(proposal.width ?? floor, floor)), height: whole.height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
    }
}

private struct ContextRing: View {
    let node: SDUINode
    let percent: Bool
    @Binding var shown: Bool

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let details = node.headerDetails()
        let context = node.headerContext
        if context != nil || !details.isEmpty {
            Button { shown.toggle() } label: {
                HStack(spacing: theme.spacing.s) {
                    if let context {
                        ring(context)
                        if percent {
                            Text("\(context.fill)%")
                                .font(theme.uiSmall)
                                .foregroundStyle(theme.tone(context.tone) ?? theme.muted)
                                .monospacedDigit()
                        }
                    } else {
                        Image(systemName: "info.circle")
                            .foregroundStyle(theme.muted)
                    }
                }
                .padding(.horizontal, theme.spacing.s)
                .frame(height: theme.rowHeight)
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering || shown ? theme.hover : .clear))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .focusable(false)
            .onHover { hovering = $0 }
            .fixedSize()
            .help("Session details")
            .accessibilityLabel(facts.isEmpty ? "Session details" : facts)
            .testNode("header.details", role: "button", label: "Session details")
            .popover(isPresented: $shown, arrowEdge: .bottom) {
                SessionDetailsPopover(details: details, context: context, buttons: ["context", "times"].compactMap(popoverButton))
                    .environment(\.theme, theme)
            }
        }
    }

    private var facts: String {
        [node.string("meta") ?? "", node.headerContext.map { "\($0.fill)% context" } ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func popoverButton(_ action: String) -> SDUINode? {
        if let entry = node.titleMenu.first(where: { $0.action == action }), let session = node.id {
            return SDUINode(type: "button", id: "\(session)/\(action)/popover", props: ["label": .string(entry.label), "action": .string(action), "hint": entry.key.map { .string($0) } ?? .null, "variant": .string("secondary")])
        }
        guard let button = node.headerButtons.first(where: { $0.node.string("action") == action })?.node else { return nil }
        var props = button.props
        if let key = props.removeValue(forKey: "shortcut") {
            props["hint"] = key
        }
        props["variant"] = .string("secondary")
        return SDUINode(type: button.type, id: button.id.map { $0 + ".popover" }, props: props, children: button.children)
    }

    private func ring(_ context: SDUIHeaderContext) -> some View {
        let size = theme.uiSize
        return ZStack {
            Circle().stroke(theme.border, lineWidth: 2)
            Circle()
                .trim(from: 0, to: min(1, CGFloat(context.fill) / 100))
                .stroke(theme.tone(context.tone) ?? theme.muted, style: StrokeStyle(lineWidth: 2, lineCap: .round))
                .rotationEffect(.degrees(-90))
        }
        .frame(width: size, height: size)
    }
}

private struct SessionDetailsPopover: View {
    let details: [SDUIHeaderDetail]
    let context: SDUIHeaderContext?
    let buttons: [SDUINode]

    @Environment(\.theme) private var theme

    private static let separator = " · "
    private static let contextLabel = "Context"

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            Grid(alignment: .leading, horizontalSpacing: theme.spacing.xl, verticalSpacing: theme.spacing.m) {
                ForEach(Array(details.enumerated()), id: \.offset) { _, row in
                    GridRow {
                        Text(row.label)
                            .foregroundStyle(theme.muted)
                        value(row)
                            .textSelection(.enabled)
                    }
                    .font(theme.ui)
                }
            }
            if !buttons.isEmpty {
                HStack(spacing: theme.spacing.m) {
                    ForEach(Array(buttons.enumerated()), id: \.offset) { _, button in
                        SDUINodeView(node: button)
                            .equatable()
                            .fixedSize()
                    }
                }
            }
        }
        .padding(theme.spacing.xl)
        .frame(minWidth: 240, alignment: .leading)
        .background(theme.surface3)
    }

    @ViewBuilder
    private func value(_ row: SDUIHeaderDetail) -> some View {
        let parts = row.value.components(separatedBy: Self.separator)
        if row.label == Self.contextLabel, let context {
            HStack(spacing: theme.spacing.m) {
                Text(parts[0]).foregroundStyle(theme.foreground)
                ProgressBar(fraction: Double(context.fill) / 100, tone: theme.tone(context.tone) ?? theme.accent)
                if parts.count > 1 {
                    Text(parts.dropFirst().joined(separator: Self.separator)).foregroundStyle(theme.muted)
                }
            }
        } else if parts.count > 1 {
            Text(parts.dropLast().joined(separator: Self.separator)).foregroundStyle(theme.foreground)
                + Text(Self.separator + parts[parts.count - 1]).foregroundStyle(theme.muted)
        } else {
            Text(row.value).foregroundStyle(theme.foreground)
        }
    }
}

private struct ProgressBar: View {
    let fraction: Double
    let tone: Color

    @Environment(\.theme) private var theme

    var body: some View {
        GeometryReader { proxy in
            ZStack(alignment: .leading) {
                Capsule().fill(theme.hover)
                Capsule().fill(tone).frame(width: proxy.size.width * min(1, max(0, fraction)))
            }
        }
        .frame(width: 80, height: 4)
    }
}

private struct HeaderBadge: View {
    let badge: SDUIHeaderBadge

    @Environment(\.theme) private var theme

    var body: some View {
        if let id = badge.id, let action = badge.action {
            HeaderBadgeButton(badge: badge, id: id, action: action)
        } else {
            BadgeLabel(text: badge.text, tone: theme.tone(badge.tone), outline: badge.outline, icon: badge.icon)
                .fixedSize()
                .help(badge.help ?? "")
        }
    }
}
