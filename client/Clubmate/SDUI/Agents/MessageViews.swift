import SwiftUI

import ClubmateKit

struct MessageNodeView: View, Equatable {
    let node: SDUINode

    nonisolated static func == (lhs: MessageNodeView, rhs: MessageNodeView) -> Bool {
        lhs.node == rhs.node
    }

    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.asideQuote) private var asideQuote
    @Environment(\.personQuote) private var personQuote
    @Environment(\.chatScreen) private var screen

    static func lead(_ theme: Theme) -> CGFloat {
        theme.gutter * 6
    }

    var body: some View {
        let text = node.string("text") ?? ""
        switch node.messageRole {
        case .user:
            Group {
                if let heard = node.string("heard"), let id = node.id {
                    VoicePromptView(id: id, heard: heard, text: text)
                } else if let gate = node.gateMessage {
                    GateMessageView(message: gate)
                } else {
                    stamped(.trailing) { userMessage(text) }
                        .modifier(RewindMenu(turn: node.props["rewind"]?.numberValue.map(Int.init)) { turn in
                            dispatch(node, .named("rewind", .object(["turn": .number(Double(turn))])))
                        })
                }
            }
            .frame(maxWidth: theme.readingColumn + Self.lead(theme))
            .frame(maxWidth: .infinity, alignment: .trailing)
            .opacity(sending ? 0.6 : 1)
            .help(sending ? "Sending" : "")
            .accessibilityValue(sending ? "Sending" : "")
        case .thought:
            ThoughtView(id: node.id ?? "", text: text, seconds: node.props["seconds"]?.numberValue.map(Int.init), open: node.bool("open") == true)
        case .agent:
            if let to = node.handoffTo, let id = node.id {
                HandoffView(id: id, title: Handoff.title(to: to, text: text)) { agent(text, inset: theme.indent) }
            } else {
                stamped(.leading) { agent(text) }
            }
        }
    }

    @ViewBuilder private func stamped(_ edge: HorizontalAlignment, @ViewBuilder _ content: () -> some View) -> some View {
        if let id = node.id, let at = node.sentAt {
            VStack(alignment: edge, spacing: theme.spacing.s) {
                if MessageExpansion.shared.times.contains(id) {
                    SentTime(id: id, at: at)
                        .onTapGesture { MessageExpansion.shared.toggleTime(id) }
                }
                content()
                    .frame(maxWidth: .infinity, alignment: Alignment(horizontal: edge, vertical: .center))
            }
            .environment(\.proseClick, { MessageExpansion.shared.toggleTime(id) })
        } else {
            content()
        }
    }

    @ViewBuilder private func agent(_ text: String, inset: CGFloat = 0) -> some View {
        let open = { [node, dispatch] (target: String) in dispatch(node, .named("openDoc", .string(target))) }
        // Two computers can have a session with the same id.
        let message = node.id.map { id in screen.flatMap { $0.isLocal ? nil : $0.key(id) } ?? id } ?? ""
        let images = node.images
        let openImage = { (path: String) in ImageViewer.shared.open(message: message, path: path) }
        let openCode = { [node, dispatch] (link: CodeLink) in
            var value: [String: JSONValue] = ["path": .string(link.path), "line": .number(Double(link.line))]
            if link.col > 0 { value["col"] = .number(Double(link.col)) }
            dispatch(node, .named("openLocation", .object(value)))
        }
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            MarkdownText(text: text, reading: .column(inset: inset), links: ProseLinks(docs: node.docLinks, images: node.imageLinks, tasks: node.taskLinks, cards: node.cardLinks, code: node.codeLinks), openDoc: open, openImage: openImage, openCode: openCode)
                .equatable()
                .frame(maxWidth: .infinity, alignment: .leading)
            let cards = node.docCards
            if !cards.isEmpty {
                MessageDocCards(id: (node.id ?? cards[0].path) + "/docs", groups: DocCardGroups(cards), open: open)
            }
            if !images.isEmpty {
                MessageImages(message: message, images: images)
            }
        }
        .environment(\.askAside, asideQuote.map { quote in { [node] passage in quote.ask(node, passage ?? text) } })
        .environment(\.askPerson, personQuote.map { transcript in { [dispatch] passage in dispatch.askPerson(transcript, quote: passage ?? text) } })
        .imageViewer(message: message, images: images)
    }

    private func userMessage(_ text: String) -> some View {
        let images = node.images
        return HStack(spacing: 0) {
            Spacer(minLength: MessageNodeView.lead(theme))
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                if let from = node.string("from") {
                    Text("from \(from)")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                }
                if node.bool("spoken") == true {
                    Label("by voice", systemImage: "mic")
                        .labelStyle(.titleAndIcon)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .help("You said this in voice mode")
                }
                if !text.isEmpty {
                    UserMessageText(id: node.id, text: text)
                }
                if !images.isEmpty {
                    MessageImages(message: node.id ?? "", images: images, named: false)
                }
                AttachmentLabels(attachments: node.attachments().filter { images.isEmpty || $0.kind != "image" })
            }
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, theme.gutter + theme.spacing.s)
            .padding(.vertical, theme.gutter)
            .background(UnevenRoundedRectangle(topLeadingRadius: theme.radius.l, bottomLeadingRadius: theme.radius.l, bottomTrailingRadius: theme.radius.s, topTrailingRadius: theme.radius.l).fill(theme.surface1))
        }
        .imageViewer(message: node.id ?? "", images: images)
    }

    private var sending: Bool {
        node.bool("sending") == true
    }
}

private struct RewindMenu: ViewModifier {
    let turn: Int?
    let rewind: (Int) -> Void

    @State private var asked = false

    func body(content: Content) -> some View {
        if let turn {
            content
                .contextMenu {
                    Button("Rewind to Here", role: .destructive) { asked = true }
                }
                .alert("Rewind to this message?", isPresented: $asked) {
                    Button("Cancel", role: .cancel) {}
                    Button("Rewind", role: .destructive) { rewind(turn) }
                } message: {
                    Text("The agent forgets this message and everything after it. The message goes back into the composer. Files are not changed.")
                }
        } else {
            content
        }
    }
}

private struct SentTime: View {
    let id: String
    let at: Date

    @Environment(\.theme) private var theme

    var body: some View {
        let label = MessageTime.label(at, now: .now)
        Text(label)
            .testNode(id + "/time", role: "text", label: label)
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .lineLimit(1)
            .help(at.formatted(date: .complete, time: .standard))
            .transition(.opacity)
    }
}

private struct GateMessageView: View {
    let message: SDUIGateMessage

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: 0) {
            Spacer(minLength: MessageNodeView.lead(theme))
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                ForEach(Array(message.groups.enumerated()), id: \.offset) { _, group in
                    Label(group.title, systemImage: "checkmark.shield")
                        .font(theme.uiSmall)
                        .foregroundStyle(message.captionTitles ? theme.muted : theme.accentInk)
                    ForEach(Array(group.findings.enumerated()), id: \.offset) { _, finding in
                        Text("· \(finding)")
                            .font(theme.ui)
                            .foregroundStyle(theme.text2)
                    }
                    if !group.deferred.isEmpty {
                        Text("Not blocking:")
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.muted)
                        ForEach(Array(group.deferred.enumerated()), id: \.offset) { _, item in
                            Text("· \(item)")
                                .font(theme.ui)
                                .foregroundStyle(theme.text2)
                        }
                    }
                }
                if let tail = message.tail, !tail.isEmpty {
                    Text(tail)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                }
            }
            .textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, theme.gutter + theme.spacing.s)
            .padding(.vertical, theme.gutter)
            .background(UnevenRoundedRectangle(topLeadingRadius: theme.radius.l, bottomLeadingRadius: theme.radius.l, bottomTrailingRadius: theme.radius.s, topTrailingRadius: theme.radius.l).fill(theme.surface1))
        }
    }
}

private struct VoicePromptView: View {
    let id: String
    let heard: String
    let text: String

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let expanded = MessageExpansion.shared.expanded.contains(id)
        HStack(spacing: 0) {
            Spacer(minLength: MessageNodeView.lead(theme))
            VStack(alignment: .trailing, spacing: theme.spacing.s) {
                Button { MessageExpansion.shared.toggle(id) } label: {
                    HStack(spacing: theme.spacing.s) {
                        DisclosureChevron(expanded: expanded)
                            .foregroundStyle(theme.muted)
                        Text("🎙 \(heard)")
                            .foregroundStyle(hovering ? theme.foreground : theme.text2)
                            .lineLimit(1)
                            .truncationMode(.tail)
                    }
                    .padding(.horizontal, theme.gutter + theme.spacing.s)
                    .padding(.vertical, theme.spacing.m)
                    .background(Capsule().fill(theme.surface1))
                    .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .onHover { hovering = $0 }
                .help(heard)
                .accessibilityLabel(heard)
                .accessibilityValue(expanded ? "Expanded" : "Collapsed")
                if expanded {
                    CappedScroll {
                        Text(Self.pretty(text))
                            .font(theme.mono)
                            .textSelection(.enabled)
                            .fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(theme.gutter)
                    }
                    .background(RoundedRectangle(cornerRadius: theme.radius.l).fill(theme.surface1))
                }
            }
        }
    }

    private static func pretty(_ text: String) -> String {
        guard let object = try? JSONSerialization.jsonObject(with: Data(text.utf8)),
              let data = try? JSONSerialization.data(withJSONObject: object, options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]),
              let pretty = String(data: data, encoding: .utf8)
        else { return text }
        return pretty
    }
}

private struct HandoffView<Content: View>: View {
    let id: String
    let title: String
    @ViewBuilder let content: Content

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let expanded = MessageExpansion.shared.expanded.contains(id)
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            Button { MessageExpansion.shared.toggle(id) } label: {
                HStack(spacing: theme.spacing.s) {
                    DisclosureChevron(expanded: expanded)
                    Text(title)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                .font(theme.uiSmall)
                .foregroundStyle(hovering ? theme.foreground : theme.muted)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .onHover { hovering = $0 }
            .help(title)
            .accessibilityValue(expanded ? "Expanded" : "Collapsed")
            if expanded {
                content
                    .padding(.leading, theme.indent)
            }
        }
    }
}

@MainActor @Observable final class MessageExpansion {
    static let shared = MessageExpansion()

    private(set) var expanded: Set<String> = []
    private(set) var times: Set<String> = []
    private(set) var thoughts: [String: Bool] = [:]

    func toggle(_ id: String) {
        Motion.disclose {
            if expanded.remove(id) == nil { expanded.insert(id) }
        }
    }

    func toggleTime(_ id: String) {
        Motion.disclose {
            if times.remove(id) == nil { times.insert(id) }
        }
    }

    func set(_ id: String, expanded shown: Bool) {
        if shown { expanded.insert(id) } else { expanded.remove(id) }
    }

    func thought(_ id: String, open: Bool) -> Bool {
        thoughts[id] ?? open
    }

    func set(thought id: String, expanded shown: Bool) {
        Motion.disclose { thoughts[id] = shown }
    }

    func prune(_ transcript: SDUINode) {
        let kept = TranscriptFolds.pruned(thoughts, in: transcript)
        if kept != thoughts { thoughts = kept }
    }
}

private struct UserMessageText: View {
    let id: String?
    let text: String

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        if let id, let long = LongMessage(text) {
            let expanded = MessageExpansion.shared.expanded.contains(id)
            if expanded {
                CappedScroll {
                    MarkdownText(text: text).equatable()
                }
            } else {
                MarkdownText(text: long.preview).equatable()
            }
            Button { MessageExpansion.shared.toggle(id) } label: {
                Text(expanded ? "Show less" : long.lines > LongMessage.previewLines ? "Show all \(long.lines) lines" : "Show all")
                    .font(theme.uiSmall)
                    .foregroundStyle(hovering ? theme.foreground : theme.text2)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .onHover { hovering = $0 }
        } else {
            MarkdownText(text: text).equatable()
        }
    }
}

private struct AttachmentLabels: View {
    let attachments: [SDUIAttachment]

    @Environment(\.theme) private var theme

    var body: some View {
        ForEach(attachments) { attachment in
            Text(attachment.label)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .lineLimit(1)
                .truncationMode(.label)
        }
    }
}

private struct ThoughtView: View {
    let id: String
    let text: String
    let seconds: Int?
    let open: Bool

    @Environment(\.theme) private var theme

    var body: some View {
        let expanded = MessageExpansion.shared.thought(id, open: open)
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            Button { MessageExpansion.shared.set(thought: id, expanded: !expanded) } label: {
                HStack(spacing: theme.spacing.s) {
                    DisclosureChevron(expanded: expanded)
                    Text(seconds.map(ShortAge.thought) ?? "Thinking")
                        .italic(seconds == nil)
                }
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if expanded {
                MarkdownText(text: text, muted: true, reading: .column(inset: theme.indent))
                    .equatable()
                    .padding(.leading, theme.indent)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .onChange(of: open) { MessageExpansion.shared.set(thought: id, expanded: open) }
    }
}
