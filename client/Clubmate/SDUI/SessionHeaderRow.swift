import SwiftUI

import ClubmateKit

struct SessionHeaderRow: View {
    let node: SDUINode

    @State private var detailsShown = false
    @Environment(\.theme) private var theme
    @Environment(\.sduiHeaderPlace) private var place
    @Environment(\.sduiHeaderExtra) private var extra

    private struct Fold: Hashable {
        var titleWidth: CGFloat?
        var allBadges = true
        var badges = true
        var inline: Int
        var percent = true
        var compactStop = false
    }

    static let titleMin: CGFloat = 160
    static let titleMinNarrow: CGFloat = 120
    static let titleMinTag: CGFloat = 56
    static let titleMaxTag: CGFloat = 240

    var body: some View {
        switch place {
        case .resting(let keyed):
            resting(keyed: keyed)
        case .tag:
            ViewThatFits(in: .horizontal) {
                ForEach(tagFolds, id: \.self) { tag($0) }
            }
            .frame(height: theme.control)
        case .inline, .hoisted:
            ViewThatFits(in: .horizontal) {
                ForEach(folds, id: \.self) { row($0) }
            }
            .frame(height: theme.control)
        }
    }

    private var actions: [SDUIChild] { node.headerBar }

    private func resting(keyed: Bool) -> some View {
        HStack(spacing: 5) {
            if let context = node.headerContext {
                MiniRing(context: context)
                if keyed {
                    Text("\(context.fill)%")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.tone(context.tone) ?? theme.muted)
                        .monospacedDigit()
                        .fixedSize()
                }
            }
            ForEach(Array(node.headerBadges().filter(\.waits).enumerated()), id: \.offset) { _, badge in
                HeaderBadge(badge: badge)
            }
            rest
        }
        .frame(height: NameTag.restHeight)
    }

    private var rest: some View {
        ForEach(node.headerRest) { child in
            SDUINodeView(node: child.node)
                .equatable()
                .fixedSize()
        }
        .environment(\.tagButtonHeight, place == .tag ? 20 : 18)
    }

    private var tagActions: [SDUIChild] {
        actions.filter { $0.node.bool("rest") != true }
    }

    private var tagFolds: [Fold] {
        let n = tagActions.count
        var out = [Fold(titleWidth: Self.titleMaxTag, inline: n)]
        for k in stride(from: n, through: 0, by: -1) {
            out.append(Fold(titleWidth: Self.titleMinNarrow, allBadges: false, inline: k))
        }
        out.append(Fold(titleWidth: Self.titleMinTag, allBadges: false, inline: 0, percent: false, compactStop: true))
        out.append(Fold(titleWidth: Self.titleMinTag, badges: false, inline: 0, percent: false, compactStop: true))
        return out
    }

    private func tag(_ fold: Fold) -> some View {
        HStack(spacing: 6) {
            HeaderTagTitle(node: node, width: fold.titleWidth ?? Self.titleMaxTag)
            if let pill = node.headerPill {
                HeaderPillView(node: pill.node)
            }
            if fold.badges { badges(all: fold.allBadges) }
            strip
            ContextRing(node: node, percent: fold.percent, shown: $detailsShown)
            let shown = Array(tagActions.prefix(fold.inline))
            let more = Array(tagActions.dropFirst(fold.inline)) + forcedMore
            let docs = node.headerDocs.flatMap { $0.items.isEmpty ? nil : $0 }
            if node.headerStop != nil || docs != nil || !shown.isEmpty || !more.isEmpty || extra != nil || node.headerCorner != nil {
                rule
            }
            HStack(spacing: 2) {
                if let stop = node.headerStop {
                    SDUINodeView(node: fold.compactStop ? Self.iconOnly(stop.node) : stop.node)
                        .equatable()
                        .fixedSize()
                }
                if let docs { LaterDocsChip(docs: docs) }
                ForEach(shown) { child in
                    SDUINodeView(node: Self.compact(child.node))
                        .equatable()
                        .fixedSize()
                }
                if !more.isEmpty {
                    HeaderMoreMenu(id: "\(node.id ?? "header").more", actions: more.map(\.node))
                }
                if let extra { TagButton(extra: extra) }
                if let corner = node.headerCorner {
                    SDUINodeView(node: corner.node)
                        .equatable()
                        .fixedSize()
                }
                rest
            }
        }
    }

    private var forcedMore: [SDUIChild] {
        node.headerButtons.filter { $0.node.bool("overflow") == true }
    }

    private var folds: [Fold] {
        let n = actions.count
        var out = [Fold(inline: n), Fold(titleWidth: Self.titleMin, inline: n)]
        for k in stride(from: n, through: 0, by: -1) {
            out.append(Fold(titleWidth: Self.titleMin, allBadges: false, inline: k))
        }
        out.append(Fold(titleWidth: Self.titleMinNarrow, allBadges: false, inline: 0))
        out.append(Fold(titleWidth: Self.titleMinNarrow, allBadges: false, inline: 0, percent: false))
        out.append(Fold(titleWidth: Self.titleMinNarrow, allBadges: false, inline: 0, percent: false, compactStop: true))
        return out
    }

    private func row(_ fold: Fold) -> some View {
        HStack(spacing: theme.spacing.m) {
            if let icon = node.string("icon") {
                Image(systemName: SymbolName.resolve(icon))
                    .foregroundStyle(theme.tone(node.headerStatusTone) ?? theme.muted)
            }
            title(fold.titleWidth)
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
        strip
        if let docs = node.headerDocs, !docs.items.isEmpty {
            LaterDocsChip(docs: docs)
        }
        ContextRing(node: node, percent: fold.percent, shown: $detailsShown)
        let shown = Array(actions.prefix(fold.inline))
        let more = Array(actions.dropFirst(fold.inline)) + forcedMore
        if !shown.isEmpty || !more.isEmpty {
            rule
        }
        ForEach(shown) { child in
            SDUINodeView(node: Self.compact(child.node))
                .equatable()
                .fixedSize()
        }
        if !more.isEmpty {
            HeaderMoreMenu(id: "\(node.id ?? "header").more", actions: more.map(\.node))
        }
        if let stop = node.headerStop {
            rule
            SDUINodeView(node: fold.compactStop ? Self.iconOnly(stop.node) : stop.node)
                .equatable()
                .fixedSize()
        }
        if let corner = node.headerCorner {
            SDUINodeView(node: corner.node)
                .equatable()
                .fixedSize()
        }
    }

    @ViewBuilder
    private var strip: some View {
        if let strip = node.headerStrip {
            SDUINodeView(node: strip.node)
                .equatable()
                .fixedSize()
        }
    }

    @ViewBuilder
    private func title(_ width: CGFloat?) -> some View {
        let text = node.string("title") ?? ""
        let segments = self.segments
        let help = segments.isEmpty ? text : ([text] + segments).joined(separator: " · ")
        if let width {
            ViewThatFits(in: .horizontal) {
                ForEach(Array(stride(from: segments.count, to: 1, by: -1)), id: \.self) { shown in
                    titleText(text, segments: segments.prefix(shown)).fixedSize()
                }
                titleText(text, segments: segments.prefix(1))
                    .truncationMode(segments.isEmpty ? .label : .tail)
            }
            .help(help)
            .frame(minWidth: width, idealWidth: width, maxWidth: .infinity, alignment: .leading)
            .layoutPriority(1)
        } else {
            titleText(text, segments: segments[...])
                .fixedSize()
                .help(help)
        }
    }

    private var segments: [String] {
        node.props["segments"]?.arrayValue?.compactMap(\.stringValue) ?? []
    }

    private func titleText(_ text: String, segments: ArraySlice<String>) -> some View {
        (Text(text).font(theme.title).foregroundStyle(theme.foreground)
            + (segments.isEmpty ? Text("") : Text("  " + segments.joined(separator: " · ")).font(theme.uiSmall).foregroundStyle(theme.text2)))
            .lineLimit(1)
    }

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

private struct HeaderTagTitle: View {
    let node: SDUINode
    let width: CGFloat

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch

    var body: some View {
        let sessions = node.headerSessions()
        if let action = node.string("sessionsAction"), !sessions.isEmpty {
            Menu {
                ForEach(sessions) { session in
                    Button { send(action, .string(session.id)) } label: {
                        Label(session.label, systemImage: SymbolName.resolve(session.icon ?? ""))
                    }
                }
                if let new = node.string("sessionsNew") {
                    Divider()
                    Button("New session") { send(new, .null) }
                }
            } label: {
                HStack(spacing: theme.spacing.s) {
                    text
                    Image(systemName: SymbolName.resolve("chevron.down"))
                        .font(theme.glyph)
                        .foregroundStyle(theme.muted)
                }
                .padding(.horizontal, theme.spacing.s)
                .frame(height: 20)
                .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(hovering ? theme.hover : .clear))
                .contentShape(Rectangle())
            }
            .menuStyle(.button)
            .buttonStyle(.plain)
            .menuIndicator(.hidden)
            .fixedSize()
            .focusable(false)
            .onHover { hovering = $0 }
            .testMenu("tag.sessions", sessions.map { LayoutMenuItem(title: $0.label) } + (node.string("sessionsNew") == nil ? [] : [LayoutMenuItem(title: "New session")]))
        } else {
            text
        }
    }

    private var text: some View {
        Text(node.string("title") ?? "")
            .font(theme.uiSmall)
            .fontWeight(.semibold)
            .foregroundStyle(theme.foreground)
            .lineLimit(1)
            .truncationMode(.tail)
            .frame(maxWidth: width, alignment: .leading)
            .fixedSize(horizontal: true, vertical: false)
    }

    private func send(_ action: String, _ value: JSONValue) {
        dispatch(SDUINode(type: "header", id: node.id, props: ["action": .string(action)]), .named(action, value))
    }
}

private struct LaterDocsChip: View {
    let docs: SDUIHeaderDocs

    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch

    var body: some View {
        Menu {
            ForEach(Array(docs.items.enumerated()), id: \.offset) { _, item in
                Button(item.label) { open(item) }
                    .help(item.help ?? item.label)
            }
        } label: {
            HStack(spacing: theme.spacing.s) {
                Text("▤").foregroundStyle(theme.muted)
                Text(docs.label).foregroundStyle(theme.text2)
                Image(systemName: SymbolName.resolve("chevron.down"))
                    .foregroundStyle(theme.muted)
            }
            .font(theme.uiSmall)
            .lineLimit(1)
            .fixedSize()
            .padding(.horizontal, theme.spacing.m)
            .frame(height: theme.rowHeight)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.surface1))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.m).stroke(theme.borderStrong, lineWidth: 1))
        }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .fixedSize()
        .focusable(false)
        .help(([docs.help].compactMap { $0 } + docs.items.map { $0.help ?? $0.label }).joined(separator: "\n"))
        .accessibilityLabel(docs.help ?? docs.label)
        .testMenu(docs.id, docs.items.map { LayoutMenuItem(title: $0.label) })
    }

    private func open(_ item: SDUIHeaderDocs.Item) {
        dispatch(SDUINode(type: "button", id: docs.id, props: ["action": .string(docs.action)]), .named(docs.action, .string(item.value)))
    }
}

private struct ContextRing: View {
    let node: SDUINode
    let percent: Bool
    @Binding var shown: Bool

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.tagHold) private var tagHold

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
            .accessibilityLabel(node.string("meta") ?? "Session details")
            .testNode("header.details", role: "button", label: "Session details")
            .onChange(of: shown) { _, now in tagHold?(now) }
            .popover(isPresented: $shown, arrowEdge: .bottom) {
                SessionDetailsPopover(details: details, context: context, contextButton: contextButton)
                    .environment(\.theme, theme)
            }
        }
    }

    private var contextButton: SDUINode? {
        guard let button = node.headerButtons.first(where: { $0.node.string("action") == "context" })?.node else { return nil }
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
    let contextButton: SDUINode?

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
            if let contextButton {
                theme.border.frame(height: 1)
                HStack(spacing: theme.spacing.m) {
                    SDUINodeView(node: contextButton)
                        .equatable()
                        .fixedSize()
                    Spacer(minLength: theme.spacing.xl)
                    Text("read-only")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.faint)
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
