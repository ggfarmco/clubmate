import SwiftUI

import ClubmateKit
import ClubmateShared

struct ReposCardView: View {
    let node: SDUINode

    @State private var width: CGFloat = 0
    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.keysFocused) private var focused
    @Environment(\.inTranscript) private var inTranscript

    private static let ordinal: CGFloat = 20
    private static let tailRows = 10
    private static let failedTint = 0.05
    private static let threeColumns: CGFloat = 520

    private var collapsed: Bool { node.bool("collapsed") == true }
    private var showsRule: Bool { width == 0 || width >= Self.threeColumns }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            head
            if !collapsed {
                columnTitles
                ForEach(node.reposRows()) { row in
                    theme.border.frame(height: 1)
                    repoRow(row)
                }
                footer
            }
        }
        .font(theme.ui)
        .frame(maxWidth: .infinity, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .agentCard()
        .padding(.horizontal, inTranscript ? 0 : theme.gutter)
    }

    private var head: some View {
        Button {
            dispatch(node, .click)
        } label: {
            ViewThatFits(in: .horizontal) {
                headRow(branch: !collapsed)
                headRow(branch: false)
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    HStack(spacing: theme.spacing.m) {
                        headIcon
                        Spacer(minLength: theme.spacing.m)
                        headChevron
                    }
                    summaryFlow
                        .font(theme.uiSmall)
                }
                .padding(.vertical, theme.spacing.m)
            }
            .padding(.horizontal, theme.gutter)
            .frame(minHeight: theme.rowHeight2)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
    }

    private func headRow(branch: Bool) -> some View {
        HStack(spacing: theme.spacing.m) {
            headIcon
            summary
                .font(theme.uiSmall)
                .lineLimit(1)
            Spacer(minLength: theme.spacing.m)
            if branch, let name = node.string("branch") {
                Text(name)
                    .font(theme.monoSmall)
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
                    .fixedSize()
                if let note = node.string("branchNote") {
                    Text(note)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.faint)
                        .fixedSize()
                }
            }
            headChevron
        }
    }

    @ViewBuilder private var headIcon: some View {
        Image(systemName: SymbolName.resolve("folder"))
            .foregroundStyle(theme.text2)
        Text(node.string("title") ?? "")
            .font(theme.strong)
            .foregroundStyle(theme.foreground)
            .fixedSize()
    }

    private var headChevron: some View {
        Image(systemName: SymbolName.resolve(collapsed ? "chevron.right" : "chevron.down"))
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
    }

    private var summary: Text {
        let segments = node.reposSummary()
        return segments.enumerated().reduce(Text("")) { text, item in
            let word = Text(item.element.text).foregroundStyle(theme.tone(item.element.tone) ?? theme.muted)
            return item.offset == 0 ? word : text + Text(" · ").foregroundStyle(theme.muted) + word
        }
    }

    /// The counts under the folder: each count stays whole, and the rows of them need no dots.
    private var summaryFlow: some View {
        FlowLayout(spacing: theme.spacing.xl, rowSpacing: theme.spacing.xs) {
            ForEach(Array(node.reposSummary().enumerated()), id: \.offset) { _, segment in
                Text(segment.text)
                    .foregroundStyle(theme.tone(segment.tone) ?? theme.muted)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var columnWeights: [CGFloat] { showsRule ? [1.1, 1, 1.6] : [1, 1.2] }

    /// Without the rule column the state keeps room for "waits for 1" on one line, and the repo name yields.
    private var stateFloor: CGFloat { showsRule ? 0 : theme.uiSize * 8.5 }

    private var columnTitles: some View {
        let titles = (node.props["columns"]?.arrayValue ?? []).compactMap(\.stringValue)
        return ReposRowLayout(lead: Self.ordinal, gap: theme.spacing.l, weights: columnWeights, lastFloor: stateFloor) {
            Color.clear.frame(height: 1)
            ForEach(Array(titles.enumerated()), id: \.offset) { index, title in
                if showsRule || index != 1 {
                    Text(title)
                        .lineLimit(1)
                }
            }
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.faint)
        .padding(.horizontal, theme.gutter)
        .padding(.bottom, theme.spacing.xs)
    }

    private func repoRow(_ row: SDUIReposRow) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            line(row)
            if row.open {
                detail(row)
            }
        }
    }

    private func line(_ row: SDUIReposRow) -> some View {
        Button {
            if row.opens { dispatch(node, .named(node.string("rowAction") ?? "", .string(row.id))) }
        } label: {
            ReposRowLayout(lead: Self.ordinal, gap: theme.spacing.l, weights: columnWeights, lastFloor: stateFloor) {
                Text(String(row.order))
                    .font(theme.count)
                    .foregroundStyle(theme.text2)
                    .frame(width: Self.ordinal - 2, height: Self.ordinal - 2)
                    .overlay(Circle().stroke(theme.borderStrong, lineWidth: 1))
                repoName(row)
                if showsRule {
                    rule(row)
                }
                state(row)
            }
            .padding(.horizontal, theme.gutter)
            .frame(minHeight: theme.header)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .rowHighlight(rowFill(row), bar: rowBar(row), text: theme.gutter)
    }

    private func rowFill(_ row: SDUIReposRow) -> Color {
        if row.tone == "danger" { return theme.dangerInk.opacity(Self.failedTint) }
        return row.cursor && focused ? theme.selected : .clear
    }

    private func rowBar(_ row: SDUIReposRow) -> Color? {
        if row.tone == "danger" { return theme.dangerInk }
        return row.cursor && focused ? theme.accent : nil
    }

    private func repoName(_ row: SDUIReposRow) -> some View {
        HStack(spacing: theme.spacing.s) {
            Image(systemName: SymbolName.resolve("folder"))
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
            Text(row.name)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.label)
        }
        .help(row.name)
    }

    private static let shortLands = ["stays on its branch": "Branch only", "pull request": "PR"]

    private func rule(_ row: SDUIReposRow) -> some View {
        let full = [row.landsBy, row.source].compactMap { $0 }.joined(separator: SDUIItem.separator)
        let short = Self.shortLands[row.landsBy] ?? row.landsBy
        return HStack(spacing: theme.spacing.s) {
            if let icon = row.landsIcon {
                Image(systemName: SymbolName.resolve(icon))
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            }
            ViewThatFits(in: .horizontal) {
                oneLineRule(row).fixedSize()
                tightRule(row.landsBy, row.source).fixedSize()
                tightRule(short, row.source).fixedSize()
                tightRule(short, row.source).wholeText()
            }
        }
        .help(full)
    }

    private func oneLineRule(_ row: SDUIReposRow) -> Text {
        let rule = Text(row.landsBy).foregroundStyle(theme.muted)
        guard let source = row.source else { return rule }
        return rule + Text(SDUIItem.separator + source).font(theme.uiSmall).foregroundStyle(theme.faint)
    }

    private func tightRule(_ rule: String, _ source: String?) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(rule)
                .foregroundStyle(theme.muted)
            if let source {
                Text(source)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.faint)
            }
        }
    }

    private func state(_ row: SDUIReposRow) -> some View {
        let ink = theme.tone(row.tone) ?? theme.text2
        return HStack(alignment: .firstTextBaseline, spacing: theme.spacing.s) {
            if let icon = row.icon {
                Image(systemName: SymbolName.resolve(icon))
                    .font(theme.uiSmall)
                    .foregroundStyle(ink)
            }
            ViewThatFits(in: .horizontal) {
                Text(row.state).fixedSize()
                Text(Self.tightState(row.state)).fixedSize()
                Text(Self.tightState(row.state)).wholeText()
            }
            .foregroundStyle(ink)
            .multilineTextAlignment(.leading)
        }
        .help(row.state)
    }

    /// The two parts of a state on two lines: "on branch" above "waits for 1".
    private static func tightState(_ state: String) -> String {
        guard let split = state.range(of: SDUIItem.separator) else { return state }
        let first = String(state[..<split.lowerBound]), rest = String(state[split.upperBound...])
        return (first == "on its branch" ? "on branch" : first) + "\n" + rest
    }

    private var detailInset: CGFloat { theme.gutter + Self.ordinal + theme.spacing.l }

    private func detail(_ row: SDUIReposRow) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            if let tail = row.tail {
                CappedScroll(rows: Self.tailRows) {
                    Text(tail)
                        .font(theme.monoSmall)
                        .foregroundStyle(theme.text2)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, theme.spacing.xl)
                        .padding(.vertical, theme.spacing.m)
                }
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.background))
            }
            if let actions = row.actions, let bar = node.identifiedChildren.first(where: { $0.id == actions }) {
                ViewThatFits(in: .horizontal) {
                    SDUINodeView(node: bar.node)
                        .equatable()
                        .environment(\.sduiGutter, false)
                    FlowLayout(spacing: theme.spacing.m) {
                        ForEach(bar.node.identifiedChildren.filter { $0.node.type != "spacer" }) { child in
                            SDUINodeView(node: child.node)
                                .environment(\.sduiGutter, false)
                        }
                    }
                }
            }
            if let note = row.note {
                Text(note)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(.leading, detailInset)
        .padding(.trailing, theme.gutter)
        .padding(.vertical, theme.spacing.m)
    }

    private var footer: some View {
        VStack(spacing: 0) {
            theme.border.frame(height: 1)
            ViewThatFits(in: .horizontal) {
                HStack(spacing: theme.spacing.m) {
                    footerText.fixedSize()
                    Spacer(minLength: 0)
                    footerEnd
                }
                VStack(alignment: .leading, spacing: theme.spacing.s) {
                    footerText.wholeText()
                    HStack(spacing: theme.spacing.m) {
                        Spacer(minLength: 0)
                        footerEnd
                    }
                }
                .padding(.vertical, theme.spacing.m)
            }
            .font(theme.uiSmall)
            .padding(.horizontal, theme.gutter)
            .frame(minHeight: theme.header)
        }
    }

    @ViewBuilder private var footerText: some View {
        if let text = node.string("footer") {
            Text(text)
                .foregroundStyle(theme.muted)
        }
    }

    @ViewBuilder private var footerEnd: some View {
        if let keys = node.string("hint") {
            Text(keys)
                .foregroundStyle(theme.faint)
                .fixedSize()
        }
        if let id = node.string("footerAction"), let bar = node.identifiedChildren.first(where: { $0.id == id }) {
            SDUINodeView(node: bar.node)
                .equatable()
                .environment(\.sduiGutter, false)
                .fixedSize()
        }
    }
}

struct ReposRowLayout: Layout {
    let lead: CGFloat
    let gap: CGFloat
    let weights: [CGFloat]
    let lastFloor: CGFloat

    private func widths(_ total: CGFloat, count: Int) -> [CGFloat] {
        let free = max(total - lead - gap * CGFloat(max(count - 1, 0)), 0)
        let sum = weights.reduce(0, +)
        var columns = weights.map { sum > 0 ? free * $0 / sum : 0 }
        if let last = columns.indices.last, last > 0, columns[last] < lastFloor {
            let taken = min(lastFloor - columns[last], columns[last - 1])
            columns[last] += taken
            columns[last - 1] -= taken
        }
        return [lead] + columns
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let ideal = subviews.reduce(0) { $0 + $1.sizeThatFits(.unspecified).width + gap }
        let total = proposal.width.flatMap { $0.isFinite ? $0 : nil } ?? ideal
        let columns = widths(total, count: subviews.count)
        let height = zip(subviews, columns).map { $0.sizeThatFits(ProposedViewSize(width: $1, height: nil)).height }.max() ?? 0
        return CGSize(width: total, height: height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX
        for (subview, width) in zip(subviews, widths(bounds.width, count: subviews.count)) {
            subview.place(at: CGPoint(x: x, y: bounds.midY), anchor: .leading, proposal: ProposedViewSize(width: width, height: nil))
            x += width + gap
        }
    }
}

struct HeaderPillView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch

    var body: some View {
        Button {
            dispatch(node, .click)
        } label: {
            ViewThatFits(in: .horizontal) {
                pill(full: true)
                pill(full: false)
            }
        }
        .buttonStyle(.plain)
        .focusable(false)
        .help(node.string("label") ?? "")
    }

    private func pill(full: Bool) -> some View {
        let detail = node.string("detail")
        return HStack(spacing: theme.spacing.s) {
            if full || detail == nil {
                if let icon = node.string("icon") {
                    Image(systemName: SymbolName.resolve(icon))
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                }
                Text(node.string("label") ?? "")
                    .foregroundStyle(theme.text2)
            }
            if full, detail != nil {
                Text("·").foregroundStyle(theme.muted)
            }
            if let detail {
                Text(detail)
                    .foregroundStyle(theme.tone(node.string("detailTone")) ?? theme.text2)
            }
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
}
