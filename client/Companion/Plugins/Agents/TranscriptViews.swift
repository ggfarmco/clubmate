import SwiftUI

import CompanionKit

struct RowView: View, Equatable {
    let row: TranscriptRow

    var body: some View {
        content.cursorBar(row.id)
    }

    @ViewBuilder private var content: some View {
        switch row {
        case .entry(let entry):
            EntryView(entry: entry)
                .opacity(entry.isOutgoing ? 0.6 : 1)
        case .agent:
            AgentRow(row: row)
        case .handoff(let id, let title, let agent):
            HandoffRow(key: id, title: title) { AgentRow(row: agent) }
        case .tools(let id, let group):
            if group.calls.count == 1 {
                ToolRow(tool: group.calls[0], key: id)
            } else {
                ToolGroupRow(id: id, group: group)
            }
        case .held(_, let call):
            HeldCallBlock(call: call)
        case .thought(let id, let text, let title, let open):
            ThoughtView(key: id, text: text, title: title, open: open)
        case .answered(let request):
            AnsweredRow(request: request)
        case .asked(let question):
            AskedRow(question: question)
        case .openClosed(_, let items):
            OpenClosedRow(items: items)
        case .result(let result):
            ResultRow(result: result)
        case .resultLine(let line):
            ResultLineRow(line: line, key: row.id)
        }
    }
}

private struct AgentRow: View {
    let row: TranscriptRow

    var body: some View {
        if case .agent(let id, let text, let blocks, let docLinks, let docCards, let images, let imageLinks, let taskLinks, let cardLinks, let at) = row {
            SentTimeStamp(at: at, key: id, edge: .leading) {
                AgentMessage(cards: docCards, entry: id, images: images) { MarkdownView(blocks: blocks, docLinks: docLinks, imageLinks: imageLinks, taskLinks: taskLinks, cardLinks: cardLinks) }
            }
            .messageAsideMenu(id, text: text)
        }
    }
}

struct HandoffRow<Content: View>: View {
    let title: String
    @ViewBuilder let content: Content
    @Fold private var expanded: Bool

    init(key: String, title: String, @ViewBuilder content: () -> Content) {
        self.title = title
        self.content = content()
        _expanded = Fold(key)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Button {
                Motion.disclose { expanded.toggle() }
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "chevron.right")
                        .font(.caption2.weight(.semibold))
                        .rotationEffect(.degrees(expanded ? 90 : 0))
                    Text(title)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .frame(minHeight: 44)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Hand-off: \(title)")
            .accessibilityHint(expanded ? "Hides the reply sent to the next node" : "Shows the reply sent to the next node")
            if expanded {
                content
            }
        }
    }
}

struct EntryView: View {
    let entry: TranscriptEntry

    var body: some View {
        switch entry.content {
        case .user(let text, let fromAgent, let images, let files):
            SentTimeStamp(at: entry.at, key: entry.id, edge: .trailing) {
                UserBubble(text: text, fromAgent: fromAgent, images: images, refs: entry.images, entry: entry.id, files: files, key: entry.id)
            }
        case .voice(let prompt):
            VoicePromptRow(prompt: prompt, key: entry.id)
        case .gateMessage(let message):
            GateMessageBubble(message: message)
        case .agent(let text):
            SentTimeStamp(at: entry.at, key: entry.id, edge: .leading) {
                AgentMessage(cards: entry.docCards, entry: entry.id, images: entry.images) { MarkdownView(text: text, docLinks: entry.docLinks, imageLinks: entry.imageLinks, taskLinks: entry.taskLinks, cardLinks: entry.cardLinks) }
            }
        case .thought(let text):
            ThoughtView(key: entry.id, text: text, title: "Thought", open: entry.open)
        case .tool(let tool):
            ToolRow(tool: tool, key: entry.id)
        case .plan(let items):
            PlanCard(items: items, key: entry.id)
        case .permission(let request):
            AnsweredRow(request: request)
        case .elicitation(let question):
            AskedRow(question: question)
        case .notice(let notice):
            if let afk = notice.afk {
                AFKNoticeRow(notice: notice, afk: afk)
            } else {
                NoticeView(notice: notice)
            }
        case .compaction(let compaction):
            CompactionView(compaction: compaction)
        case .openItems(let items):
            OpenClosedRow(items: items)
        case .askDoc(let doc):
            AskDocEntryView(entry: doc)
        case .offer(let offer):
            OfferedRow(offer: offer)
        case .other:
            EmptyView()
        }
    }
}

struct AnsweredRow: View {
    let request: PermissionRequest

    var body: some View {
        Label {
            (Text(request.verdict + " · ") + Text(request.subject).font(.mono(.footnote)) + Text(time))
                .lineLimit(1)
                .truncationMode(.middle)
                .accessibilityLabel(request.summary)
        } icon: {
            Image(systemName: request.allowed ? "checkmark" : request.outcome == nil ? "clock" : "xmark")
        }
        .font(.footnote)
        .foregroundStyle(Color.captionInk)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var time: String {
        request.answeredAt.map { " · " + $0.formatted(date: .omitted, time: .shortened) } ?? ""
    }
}

struct KeyShortcut: ViewModifier {
    let key: String

    func body(content: Content) -> some View {
        let parts = key.lowercased().split(separator: "+").map(String.init)
        if let last = parts.last, last.count == 1, let character = last.first {
            content.keyboardShortcut(KeyEquivalent(character), modifiers: Self.modifiers(parts.dropLast()))
        } else {
            content
        }
    }

    private static func modifiers(_ names: ArraySlice<String>) -> EventModifiers {
        names.reduce(into: EventModifiers()) { modifiers, name in
            switch name {
            case "opt", "alt", "option": modifiers.insert(.option)
            case "cmd", "command": modifiers.insert(.command)
            case "shift": modifiers.insert(.shift)
            case "ctrl", "control": modifiers.insert(.control)
            default: break
            }
        }
    }
}

extension View {
    func answering(_ answerable: Bool, enabled: Bool) -> some View {
        disabled(!answerable).opacity(enabled ? 1 : 0.5)
    }
}

struct NoticeView: View {
    let notice: Notice

    var body: some View {
        VStack(spacing: 2) {
            Label(notice.title, systemImage: "info.circle")
                .font(.footnote.weight(.semibold))
            if !notice.description.isEmpty {
                Text(notice.description)
                    .font(.footnote)
                    .multilineTextAlignment(.center)
            }
        }
        .textSelection(.enabled)
        .foregroundStyle(Color.captionInk)
        .frame(maxWidth: .infinity)
        .padding(.vertical, 4)
    }
}

struct OfferedRow: View {
    let offer: OfferEntry

    var body: some View {
        VStack(spacing: 2) {
            Label(OfferEntry.line, systemImage: "arrow.right.circle")
                .font(.footnote.weight(.semibold))
            if !offer.label.isEmpty {
                Text(offer.label)
                    .font(.footnote)
                    .lineLimit(2)
                    .multilineTextAlignment(.center)
            }
        }
        .foregroundStyle(Color.captionInk)
        .frame(maxWidth: .infinity)
        .padding(.vertical, 4)
        .accessibilityElement(children: .combine)
    }
}

struct EarlierRowsButton: View {
    let left: Int
    let page: Int
    let show: () -> Void

    var body: some View {
        Button {
            show()
        } label: {
            HStack(spacing: 6) {
                Image(systemName: "chevron.up")
                    .font(.caption.weight(.semibold))
                Text(left > page ? "Show \(page) earlier · \(left) left" : "Show \(left) earlier")
            }
            .font(.footnote.weight(.semibold))
            .foregroundStyle(.tint)
            .frame(maxWidth: .infinity, minHeight: 44)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("earlier-rows")
    }
}
