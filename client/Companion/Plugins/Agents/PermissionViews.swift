import SwiftUI

import CompanionKit

struct DockCard<Content: View>: View {
    var neutral = false
    var top: CGFloat = 16
    @ViewBuilder let content: Content

    var body: some View {
        content
            .padding(.horizontal, neutral ? 0 : 16)
            .padding(.bottom, neutral ? 0 : 16)
            .padding(.top, neutral ? 0 : top)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background {
                RoundedRectangle(cornerRadius: 20)
                    .fill(Color.surface1)
                    .overlay(RoundedRectangle(cornerRadius: 20).fill(Color.warning.opacity(neutral ? 0 : 0.10)))
            }
            .overlay(RoundedRectangle(cornerRadius: 20).strokeBorder(neutral ? .clear : Color.warning.opacity(0.55), lineWidth: 1))
    }
}

struct DockBadge: View {
    let symbol: String
    var square = false

    var body: some View {
        Image(systemName: symbol)
            .font(.footnote.weight(.bold))
            .foregroundStyle(Color.onAccent)
            .frame(width: 28, height: 28)
            .background(Color.warning, in: square ? AnyShape(.rect(cornerRadius: 7)) : AnyShape(.circle))
    }
}

struct PermissionCard: View {
    let request: PermissionRequest
    let more: Int
    let agentName: String
    let place: String
    let blocked: String?
    var askAlways: AlwaysAsk?
    let choose: @MainActor (String) async throws -> Void
    @State private var chosen: String?
    @State private var failure: String?
    @State private var pendingAlways: AlwaysConfirm?
    @State private var showingAll = false
    @State private var armed = false
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        DockCard {
            VStack(alignment: .leading, spacing: 12) {
                if navigation.layout == .compact || subject.contains("\n") {
                    stackedHeader
                } else {
                    ViewThatFits(in: .horizontal) {
                        inlineHeader
                        stackedHeader
                    }
                }
                ForEach(Array(request.toolCall.diffs.prefix(1).enumerated()), id: \.offset) { _, diff in
                    DiffView(diff: diff, limit: PermissionRequest.dockDiffLines)
                }
                if let hidden = request.hiddenInDock {
                    ShowHiddenButton(hidden: hidden) { showingAll = true }
                }
                if let caption = caption {
                    Text(caption)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(2)
                }
                Group {
                    if navigation.layout == .compact {
                        stackedButtons
                    } else {
                        ViewThatFits(in: .horizontal) {
                            buttonRow
                            stackedButtons
                        }
                    }
                }
                .disabled(!answerable)
                .opacity(enabled ? 1 : 0.5)
                if let note = request.card?.note {
                    ViewThatFits(in: .vertical) {
                        PermissionNote(text: note)
                        Color.clear.frame(height: 0)
                    }
                }
                if let failure {
                    Label(failure, systemImage: "exclamationmark.triangle.fill")
                        .font(.footnote)
                        .foregroundStyle(Color.danger)
                }
            }
        }
        .task {
            try? await Task.sleep(for: .milliseconds(600))
            armed = true
        }
        .onChange(of: askAlways) { _, ask in
            if let ask, answerable { pendingAlways = request.alwaysConfirm(ask.option) }
        }
        .sheet(isPresented: $showingAll) {
            WholeRequestSheet(title: request.card?.title ?? request.question, command: subject, diffs: request.toolCall.diffs)
        }
        .sheet(item: $pendingAlways) { option in
            AlwaysAllowSheet(request: request, option: option, agentName: agentName, place: place) {
                pendingAlways = nil
                pick(option.optionID)
            }
        }
    }

    private var enabled: Bool {
        blocked == nil
    }

    private var answerable: Bool {
        enabled && armed && chosen == nil
    }

    private var title: some View {
        Text(request.card?.title ?? request.question)
            .font(.title3.weight(.semibold))
            .textSelection(.enabled)
    }

    private var stackedHeader: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 12) {
                DockBadge(symbol: "hand.raised.fill")
                title
                    .lineLimit(2)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 0)
                menuButton
            }
            CodeBlock(text: CardCommand(subject).shown, wraps: true)
        }
        .layoutPriority(1)
    }

    private var inlineHeader: some View {
        HStack(spacing: 12) {
            DockBadge(symbol: "hand.raised.fill")
            title
                .lineLimit(1)
                .fixedSize()
            Text(subject)
                .font(.mono(.callout))
                .lineLimit(1)
                .fixedSize()
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.ground, in: .rect(cornerRadius: 16))
            menuButton
        }
    }

    @ViewBuilder
    private var menuButton: some View {
        if !menu.isEmpty {
            Menu {
                ForEach(menu, id: \.id) { option in
                    Button(option.label, systemImage: option.kind.rejects ? "hand.raised.slash" : "checkmark", role: option.kind.rejects ? .destructive : nil) { pick(option.id) }
                }
            } label: {
                Image(systemName: "ellipsis")
                    .font(.body.weight(.semibold))
                    .foregroundStyle(Color.captionInk)
                    .frame(width: 44, height: 44)
                    .contentShape(.rect)
            }
            .tint(Color.captionInk)
            .accessibilityLabel("More Answers")
            .disabled(!answerable)
        }
    }

    private var stackedButtons: some View {
        VStack(spacing: 10) {
            if let first = buttons.first {
                Button { tap(first) } label: {
                    Text(first.label)
                        .font(.headline)
                        .frame(maxWidth: .infinity, minHeight: 50)
                        .foregroundStyle(Color.onAccent)
                        .background(Color.accentColor, in: .capsule)
                        .contentShape(.capsule)
                }
                .buttonStyle(.plain)
            }
            HStack(spacing: 10) {
                ForEach(buttons.dropFirst(), id: \.id) { option in
                    PlainCapsule(title: option.label, tint: option.kind.rejects ? Color.danger : .primary) { tap(option) }
                }
            }
        }
    }

    private var buttonRow: some View {
        let rejectAt = buttons.indices.dropFirst().first { buttons[$0].kind.rejects }
        return HStack(spacing: 10) {
            ForEach(Array(buttons.enumerated()), id: \.element.id) { index, option in
                if index == rejectAt {
                    Spacer(minLength: 0)
                }
                Button { tap(option) } label: {
                    Text(option.label)
                        .font(.headline)
                        .lineLimit(1)
                        .padding(.horizontal, 22)
                        .frame(minHeight: index == 0 ? 50 : 44)
                        .foregroundStyle(index == 0 ? Color.onAccent : option.kind.rejects ? Color.danger : .primary)
                        .background(index == 0 ? Color.accentColor : Color.surface2, in: .capsule)
                        .contentShape(.capsule)
                }
                .buttonStyle(.plain)
                .fixedSize()
            }
        }
    }

    private var subject: String {
        request.card?.command ?? request.subject
    }

    private var buttons: [PermissionCardContent.Option] {
        request.card?.buttons ?? request.fallbackButtons
    }

    private var menu: [PermissionCardContent.Option] {
        request.card?.menu ?? request.fallbackMenu
    }

    private func tap(_ option: PermissionCardContent.Option) {
        if option.kind == .allowAlways { pendingAlways = request.alwaysConfirm(option.id) } else { pick(option.id) }
    }

    private var caption: String? {
        if let blocked { return blocked }
        let said = request.card.map(\.caption) ?? (request.toolCall.intent ?? (request.toolCall.displayTitle != request.subject ? request.toolCall.displayTitle : nil)).map { "\(agentName) says: \($0)" }
        let intent = said
        let rest = more > 0 ? (more == 1 ? "1 more request waiting" : "\(more) more requests waiting") : nil
        let parts = [intent, rest].compactMap { $0 }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    private func pick(_ option: String) {
        chosen = option
        failure = nil
        Task {
            do {
                try await choose(option)
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
                chosen = nil
            }
        }
    }
}

struct PlainCapsule: View {
    let title: String
    let tint: Color
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title)
                .font(.headline)
                .lineLimit(1)
                .minimumScaleFactor(0.8)
                .frame(maxWidth: .infinity, minHeight: 44)
                .foregroundStyle(tint)
                .background(Color.surface2, in: .capsule)
                .contentShape(.capsule)
        }
        .buttonStyle(.plain)
    }
}

struct ChoiceRow: View {
    let title: String
    var detail: String?
    let symbol: String?
    let selected: Bool
    var muted = false
    var aside: AsideState?

    static func symbol(multi: Bool, selected: Bool) -> String {
        guard selected else { return "circle" }
        return multi ? "checkmark.circle.fill" : "circle.inset.filled"
    }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            if let symbol {
                Image(systemName: symbol)
                    .foregroundStyle(symbol == "circle" ? Color.captionInk : Color.accentColor)
            }
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(title)
                        .font(.headline)
                        .foregroundStyle(muted ? Color.captionInk : Color.primary)
                    if let aside {
                        AsideGlyph(state: aside)
                    }
                }
                if let detail, !detail.isEmpty {
                    Text(detail)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 16)
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .padding(.vertical, 4)
        .background(selected ? Color.selectedRow : .clear, in: .rect(cornerRadius: 14))
        .background(Color.surface2, in: .rect(cornerRadius: 14))
        .contentShape(.rect)
    }
}

struct AlwaysAllowSheet: View {
    let request: PermissionRequest
    let option: AlwaysConfirm
    let agentName: String
    let place: String
    let confirm: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var height: CGFloat = 360

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(option.title ?? request.alwaysTitle)
                .font(.title3.weight(.semibold))
            Text(scope)
                .font(.subheadline)
                .foregroundStyle(Color.captionInk)
                .fixedSize(horizontal: false, vertical: true)
            if option.text != nil {
                EmptyView()
            } else if !option.guessed, let rule = option.rule {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Rule it stores")
                        .font(.caption)
                        .foregroundStyle(Color.captionInk)
                    CodeBlock(text: rule, lines: 4)
                }
            } else {
                Text("\(agentName)'s option: “\(option.label)”")
                    .font(.subheadline)
                    .fixedSize(horizontal: false, vertical: true)
                if option.guessed, let rule = option.rule {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Likely rule, read from that label")
                            .font(.caption)
                            .foregroundStyle(Color.captionInk)
                        CodeBlock(text: rule, lines: 4)
                    }
                }
            }
            VStack(spacing: 6) {
                PlainCapsule(title: option.title == nil ? "Always allow" : option.label, tint: .primary, action: confirm)
                Button { dismiss() } label: {
                    Text("Cancel")
                        .font(.headline)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .keyboardShortcut(.cancelAction)
            }
        }
        .padding(24)
        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
        .presentationDetents([.height(height)])
        .presentationDragIndicator(.hidden)
    }

    private var scope: AttributedString {
        if let text = option.text { return AttributedString(text) }
        let what = request.toolCall.kind == .execute ? "run matching commands" : "do this"
        if let workspace = option.workspace {
            let name = workspace.replacingOccurrences(of: "-", with: "-\u{2060}")
            return Markdown.inline("\(agentName) will \(what) in **\(name)** without asking, on this Mac, until you remove the rule.")
        }
        if let scope = option.scope {
            return Markdown.inline("\(agentName) will \(what) without asking, \(scope), until you remove the rule.")
        }
        if option.forSession {
            return Markdown.inline("\(agentName) will \(what) without asking; its option says until this session ends.")
        }
        let place = place.isEmpty ? "this workspace" : "**\(place)**"
        return Markdown.inline("\(agentName) will \(what) in \(place) without asking, on this Mac, until you remove the rule it stores (usually in `.claude/settings.local.json`).")
    }
}
