import SwiftUI

import ClubmateKit

struct FullLogButton: View {
    let node: SDUINode

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch

    private var session: String { ComposerDrafts.session(of: node.id ?? "") }

    var body: some View {
        let shown = FullLog.shared.shows(session)
        let label = FullLog.shared.label(session)
        Button { FullLog.shared.toggle(session) } label: {
            Image(systemName: shown ? "scroll.fill" : "scroll")
                .font(theme.uiSmall)
                .foregroundStyle(shown ? theme.accentInk : theme.text2)
                .frame(width: theme.rowHeight, height: theme.rowHeight)
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(shown ? theme.pressed : hovering ? theme.hover : .clear))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .fixedSize()
        .help(KeyEntryLabel.tooltip(label, key: ShortcutOverrides.shared.label(node.string("hint"), slot: dispatch.slot)))
        .accessibilityLabel(label)
        .accessibilityAddTraits(shown ? .isSelected : [])
        .testNode("header.fullLog", role: "button", label: label)
    }
}

extension SDUINode {
    /// False for a page that shows the result of the session in place of its chat.
    @MainActor func hasChat(in screen: ChatScreen?) -> Bool {
        guard let id = id ?? headerFullLog?.id, let tree = screen?.model.tree else { return true }
        return tree.node(ComposerDrafts.session(of: id) + "/transcript") != nil
    }
}

/// The line under the last message while the agent works. The plugin sends the words, and the clock of this Mac counts the time.
struct WorkingLine: View {
    let node: SDUINode

    @Environment(\.theme) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var since: Date? {
        node.string("since").flatMap { try? Date($0, strategy: .iso8601) }.map { min($0, .now) }
    }

    var body: some View {
        let words = ["text", "short"].compactMap { node.string($0) }.filter { !$0.isEmpty }
        HStack(spacing: theme.spacing.m) {
            if reduceMotion {
                Image(systemName: "progress.indicator").foregroundStyle(theme.text2)
            } else {
                ProgressView().controlSize(.mini)
            }
            ViewThatFits(in: .horizontal) {
                ForEach(words, id: \.self) { line($0) }
                line(nil)
            }
        }
        .font(theme.uiSmall.monospacedDigit())
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
        .testNode(node.id ?? "working", role: "working", label: words.first ?? "")
    }

    private func line(_ words: String?) -> some View {
        var text = Text("Working").fontWeight(.medium).foregroundStyle(theme.text2)
        if let since { text = text + Text(" · ").foregroundStyle(theme.muted) + Text(since, style: .timer).foregroundStyle(theme.muted) }
        if let words { text = text + Text(" · " + words).foregroundStyle(theme.muted) }
        return text.lineLimit(1).fixedSize()
    }
}
