import SwiftUI

import ClubmateKit

struct ToolActionsView: View {
    let cards: [SDUIChild]

    @Environment(\.theme) private var theme

    var body: some View {
        let summary = ToolActionsSummary(cards.map(\.node))
        let ids = cards.map(\.id)
        let expanded = ToolExpansion.shared.state.isExpanded(group: ids)
        let toggle = Button { ToolExpansion.shared.toggle(group: ids) } label: {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                Chevron(expanded: expanded)
                Text(summary.text.replacing(#/([0-9]) /#) { "\($0.1)\u{00A0}" })
                    .multilineTextAlignment(.leading)
                    .wholeText()
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(summary.text)
        .accessibilityValue(expanded ? "Expanded" : "Collapsed")
        let failed = summary.failed > 0 ? Label("\(summary.failed) failed", systemImage: "xmark.circle.fill").foregroundStyle(theme.dangerInk).fixedSize() : nil
        ViewThatFits(in: .horizontal) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.s) {
                toggle.fixedSize()
                failed
                running(summary, expanded: expanded)
                    .fixedSize()
            }
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.s) {
                    toggle
                    failed
                }
                if summary.running != nil {
                    HStack(spacing: theme.spacing.s) {
                        running(summary, expanded: expanded)
                    }
                }
            }
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder
    private func running(_ summary: ToolActionsSummary, expanded: Bool) -> some View {
        if let running = summary.running {
            ProgressView().controlSize(.mini)
            if !expanded {
                Text("running: \(running)")
                    .lineLimit(1)
                    .truncationMode(.label)
            }
        }
    }
}

struct ToolActionLine: View, Equatable {
    let id: String
    let node: SDUINode
    let expanded: Bool

    nonisolated static func == (lhs: ToolActionLine, rhs: ToolActionLine) -> Bool {
        lhs.id == rhs.id && lhs.expanded == rhs.expanded && lhs.node == rhs.node
    }

    @Environment(\.theme) private var theme

    var body: some View {
        let toolBody = node.toolBody()
        let actions = node.cardActions()
        let truncated = node.bool("truncated") == true
        let expandable = toolBody != nil || truncated || !actions.isEmpty
        let title = ToolLineTitle(node)
        let fullTitle = node.string("title") ?? ""
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            Group {
                if node.toolStatusWord == nil {
                    HStack(spacing: theme.spacing.m) {
                        head(expandable: expandable, title: title, fullTitle: fullTitle, changes: toolBody?.changes)
                        Spacer(minLength: theme.gutter)
                        if ToolStatusSlot.words(node) { status }
                    }
                } else {
                    TrailingOrBelow(indent: theme.indent * 3, head: { head(expandable: expandable, title: title, fullTitle: fullTitle, changes: toolBody?.changes) }, tail: { status })
                }
            }
            .help(title.help ?? fullTitle)
            if expanded, expandable {
                VStack(alignment: .leading, spacing: 0) {
                    if let toolBody {
                        if toolBody.format == .diff {
                            DiffCardBody(node: node, toolBody: toolBody)
                        } else {
                            ToolBodyView(toolBody: toolBody).equatable()
                        }
                    }
                    if truncated {
                        TruncatedNote()
                    }
                    ToolSlotLines(node: node)
                    let below = ToolCardButtons.below(node, body: toolBody)
                    if !below.isEmpty {
                        if toolBody != nil || truncated { theme.border.frame(height: 1) }
                        HStack(spacing: theme.spacing.m) {
                            ToolCardButtons(node: node, actions: below)
                            Spacer(minLength: 0)
                        }
                        .padding(.horizontal, theme.gutter + theme.spacing.s)
                        .padding(.vertical, theme.spacing.m)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .agentCard()
            }
        }
        .font(theme.ui)
        .frame(maxWidth: .infinity, alignment: .leading)
        .testNode(id, role: "toolLine", label: fullTitle)
    }

    @ViewBuilder
    private func head(expandable: Bool, title: ToolLineTitle, fullTitle: String, changes: (added: Int, removed: Int)?) -> some View {
        if expandable {
            Button { ToolExpansion.shared.toggle(card: id) } label: {
                HStack(spacing: theme.spacing.m) {
                    Chevron(expanded: expanded)
                    ToolStatusSlot(node: node)
                    kindIcon
                    if !expanded { heading(title.text, changes: changes) }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(fullTitle)
            .accessibilityValue(node.toolStatus.rawValue.replacingOccurrences(of: "_", with: " ") + ", " + (expanded ? "Expanded" : "Collapsed"))
            if expanded {
                heading(fullTitle, changes: changes)
                    .textSelection(.enabled)
            }
        } else {
            HStack(spacing: theme.spacing.m) {
                Chevron(expanded: false).hidden()
                ToolStatusSlot(node: node)
                kindIcon
                heading(title.text, changes: nil)
            }
        }
    }

    private var status: some View {
        ToolStatusView(status: node.toolStatus, word: node.toolStatusWord, icon: node.toolStatusIcon)
    }

    private var kindIcon: some View {
        Image(systemName: node.toolKind.symbol)
            .foregroundStyle(theme.muted)
            .frame(width: (theme.indent + theme.spacing.s) * theme.uiSize / Theme.baseSize)
            .accessibilityHidden(true)
    }

    private func heading(_ text: String, changes: (added: Int, removed: Int)?) -> some View {
        HStack(spacing: theme.spacing.s) {
            Text(text)
                .foregroundStyle(node.toolStatus == .cancelled ? theme.muted : theme.foreground)
                .lineLimit(expanded ? 3 : 1)
                .truncationMode(.label)
            if let changes {
                Text("+\(changes.added)").foregroundStyle(theme.successInk)
                Text("−\(changes.removed)").foregroundStyle(theme.dangerInk)
            }
        }
    }
}

private struct Chevron: View {
    let expanded: Bool

    @Environment(\.theme) private var theme

    var body: some View {
        DisclosureChevron(expanded: expanded)
            .foregroundStyle(theme.muted)
    }
}
