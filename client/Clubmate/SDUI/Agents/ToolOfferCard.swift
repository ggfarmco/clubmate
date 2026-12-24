import SwiftUI

import ClubmateKit

@MainActor
enum ToolOffer {
    static let returnKey = "↩"
    static let fromPromptKeys = "⎋ ↩"

    static func take(_ node: SDUINode, store: WorkspaceUIStore, panes: PaneFocus?) {
        guard node.string("button") != nil, let session = node.string("session"), let offer = node.string("offer") else { return }
        let browser = node.bool("browser") == true
        Task {
            if let note = await store.takeOffer(session: session, offer: offer, browser: browser) { panes?.flash(note) }
        }
    }

    static func timeLeft(until: Date, now: Date) -> String {
        let seconds = max(Int(until.timeIntervalSince(now).rounded()), 0)
        return String(format: "%d:%02d left", seconds / 60, seconds % 60)
    }
}

struct ToolOfferCard: View {
    let node: SDUINode

    @Environment(\.theme) private var theme
    @Environment(\.agentsFocus) private var agentsFocus
    @Environment(\.paneFocus) private var panes
    @Environment(\.offerFromPrompt) private var fromPrompt

    private var state: String { node.string("state") ?? "" }
    private var warns: Bool { node.string("tone") == "warning" || state == "taken" }
    private var sets: Bool { node.string("code") != nil }
    private var symbol: String { SymbolName.resolve(node.string("icon") ?? "arrow.right.circle") }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            if let header = node.string("header"), state == "offered" || state == "taken" {
                Label(header, systemImage: warns ? "exclamationmark.circle" : "arrow.right.circle")
                    .labelStyle(OfferHeaderStyle(spacing: theme.spacing.s))
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            }
            if state == "used" {
                record
            } else {
                card
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.bottom, theme.spacing.s)
    }

    private var record: some View {
        let text = node.string("text") ?? ""
        return HStack(spacing: theme.spacing.m) {
            Image(systemName: symbol)
                .frame(width: theme.indent)
            Text(text)
                .lineLimit(1)
                .truncationMode(.label)
                .help(text)
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
        .padding(.horizontal, theme.gutter)
        .testNode(node.id ?? "", role: "text", label: text)
    }

    private var card: some View {
        let gone = state == "gone"
        let text = node.string("text") ?? ""
        let shape = RoundedRectangle(cornerRadius: theme.radius.m)
        return HStack(spacing: theme.spacing.l) {
            Image(systemName: symbol)
                .foregroundStyle(warns ? theme.warningInk : gone ? theme.faint : theme.muted)
                .frame(width: theme.indent)
            VStack(alignment: .leading, spacing: 2) {
                Text(text)
                    .font(theme.ui)
                    .foregroundStyle(gone ? theme.muted : theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.label)
                    .help(text)
                if let code = node.string("code") {
                    Text(code)
                        .font(theme.ui)
                        .foregroundStyle(gone ? theme.muted : theme.text2)
                        .fixedSize(horizontal: false, vertical: true)
                }
                detail
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .lineLimit(sets ? nil : 1)
                    .truncationMode(.label)
                    .fixedSize(horizontal: false, vertical: sets)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .testNode(node.id ?? "", role: "text", label: text)
            if let button = node.string("button") {
                action(button)
                    .fixedSize()
            } else if let word = node.string("word") {
                Text(word)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.warningInk)
                    .fixedSize()
            }
        }
        .padding(.horizontal, theme.gutter)
        .padding(.vertical, theme.spacing.m)
        .background(shape.fill(warns ? theme.toneBg(theme.warningInk) : gone ? .clear : theme.surface2))
        .overlay(shape.strokeBorder(warns ? theme.toneBorder(theme.warningInk) : theme.border, style: StrokeStyle(lineWidth: 1, dash: gone ? [4, 3] : [])))
    }

    @ViewBuilder private var detail: some View {
        let text = node.string("detail") ?? ""
        if let until = node.string("until").flatMap({ try? Date($0, strategy: .iso8601) }) {
            TimelineView(.periodic(from: .now, by: 1)) { context in
                Text("\(text) · \(ToolOffer.timeLeft(until: until, now: context.date))")
            }
        } else if let lead = node.string("lead") {
            Text("\(Text(lead).foregroundStyle(theme.warningInk)) \(text)")
        } else if !text.isEmpty {
            Text(text)
                .help(text)
        }
    }

    private func action(_ label: String) -> some View {
        let barred = node.id != nil && TranscriptBar.shared.block == node.id
        let keys = barred ? ToolOffer.returnKey : fromPrompt != nil && fromPrompt == node.id ? ToolOffer.fromPromptKeys : nil
        return CardButton(label: label, shortcut: keys, tone: barred ? .primary : .plain) {
            guard let agentsFocus else { return }
            ToolOffer.take(node, store: agentsFocus.store, panes: panes)
        }
        .testNode("\(node.id ?? "")/take", role: "button", label: label)
    }
}

extension EnvironmentValues {
    @Entry var offerFromPrompt: String?
}

private struct OfferHeaderStyle: LabelStyle {
    let spacing: CGFloat

    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: spacing) {
            configuration.icon
            configuration.title
        }
    }
}

struct OfferRowMark: View {
    let row: String
    let help: String

    @Environment(\.theme) private var theme

    var body: some View {
        Image(systemName: "arrow.right.circle")
            .font(.system(size: 12))
            .foregroundStyle(theme.muted)
            .fixedSize()
            .help(help)
            .accessibilityLabel(help)
            .testNode("\(row)/offer", role: "image", label: help)
    }
}
