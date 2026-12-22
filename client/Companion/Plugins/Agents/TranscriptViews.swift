import SwiftUI

import ClubmateDocument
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
                UserBubble(text: text, fromAgent: fromAgent, images: images, files: files, key: entry.id)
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
        case .step(let step):
            StepHeaderRow(step: step)
        case .askDoc(let doc):
            AskDocEntryView(entry: doc)
        case .offer(let offer):
            OfferedRow(offer: offer)
        case .other:
            EmptyView()
        }
    }
}

struct UserBubble: View {
    let text: String
    let fromAgent: Bool
    var spoken = false
    let images: [Data]
    var files: [String] = []
    var key: String?

    private var shown: [Data] {
        images.filter { !$0.isEmpty }
    }

    private var omitted: Int {
        images.count - shown.count
    }

    var body: some View {
        let images = shown
        VStack(alignment: .trailing, spacing: 4) {
            if fromAgent {
                Label("From another agent", systemImage: "sparkles")
                    .font(.caption)
                    .foregroundStyle(Color.captionInk)
            }
            if spoken {
                Label("by voice", systemImage: "mic")
                    .font(.caption)
                    .foregroundStyle(Color.captionInk)
            }
            if omitted > 0 {
                Label(omitted == 1 ? "1 image" : "\(omitted) images", systemImage: "photo.on.rectangle")
                    .font(.caption)
                    .foregroundStyle(Color.captionInk)
            }
            ForEach(Array(files.enumerated()), id: \.offset) { _, name in
                Label(name, systemImage: "doc")
                    .font(.caption)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            if images.count == 1, let image = UIImage(data: images[0]) {
                Image(uiImage: image)
                    .resizable()
                    .scaledToFit()
                    .frame(maxWidth: 240, maxHeight: 240)
                    .clipShape(.rect(cornerRadius: 16))
            } else if images.count > 1 {
                ScrollView(.horizontal) {
                    HStack(spacing: 6) {
                        ForEach(Array(images.enumerated()), id: \.offset) { _, data in
                            if let image = UIImage(data: data) {
                                Image(uiImage: image)
                                    .resizable()
                                    .scaledToFill()
                                    .frame(width: 140, height: 140)
                                    .clipShape(.rect(cornerRadius: 12))
                            }
                        }
                    }
                }
                .scrollIndicators(.hidden)
                .defaultScrollAnchor(.trailing)
            }
            if !text.isEmpty {
                UserText(text: text, key: key)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 10)
                    .foregroundStyle(.primary)
                    .background(Color.surface2, in: .rect(cornerRadius: 20))
            }
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
        .padding(.leading, 48)
    }
}

struct VoicePromptRow: View {
    let prompt: VoicePrompt
    @Fold private var expanded: Bool

    init(prompt: VoicePrompt, key: String? = nil) {
        self.prompt = prompt
        _expanded = Fold(key)
    }

    var body: some View {
        VStack(alignment: .trailing, spacing: 6) {
            Button {
                Motion.disclose { expanded.toggle() }
            } label: {
                HStack(spacing: 8) {
                    Text("🎙 \(prompt.heard)")
                        .lineLimit(1)
                        .truncationMode(.tail)
                    Image(systemName: "chevron.right")
                        .font(.caption2.weight(.semibold))
                        .foregroundStyle(Color.captionInk)
                        .rotationEffect(.degrees(expanded ? 90 : 0))
                }
                .padding(.horizontal, 14)
                .frame(minHeight: 44)
                .background(Color.surface2, in: .capsule)
                .contentShape(.capsule)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Voice: \(prompt.heard)")
            .accessibilityHint(expanded ? "Hides the prompt sent to the Voice session" : "Shows the prompt sent to the Voice session")
            if expanded {
                ScrollView {
                    Text(prompt.json)
                        .font(.mono(.footnote))
                        .foregroundStyle(Color.captionInk)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(12)
                }
                .frame(maxHeight: 480)
                .fixedSize(horizontal: false, vertical: true)
                .background(Color.surface2, in: .rect(cornerRadius: 16))
                .clipShape(.rect(cornerRadius: 16))
            }
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
        .padding(.leading, 48)
    }
}

private struct UserText: View {
    let text: String
    @Fold private var expanded: Bool

    init(text: String, key: String?) {
        self.text = text
        _expanded = Fold(key)
    }

    var body: some View {
        if let long = LongMessage(text) {
            VStack(alignment: .leading, spacing: 8) {
                if expanded {
                    ScrollView {
                        Text(MarkdownCache.inline(text).monoCode())
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(maxHeight: 480)
                } else {
                    Text(MarkdownCache.inline(long.preview).monoCode())
                        .textSelection(.enabled)
                }
                Button {
                    Motion.disclose { expanded.toggle() }
                } label: {
                    Text(expanded ? "Show less" : long.lines > LongMessage.previewLines ? "Show all \(long.lines) lines" : "Show all")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(Color.captionInk)
                        .frame(minHeight: 32)
                        .contentShape(.rect)
                }
                .buttonStyle(.plain)
            }
        } else {
            Text(MarkdownCache.inline(text).monoCode())
                .textSelection(.enabled)
        }
    }
}

struct AgentMessage<Content: View>: View {
    let cards: [DocCard]
    var entry = ""
    var images: [ImageRef] = []
    @ViewBuilder let text: Content
    @Environment(\.openDoc) private var openDoc
    @Environment(\.imageStore) private var imageStore
    @Environment(\.imageSession) private var imageSession
    @Environment(\.openViewer) private var openViewer
    @State private var shown: ImageRef?

    var body: some View {
        let cards = openDoc == nil ? [] : cards
        let store = imageSession.isEmpty || images.isEmpty ? nil : imageStore
        Group {
            if cards.isEmpty && store == nil {
                text
            } else {
                let groups = DocCardGroups(cards)
                VStack(alignment: .leading, spacing: 12) {
                    text
                    ForEach(groups.presented) { card in
                        DocCardButton(card: card) { openDoc?(card.path) }
                    }
                    if let plate = groups.plate {
                        MentionedDocs(label: plate, cards: groups.mentioned) { openDoc?($0) }
                    }
                    if let store {
                        ImageTiles(images: images, entry: entry, session: imageSession, store: store) { show($0) }
                    }
                }
            }
        }
        .environment(\.openImage, store == nil ? nil : Opener(key: ([entry] + images.map(\.path)).joined(separator: "\n")) { path in
            if let ref = images.first(where: { $0.path == path }) { show(ref) }
        })
        .fullScreenCover(item: $shown) { ref in
            if let store {
                ModalZoom { ImageScreen(ref: ref, entry: entry, session: imageSession, store: store) }
            }
        }
    }

    private func show(_ ref: ImageRef) {
        if let openViewer {
            openViewer(.image(ref, entry: entry, session: imageSession))
        } else {
            shown = ref
        }
    }
}

struct WaitingDocs: View {
    let cards: [DocCard]
    let open: (DocCard) -> Void

    var body: some View {
        ForEach(cards) { card in
            DocCardButton(card: card) { open(card) }
        }
    }
}

private struct MentionedDocs: View {
    let label: String
    let cards: [DocCard]
    let open: (String) -> Void
    @State private var expanded = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Button {
                Motion.disclose { expanded.toggle() }
            } label: {
                HStack(spacing: 8) {
                    Image(systemName: "doc.on.doc")
                    Text(label)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Image(systemName: "chevron.right")
                        .font(.caption2.weight(.semibold))
                        .rotationEffect(.degrees(expanded ? 90 : 0))
                }
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .padding(.horizontal, 14)
                .frame(minHeight: 44)
                .background(Color.surface2, in: .capsule)
                .contentShape(.capsule)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(label)
            .accessibilityValue(expanded ? "Expanded" : "Collapsed")
            .accessibilityHint(expanded ? "Hides the docs this message mentions" : "Shows the docs this message mentions")
            if expanded {
                ForEach(cards) { card in
                    DocCardButton(card: card) { open(card.path) }
                }
            }
        }
    }
}

private struct DocCardButton: View {
    let card: DocCard
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 12) {
                Image(systemName: card.kind.symbol)
                    .font(.body)
                    .foregroundStyle(.tint)
                    .frame(width: 40, height: 40)
                    .background(Color.accentWashSteady, in: .rect(cornerRadius: 10))
                VStack(alignment: .leading, spacing: 2) {
                    Text(card.title)
                        .font(.body.weight(.semibold))
                        .foregroundStyle(.primary)
                        .lineLimit(1)
                        .truncationMode(.tail)
                    HStack(spacing: 0) {
                        Text("\(card.kind.label) · ")
                            .fixedSize()
                        Text(card.rel)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .layoutPriority(1)
                Image(systemName: "arrow.up.forward.square")
                    .font(.body)
                    .foregroundStyle(Color.captionInk)
            }
            .padding(12)
            .frame(maxWidth: .infinity, minHeight: 64, alignment: .leading)
            .background(Color.surface1, in: .rect(cornerRadius: 20))
            .overlay { RoundedRectangle(cornerRadius: 20).strokeBorder(Color.border, lineWidth: 0.5) }
            .contentShape(.rect(cornerRadius: 20))
        }
        .buttonStyle(DocCardPressStyle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Open \(card.title)")
        .accessibilityValue(card.subtitle)
        .accessibilityAddTraits(.isButton)
    }
}

private struct DocCardPressStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .opacity(configuration.isPressed ? 0.6 : 1)
    }
}

struct MarkdownView: View {
    let blocks: [MarkdownBlock]
    var docLinks: [String: String] = [:]
    var imageLinks: [String: String] = [:]
    var taskLinks: [String: String] = [:]
    var cardLinks: [String: CardLink] = [:]
    var markerFont: Font = .body
    @Environment(\.openDoc) private var openDoc
    @Environment(\.openImage) private var openImage
    @Environment(\.openTask) private var openTask
    @Environment(\.openCard) private var openCard
    @Environment(\.openURL) private var openURL

    init(blocks: [MarkdownBlock], docLinks: [String: String] = [:], imageLinks: [String: String] = [:], taskLinks: [String: String] = [:], cardLinks: [String: CardLink] = [:]) {
        self.blocks = blocks
        self.docLinks = docLinks
        self.imageLinks = imageLinks
        self.taskLinks = taskLinks
        self.cardLinks = cardLinks
    }

    init(text: String, docLinks: [String: String] = [:], imageLinks: [String: String] = [:], taskLinks: [String: String] = [:], cardLinks: [String: CardLink] = [:], markerFont: Font = .body) {
        blocks = MarkdownCache.blocks(text)
        self.docLinks = docLinks
        self.imageLinks = imageLinks
        self.taskLinks = taskLinks
        self.cardLinks = cardLinks
        self.markerFont = markerFont
    }

    private func inline(_ text: String) -> AttributedString {
        MarkdownCache.inline(text, docLinks: docLinks, imageLinks: openImage == nil ? [:] : imageLinks, taskLinks: openTask == nil ? [:] : taskLinks, cardLinks: openCard == nil ? [:] : cardLinks).monoCode()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                switch block {
                case .heading(let level, let text):
                    Text(inline(text))
                        .font(level <= 1 ? .title2.bold() : level == 2 ? .title3.bold() : .headline)
                case .paragraph(let text):
                    Text(inline(text))
                case .list(let items):
                    VStack(alignment: .leading, spacing: 4) {
                        ForEach(Array(items.enumerated()), id: \.offset) { _, item in
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                Text(item.marker)
                                    .font(markerFont)
                                    .monospacedDigit()
                                    .foregroundStyle(.primary)
                                Text(inline(item.text))
                            }
                            .padding(.leading, CGFloat(item.depth) * 16)
                        }
                    }
                case .quote(let text):
                    Text(inline(text))
                        .foregroundStyle(Color.captionInk)
                        .padding(.leading, 12)
                        .overlay(alignment: .leading) {
                            Capsule().fill(Color.chipFill).frame(width: 3)
                        }
                case .code(let language, let text):
                    MarkdownCodeBlock(language: language, text: text)
                case .mermaid(let source):
                    MermaidBlock(source: source)
                case .table(let header, let align, let rows):
                    MarkdownTable(header: header, align: align, rows: rows, inline: inline)
                }
            }
        }
        .textSelection(.enabled)
        .frame(maxWidth: .infinity, alignment: .leading)
        .environment(\.openURL, OpenURLAction { url in
            if let target = MarkdownDocLink.target(url), MarkdownTaskLink.id(target) != nil {
                openTask?(target)
            } else if let target = MarkdownDocLink.target(url), let card = MarkdownCardLink.id(target) {
                openCard?(card)
            } else if let target = MarkdownDocLink.target(url) {
                openDoc?(target)
            } else if let target = MarkdownImageLink.target(url) {
                openImage?(target)
            } else if MarkdownLinkPolicy.allows(url) {
                openURL(url)
            }
            return .handled
        })
    }
}

private struct MarkdownTable: View {
    let header: [String]
    let align: [MarkdownAlign]
    let rows: [[String]]
    let inline: (String) -> AttributedString

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            Grid(alignment: .topLeading, horizontalSpacing: 16, verticalSpacing: 8) {
                GridRow {
                    ForEach(Array(header.enumerated()), id: \.offset) { column, text in
                        cell(text, column)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(Color.captionInk)
                            .gridColumnAlignment(alignment(column))
                    }
                }
                ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                    Divider()
                        .gridCellUnsizedAxes(.horizontal)
                    GridRow {
                        ForEach(Array(row.enumerated()), id: \.offset) { column, text in
                            cell(text, column)
                        }
                    }
                }
            }
            .monospacedDigit()
        }
    }

    private func cell(_ text: String, _ column: Int) -> some View {
        CappedWidth(cap: 240) {
            Text(inline(text))
                .multilineTextAlignment(alignment(column) == .trailing ? .trailing : alignment(column) == .center ? .center : .leading)
        }
    }

    private func alignment(_ column: Int) -> HorizontalAlignment {
        switch align.indices.contains(column) ? align[column] : .none {
        case .center: .center
        case .right: .trailing
        case .none, .left: .leading
        }
    }
}

private struct CappedWidth: Layout {
    let cap: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let child = subviews.first else { return .zero }
        let width = min(child.sizeThatFits(.unspecified).width, proposal.width ?? cap, cap)
        return child.sizeThatFits(ProposedViewSize(width: width, height: nil))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(width: bounds.width, height: nil))
    }
}

struct MermaidBlock: View {
    static let width: CGFloat = 800
    static let maxHeight: CGFloat = 420

    let source: String

    @State private var image: CGImage?
    @State private var enlarged = false
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openViewer) private var openViewer

    var body: some View {
        let theme = DocumentTheme.phone(dark: scheme == .dark)
        let shown = MermaidRenderer.shared.cached(source: source, theme: theme, width: Self.width) ?? image
        Group {
            if let shown {
                Button {
                    if let openViewer {
                        openViewer(.diagram(source))
                    } else {
                        enlarged = true
                    }
                } label: {
                    diagram(shown)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Diagram")
                .accessibilityHint("Opens it on its own page")
            } else {
                CodeBlock(text: source)
            }
        }
        .task(id: theme) {
            image = await MermaidRenderer.shared.image(source: source, theme: theme, width: Self.width)
        }
        .fullScreenCover(isPresented: $enlarged) {
            ModalZoom { MermaidScreen(source: source) }
        }
    }

    private func diagram(_ image: CGImage) -> some View {
        let natural = CGSize(width: CGFloat(image.width) / 2, height: CGFloat(image.height) / 2)
        let width = natural.width * min(1, Self.maxHeight / max(natural.height, 1))
        return Image(decorative: image, scale: 2)
            .resizable()
            .aspectRatio(contentMode: .fit)
            .frame(maxWidth: width)
            .padding(12)
            .frame(maxWidth: .infinity)
            .background(Color.plainGround, in: .rect(cornerRadius: 16))
            .contentShape(.rect(cornerRadius: 16))
    }
}

struct MermaidScreen: View {
    let source: String

    @State private var image: CGImage?
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let theme = DocumentTheme.phone(dark: scheme == .dark)
        ZoomScreen(title: "Diagram") {
            GeometryReader { proxy in
                Group {
                    if let image {
                        ZoomableImage(image: image, scale: 4)
                    } else {
                        ProgressView()
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                }
                .task(id: theme) {
                    image = await MermaidRenderer.shared.image(source: source, theme: theme, width: max(proxy.size.width, MermaidBlock.width), scale: 4)
                }
            }
        }
    }
}

struct ThoughtView: View {
    let text: String
    let title: String
    let open: Bool
    @Fold private var expanded: Bool

    init(key: String? = nil, text: String, title: String, open: Bool) {
        self.text = text
        self.title = title
        self.open = open
        _expanded = Fold(key, initial: open)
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
                }
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .frame(minHeight: 32)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            if expanded {
                Text(text)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .onChange(of: open) { _, now in expanded = now }
    }
}

struct CompactionView: View {
    let compaction: Compaction
    @State private var expanded = false

    private var detail: String {
        [compaction.error, compaction.summary].filter { !$0.isEmpty }.joined(separator: "\n\n")
    }

    var body: some View {
        let label = Label(compaction.title, systemImage: "arrow.down.right.and.arrow.up.left")
            .font(.callout)
            .foregroundStyle(compaction.status == "failed" ? Color.dangerInk : Color.captionInk)
        if detail.isEmpty {
            label
                .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            VStack(alignment: .leading, spacing: 4) {
                Button {
                    Motion.disclose { expanded.toggle() }
                } label: {
                    HStack(spacing: 6) {
                        label
                        Spacer(minLength: 6)
                        Image(systemName: "chevron.right")
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(Color.faint)
                            .rotationEffect(.degrees(expanded ? 90 : 0))
                    }
                    .frame(minHeight: 28)
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityValue(expanded ? "Expanded" : "Collapsed")
                if expanded {
                    Text(detail)
                        .font(.callout)
                        .foregroundStyle(Color.captionInk)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        }
    }
}

struct ToolRow: View {
    let tool: ToolCall
    @Fold private var expanded: Bool

    init(tool: ToolCall, key: String? = nil) {
        self.tool = tool
        _expanded = Fold(key)
    }

    var body: some View {
        ToolLine(tool: tool, expanded: $expanded)
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .background(Color.surface1, in: .rect(cornerRadius: 20))
            .overlay {
                if tool.countsFailed {
                    RoundedRectangle(cornerRadius: 20).strokeBorder(Color.danger.opacity(0.5), lineWidth: 1)
                }
            }
    }
}

struct SubagentStop: Equatable {
    let session: String
    let enabled: Bool
    let run: @MainActor (String) async -> Bool

    static func == (a: Self, b: Self) -> Bool {
        a.session == b.session && a.enabled == b.enabled
    }
}

struct ToolCallLoader: Equatable {
    let session: String
    let load: @MainActor (String) async -> ToolCall?

    static func == (a: Self, b: Self) -> Bool {
        a.session == b.session
    }
}

struct Opener: Equatable {
    let key: String
    let run: @MainActor (String) -> Void

    @MainActor func callAsFunction(_ target: String) {
        run(target)
    }

    static func == (a: Self, b: Self) -> Bool {
        a.key == b.key
    }
}

extension EnvironmentValues {
    @Entry var subagentStop: SubagentStop?
    @Entry var toolCallLoader: ToolCallLoader?
    @Entry var openDoc: Opener?
    @Entry var openTask: Opener?
    @Entry var openCard: Opener?
    @Entry var openSession: Opener?
}

struct ToolLine: View {
    let tool: ToolCall
    @Binding var expanded: Bool
    var link = false
    @Environment(\.subagentStop) private var stop
    @Environment(\.openDoc) private var openDoc
    @Environment(\.toolCallLoader) private var loader
    @Environment(\.openSession) private var openSession
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var stopping = false
    @State private var confirmingStop = false
    @State private var full: ToolCall?
    @State private var loadFailed = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                guard hasDetails else { return }
                Motion.disclose { expanded.toggle() }
            } label: {
                HStack(spacing: 10) {
                    Image(systemName: tool.kind.symbol)
                        .foregroundStyle(Color.captionInk)
                        .frame(width: 20)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(tool.displayTitle)
                            .font(tool.kind == .execute ? .mono(.callout) : .callout)
                            .lineLimit(1)
                            .foregroundStyle(tool.countsFailed ? Color.danger : .primary)
                        if tool.stoppable {
                            TimelineView(.periodic(from: .now, by: 30)) { timeline in
                                Text(stopping ? "Stopping…" : tool.runningLine(now: timeline.date))
                                    .font(.footnote)
                                    .foregroundStyle(Color.captionInk)
                                    .lineLimit(1)
                            }
                        }
                        if sizeClass != .regular, let line = statusLine {
                            HStack(spacing: 4) {
                                if let icon = tool.gate?.icon?.nilIfEmpty {
                                    Image(systemName: icon).font(.caption)
                                }
                                Text(line).lineLimit(1)
                            }
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                        }
                    }
                    Spacer(minLength: 6)
                    if tool.hasDiffs {
                        ChangeCounts(changes: tool.changes)
                    }
                    if statusLine != nil {
                        if sizeClass == .regular, let word = tool.gate?.word?.nilIfEmpty {
                            HStack(spacing: 4) {
                                if let icon = tool.gate?.icon?.nilIfEmpty {
                                    Image(systemName: icon)
                                }
                                Text(word).lineLimit(1)
                            }
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                            .fixedSize()
                        }
                    } else if let word = tool.gate?.word?.nilIfEmpty {
                        Text(word)
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                    } else {
                        ToolStatusIcon(status: tool.status)
                    }
                    if hasDetails {
                        Image(systemName: "chevron.right")
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(Color.faint)
                            .rotationEffect(.degrees(expanded ? 90 : 0))
                    }
                }
                .frame(minHeight: 28)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .allowsHitTesting(hasDetails || tool.stoppable)
            .contextMenu {
                if tool.stoppable, let stop {
                    Button("Stop Subagent…", systemImage: "stop.circle", role: .destructive) { confirmingStop = true }
                        .disabled(!stop.enabled || stopping)
                }
            }
            .confirmationDialog("Stop this subagent?", isPresented: $confirmingStop, titleVisibility: .visible) {
                Button("Stop Subagent", role: .destructive) {
                    guard let stop else { return }
                    stopping = true
                    Task { stopping = await stop.run(tool.id) }
                }
            } message: {
                Text("Only this subagent stops. The session keeps running.")
            }
            if let doc = tool.doc, let openDoc {
                if link {
                    Button("Open \(URL(filePath: doc).lastPathComponent)") { openDoc(doc) }
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(.tint)
                        .lineLimit(1)
                        .buttonStyle(.plain)
                        .padding(.leading, 30)
                } else {
                    PlainCapsule(title: "Open", tint: .primary) { openDoc(doc) }
                        .accessibilityLabel("Open \(URL(filePath: doc).lastPathComponent)")
                }
            }
            if expanded {
                let shown = full ?? tool
                if let held = tool.gate?.held {
                    heldBy(held)
                }
                if let wait = tool.gate?.wait?.nilIfEmpty {
                    Text(wait)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .accessibilityIdentifier("tool.slotWait")
                }
                ForEach(Array(shown.diffs.enumerated()), id: \.offset) { _, diff in
                    DiffView(diff: diff)
                }
                if let command = shown.command, !shown.hasDiffs {
                    CodeBlock(text: command)
                }
                if !shown.output.isEmpty {
                    CodeBlock(text: shown.output)
                }
                if tool.isSlim, full == nil {
                    fetching
                }
            }
        }
        .onChange(of: tool.stoppable) { _, _ in stopping = false }
        .task(id: FetchKey(expanded: expanded, tool: tool, failed: loadFailed)) {
            guard expanded, tool.isSlim, !loadFailed else { return }
            guard let call = await loader?.load(tool.id) else {
                if !Task.isCancelled, full == nil { loadFailed = true }
                return
            }
            full = call
        }
    }

    private struct FetchKey: Equatable {
        let expanded: Bool
        let tool: ToolCall
        let failed: Bool
    }

    @ViewBuilder
    private var fetching: some View {
        if loadFailed {
            HStack(spacing: 8) {
                Text("Couldn't load the output")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                Button("Try Again") { loadFailed = false }
                    .font(.footnote.weight(.semibold))
                    .buttonStyle(.plain)
                    .foregroundStyle(.tint)
                    .frame(minHeight: 44)
            }
            .padding(.leading, 30)
        } else {
            HStack(spacing: 8) {
                ProgressView()
                    .controlSize(.small)
                Text("Loading…")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            .padding(.leading, 30)
            .frame(minHeight: 28)
            .accessibilityIdentifier("tool.loading")
        }
    }

    private var hasDetails: Bool {
        tool.hasDetails || tool.gate?.held != nil || tool.gate?.wait?.isEmpty == false
    }

    private var statusLine: String? {
        tool.gate?.line?.nilIfEmpty
    }

    @ViewBuilder
    private func heldBy(_ held: CallBlock.Held) -> some View {
        if let session = held.session?.nilIfEmpty, let openSession {
            Button { openSession(session) } label: {
                Text("Held by \(Text(held.title).foregroundStyle(.tint))\(held.rest?.nilIfEmpty.map { " · " + $0 } ?? "")")
            }
            .buttonStyle(.plain)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .frame(minHeight: 32, alignment: .leading)
            .accessibilityIdentifier("tool.slotHeld")
            .accessibilityHint("Opens \(held.title)")
        } else {
            Text(held.text)
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .accessibilityIdentifier("tool.slotHeld")
        }
    }
}

struct ToolGroupRow: View {
    let group: ToolGroup
    @Fold private var expanded: Bool
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.foldScope) private var scope

    init(id: String, group: ToolGroup) {
        self.group = group
        _expanded = Fold(id)
    }

    static let listed = 3

    var body: some View {
        if navigation.layout == .compact {
            folded
        } else {
            list
        }
    }

    private var list: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(group.title)
                .font(.footnote)
                .foregroundStyle(group.failed ? Color.danger : Color.captionInk)
            ForEach(expanded ? group.calls : Array(group.calls.prefix(Self.listed)), id: \.id) { call in
                line(call, link: true)
            }
            if group.calls.count > Self.listed {
                Button(expanded ? "Show fewer" : "Show all \(group.calls.count)") {
                    Motion.disclose { expanded.toggle() }
                }
                .font(.footnote.weight(.semibold))
                .foregroundStyle(.tint)
                .buttonStyle(.plain)
                .frame(minHeight: 32)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.surface1, in: .rect(cornerRadius: 20))
        .overlay {
            if group.failed {
                RoundedRectangle(cornerRadius: 20).strokeBorder(Color.danger.opacity(0.5), lineWidth: 1)
            }
        }
    }

    private func line(_ call: ToolCall, link: Bool = false) -> some View {
        ToolLine(tool: call, expanded: Binding(
            get: { FoldStore.shared.isOpen(call.id, false, scope: scope) },
            set: { FoldStore.shared.set(call.id, $0, scope: scope) }
        ), link: link)
        .cursorBar(call.id)
    }

    private var folded: some View {
        VStack(alignment: .leading, spacing: 10) {
            Button {
                Motion.disclose { expanded.toggle() }
            } label: {
                HStack(spacing: 12) {
                    Image(systemName: group.symbol)
                        .foregroundStyle(Color.captionInk)
                        .frame(width: 22)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(group.title)
                            .font(.callout)
                            .foregroundStyle(group.failed ? Color.danger : .primary)
                        if !expanded {
                            HStack(spacing: 4) {
                                Text(group.detail)
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                                    .layoutPriority(-1)
                                if group.changes.added + group.changes.removed > 0 {
                                    ChangeCounts(changes: group.changes)
                                }
                            }
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                        }
                    }
                    Spacer(minLength: 6)
                    if let icon = group.runningIcon {
                        Image(systemName: icon).font(.footnote).foregroundStyle(Color.captionInk)
                    } else if group.running {
                        ProgressView().controlSize(.small)
                    }
                    Image(systemName: "chevron.right")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(Color.faint)
                        .rotationEffect(.degrees(expanded ? 90 : 0))
                }
                .frame(minHeight: 36)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("\(group.title): \(group.detail)")
            if expanded {
                ForEach(group.calls, id: \.id) { call in
                    line(call)
                }
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .background(Color.surface1, in: .rect(cornerRadius: 20))
        .overlay {
            if group.failed {
                RoundedRectangle(cornerRadius: 20).strokeBorder(Color.danger.opacity(0.5), lineWidth: 1)
            }
        }
    }
}

struct ChangeCounts: View {
    let changes: (added: Int, removed: Int)

    var body: some View {
        HStack(spacing: 4) {
            Text("+\(changes.added)").foregroundStyle(Color.success)
            Text("−\(changes.removed)").foregroundStyle(Color.danger)
        }
        .font(.footnote.monospacedDigit().weight(.medium))
        .fixedSize()
    }
}

struct ToolStatusIcon: View {
    let status: ToolStatus

    var body: some View {
        switch status {
        case .pending, .inProgress:
            ProgressView().controlSize(.small)
        case .completed:
            Image(systemName: "checkmark").foregroundStyle(Color.captionInk).font(.caption.weight(.bold))
        case .failed:
            Image(systemName: "xmark").foregroundStyle(Color.danger).font(.caption.weight(.bold))
        case .cancelled:
            Image(systemName: "slash.circle").foregroundStyle(Color.captionInk).font(.caption)
        case .other:
            EmptyView()
        }
    }
}

struct CodeBlock: View {
    let text: String
    var lines = 40
    var wraps = false

    var body: some View {
        Group {
            if wraps {
                ViewThatFits(in: .vertical) {
                    code
                    ScrollView { code }
                }
            } else {
                ScrollView(.horizontal, showsIndicators: false) { code }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.ground, in: .rect(cornerRadius: 16))
    }

    private var code: some View {
        Text(text)
            .font(.mono(.callout))
            .lineLimit(wraps ? nil : lines)
            .textSelection(.enabled)
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
    }
}

struct ShowHiddenButton: View {
    let hidden: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Label("Hidden: \(hidden) · Show all", systemImage: "eye")
                .font(.footnote.weight(.semibold))
                .foregroundStyle(Color.warningInk)
                .frame(minHeight: 44)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
    }
}

struct WholeRequestSheet: View {
    let title: String
    let command: String
    var diffs: [ToolCall.FileDiff] = []
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    CodeBlock(text: command, wraps: true)
                    ForEach(Array(diffs.enumerated()), id: \.offset) { _, diff in
                        DiffView(diff: diff, limit: Int.max)
                    }
                }
                .padding()
            }
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
    }
}

private struct MarkdownCodeBlock: View {
    let language: String
    let text: String

    @State private var copied = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 0) {
                Text(language)
                    .font(.caption)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
                Spacer(minLength: 8)
                Button(action: copy) {
                    Image(systemName: copied ? "checkmark" : "doc.on.doc")
                        .font(.footnote)
                        .foregroundStyle(copied ? Color.successInk : Color.captionInk)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(copied ? "Copied" : "Copy")
            }
            .padding(.leading, 14)
            ScrollView(.horizontal, showsIndicators: false) {
                Text(text)
                    .font(.mono(.callout))
                    .padding([.horizontal, .bottom], 14)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.surface1, in: .rect(cornerRadius: 16))
        .sensoryFeedback(.success, trigger: copied) { _, now in now }
    }

    private func copy() {
        UIPasteboard.general.string = text
        copied = true
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            copied = false
        }
    }
}

struct DiffView: View {
    let fileName: String
    let lines: [DiffLine]
    var limit = 400

    init(diff: ToolCall.FileDiff, limit: Int = 400) {
        self.init(fileName: diff.fileName, lines: diff.lines, limit: limit)
    }

    init(fileName: String, lines: [DiffLine], limit: Int = 400) {
        self.fileName = fileName
        self.lines = lines
        self.limit = limit
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Label(fileName, systemImage: "doc")
                .font(.caption.weight(.semibold))
                .foregroundStyle(Color.captionInk)
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
            ScrollView(.horizontal, showsIndicators: false) {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(lines.prefix(limit).enumerated()), id: \.offset) { _, line in
                        HStack(spacing: 6) {
                            Text(sign(line.kind))
                                .foregroundStyle(color(line.kind))
                                .frame(width: 10)
                            Text(line.text.isEmpty ? " " : line.text)
                        }
                        .font(.mono(.caption))
                        .padding(.horizontal, 10)
                        .padding(.vertical, 1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(color(line.kind).opacity(line.kind == .context ? 0 : 0.12))
                    }
                }
            }
            .padding(.bottom, 6)
        }
        .background(Color.ground, in: .rect(cornerRadius: 16))
    }

    private func sign(_ kind: DiffLine.Kind) -> String {
        switch kind {
        case .added: "+"
        case .removed: "−"
        case .hunk, .context: " "
        }
    }

    private func color(_ kind: DiffLine.Kind) -> Color {
        switch kind {
        case .added: Color.success
        case .removed: Color.danger
        case .hunk: .accentColor
        case .context: Color.captionInk
        }
    }
}

struct PlanCard: View {
    let items: [PlanItem]
    @Fold private var showingDone: Bool

    init(items: [PlanItem], key: String? = nil) {
        self.items = items
        _showingDone = Fold(key)
    }

    var body: some View {
        let fold = PlanFold(items.map(\.status))
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Plan · \(fold.done) of \(fold.total)")
                    .monospacedDigit()
                    .foregroundStyle(Color.captionInk)
                Spacer()
                if fold.folds {
                    Button(showingDone ? "Hide done" : "Show done") {
                        Motion.disclose { showingDone.toggle() }
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(.tint)
                    .frame(minHeight: 44)
                    .padding(.vertical, -12)
                    .contentShape(.rect)
                }
            }
            .font(.subheadline)
            ForEach(Array(items.enumerated()).filter { fold.shows($0.element.status, showingDone: showingDone) }, id: \.offset) { _, item in
                HStack(alignment: .firstTextBaseline, spacing: 12) {
                    Image(systemName: symbol(item.status))
                        .foregroundStyle(color(item.status))
                        .frame(width: 20)
                    Text(item.content)
                        .fontWeight(item.status == .inProgress ? .semibold : .regular)
                        .foregroundStyle(item.status == .inProgress ? .primary : Color.captionInk)
                }
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.surface1, in: .rect(cornerRadius: 20))
    }

    private func symbol(_ status: PlanStatus) -> String {
        switch status {
        case .completed: "checkmark"
        case .inProgress: "play.circle"
        case .pending: "circle"
        }
    }

    private func color(_ status: PlanStatus) -> Color {
        switch status {
        case .completed: Color.captionInk
        case .inProgress: .accentColor
        case .pending: Color.faint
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

struct QuestionCard: View {
    let question: String
    let agentName: String
    let subagent: Bool
    @State private var height: CGFloat = 0

    var body: some View {
        DockCard {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 12) {
                    DockBadge(symbol: "questionmark.bubble.fill")
                    Text("\(agentName) is asking")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Color.warningInk)
                }
                if !question.isEmpty {
                    ScrollView {
                        Text(Markdown.inline(question))
                            .font(.title3.weight(.semibold))
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
                    }
                    .frame(maxHeight: height)
                    .scrollBounceBehavior(.basedOnSize)
                }
                Text(subagent ? "Paused until you answer. Your reply resumes the subagent." : "Paused until you answer.")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
        }
        .accessibilityElement(children: .combine)
    }
}

struct AnswerOnMacRow: View {
    let text: String

    var body: some View {
        DockCard {
            HStack(spacing: 12) {
                DockBadge(symbol: "laptopcomputer")
                VStack(alignment: .leading, spacing: 2) {
                    Text(text)
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(2)
                    Text("Answer on the Mac")
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }
}

extension EnvironmentValues {
    @Entry var askedDocAction: ((String, String) -> Void)?
}

struct AskedRow: View {
    let question: Elicitation
    @Environment(\.quizAction) private var quizAction
    @Environment(\.askedDocAction) private var askedDocAction

    var body: some View {
        if let quiz = question.quiz {
            QuizRecord(quiz: quiz, act: quizAction.map { act in { act(quiz.request, $0) } })
        } else if let asked = question.askedDoc {
            AskedDocRecord(asked: asked, act: askedDocAction.map { act in { act(question.id, $0) } })
        } else {
            summary
        }
    }

    private var summary: some View {
        Label {
            Text((question.answer ?? "No longer pending") + " · " + question.request.message)
                .lineLimit(1)
                .truncationMode(.tail)
        } icon: {
            Image(systemName: question.response?.action == "accept" ? "checkmark" : question.response == nil ? "clock" : "xmark")
        }
        .font(.footnote)
        .foregroundStyle(Color.captionInk)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct AskedDocRecord: View {
    let asked: Elicitation.AskedDoc
    let act: ((String) -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label {
                Text(asked.line)
                    .lineLimit(2)
                    .truncationMode(.tail)
            } icon: {
                Image(systemName: "doc.text")
            }
            .foregroundStyle(Color.captionInk)
            if let pending = asked.pending {
                switch asked.state {
                case .writing:
                    TimelineView(.periodic(from: .now, by: 1)) { context in
                        Label {
                            Text(asked.since.map { pending + " · " + Elicitation.AskedDoc.clock(context.date.timeIntervalSince($0)) } ?? pending)
                                .monospacedDigit()
                                .lineLimit(1)
                        } icon: {
                            Image(systemName: "circle.dotted")
                        }
                    }
                    .foregroundStyle(Color.accentColor)
                    .accessibilityIdentifier("askeddoc.writing")
                case .nodoc:
                    Label(pending, systemImage: "exclamationmark.circle")
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(2)
                    fallback
                default:
                    Label(pending, systemImage: "text.bubble")
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                }
            }
        }
        .font(.footnote)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("askeddoc.record")
    }

    @ViewBuilder
    private var fallback: some View {
        if let act, asked.askAgain != nil || asked.answerHere != nil {
            HStack(spacing: 8) {
                if let askAgain = asked.askAgain {
                    Button(askAgain, systemImage: "arrow.clockwise") { act(Elicitation.AskedDoc.askAgainAction) }
                        .buttonStyle(.bordered)
                        .accessibilityIdentifier("askeddoc.askagain")
                }
                if let answerHere = asked.answerHere {
                    Button(answerHere) { act(Elicitation.AskedDoc.answerHereAction) }
                        .buttonStyle(.borderless)
                        .accessibilityIdentifier("askeddoc.answerhere")
                }
            }
            .font(.footnote.weight(.semibold))
            .controlSize(.small)
            .tint(.primary)
            .padding(.leading, 24)
        }
    }
}

struct ElicitationCard: View {
    let question: Elicitation
    let agentName: String
    let blocked: String?
    @Binding var draft: ElicitationDraft
    @Binding var folded: Bool
    var focused: FocusState<String?>.Binding
    var composer = ""
    var askInDoc: (@MainActor () async throws -> Void)?
    let send: @MainActor (String, [Elicitation.Answer]) async throws -> Void
    @State private var sending = false
    @State private var askedDoc = 0
    @ScaledMetric(relativeTo: .subheadline) private var docRing: CGFloat = 32
    @State private var failure: String?
    @State private var bodyHeight: CGFloat = 0
    @State private var armedPage: Int?
    @State private var armToken = 0
    @Environment(\.openURL) private var openURL
    @Environment(\.openDoc) private var openDoc
    @Environment(\.asideEntry) private var asideEntry
    @Environment(\.verticalSizeClass) private var verticalSizeClass
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass

    var body: some View {
        Group {
            if folded {
                bar
            } else {
                card
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("elicitation-card")
        .onAppear { rearm() }
        .onChange(of: folded) {
            if folded { focused.wrappedValue = nil }
            rearm()
        }
    }

    private var card: some View {
        DockCard(top: 6) {
            VStack(alignment: .leading, spacing: 12) {
                if !(verticalSizeClass == .compact && focused.wrappedValue != nil) {
                    VStack(spacing: 6) {
                        Capsule()
                            .fill(Color.faint)
                            .frame(width: 36, height: 5)
                            .frame(maxWidth: .infinity)
                            .accessibilityHidden(true)
                        header
                    }
                    .contentShape(.rect)
                    .gesture(DragGesture(minimumDistance: 12).onEnded { value in
                        if value.translation.height > 24 || value.predictedEndTranslation.height > 120 { setFolded(true) }
                    })
                    .accessibilityElement(children: .contain)
                    .accessibilityIdentifier("question-grab")
                }
                ScrollViewReader { proxy in
                    ScrollView {
                        VStack(alignment: .leading, spacing: 12) {
                            message
                            if question.isURL {
                                link
                            } else {
                                docs
                                fields
                            }
                        }
                        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { bodyHeight = $0 }
                    }
                    .frame(maxHeight: bodyHeight)
                    .scrollBounceBehavior(.basedOnSize)
                    .id(page)
                    .task(id: focused.wrappedValue) {
                        guard let field = focused.wrappedValue else { return }
                        try? await Task.sleep(for: .milliseconds(350))
                        withAnimation { proxy.scrollTo(field, anchor: .bottom) }
                    }
                    .onChange(of: draft.texts) {
                        guard let field = focused.wrappedValue else { return }
                        proxy.scrollTo(field, anchor: .bottom)
                    }
                }
                actions
                if let blocked {
                    Text(blocked)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(2)
                }
                if let failure {
                    Label(failure, systemImage: "exclamationmark.triangle.fill")
                        .font(.footnote)
                        .foregroundStyle(Color.danger)
                }
            }
        }
    }

    private var bar: some View {
        let summary = question.foldSummary(draft, agentName: agentName)
        return Button {
            setFolded(false)
        } label: {
            HStack(spacing: 12) {
                DockBadge(symbol: question.isURL ? "person.badge.key.fill" : "questionmark.bubble.fill")
                VStack(alignment: .leading, spacing: 1) {
                    Text(summary.title)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Color.warningInk)
                    Text(Markdown.inline(summary.detail))
                        .font(.caption)
                        .foregroundStyle(Color.captionInk)
                }
                .lineLimit(1)
                Spacer(minLength: 0)
                foldChevron("chevron.up")
            }
            .padding(.leading, 14)
            .padding(.trailing, 6)
            .frame(minHeight: 56)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background {
                RoundedRectangle(cornerRadius: 20)
                    .fill(Color.surface1)
                    .overlay(RoundedRectangle(cornerRadius: 20).fill(Color.warning.opacity(0.10)))
            }
            .overlay(RoundedRectangle(cornerRadius: 20).strokeBorder(Color.warning.opacity(0.55), lineWidth: 1))
            .contentShape(.rect(cornerRadius: 20))
        }
        .buttonStyle(.plain)
        .keyboardShortcut("q", modifiers: .option)
        .simultaneousGesture(DragGesture(minimumDistance: 12).onEnded { value in
            if value.translation.height < -24 { setFolded(false) }
        })
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(summary.title)
        .accessibilityValue(summary.detail)
        .accessibilityHint("Shows the question")
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("question-bar")
    }

    private func foldChevron(_ symbol: String) -> some View {
        Image(systemName: symbol)
            .font(.footnote.weight(.bold))
            .foregroundStyle(Color.captionInk)
            .frame(width: 30, height: 30)
            .background(Color.surface2, in: .circle)
            .frame(width: 32, height: 44)
            .contentShape(.rect)
    }

    private var foldButton: some View {
        Button {
            setFolded(true)
        } label: {
            foldChevron("chevron.down")
        }
        .buttonStyle(.plain)
        .keyboardShortcut("q", modifiers: .option)
        .fixedSize()
        .layoutPriority(2)
        .accessibilityLabel("Fold")
        .accessibilityHint("Folds the question to one line so you can read the chat")
        .accessibilityIdentifier("question-fold")
    }

    private func setFolded(_ fold: Bool) {
        withAnimation(.snappy) { folded = fold }
    }

    private func rearm() {
        armToken += 1
        let token = armToken
        armedPage = nil
        Task {
            try? await Task.sleep(for: .milliseconds(600))
            if armToken == token { armedPage = page }
        }
    }

    private var header: some View {
        ViewThatFits(in: .horizontal) {
            headerRow(count: true, wraps: false)
            headerRow(count: false, wraps: false)
            headerRow(count: false, wraps: true)
        }
    }

    private func headerRow(count: Bool, wraps: Bool) -> some View {
        HStack(spacing: 8) {
            HStack(spacing: 10) {
                DockBadge(symbol: question.isURL ? "person.badge.key.fill" : "questionmark.bubble.fill")
                Text(question.isURL ? "\(agentName) needs you to sign in" : "\(agentName) is asking")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Color.warningInk)
                    .fixedSize(horizontal: !wraps, vertical: true)
            }
            .contentShape(.rect)
            .onTapGesture { setFolded(true) }
            Spacer(minLength: 0)
            if paged {
                stepper(count: count)
            }
            if let askDoc {
                askDocButton(askDoc)
            }
            foldButton
        }
    }

    private var askDoc: Elicitation.AskDocAction? {
        question.isURL || askInDoc == nil ? nil : question.request.askDoc
    }

    private func askDocButton(_ action: Elicitation.AskDocAction) -> some View {
        let wide = horizontalSizeClass == .regular
        return Button {
            askedDoc += 1
            run { try await askInDoc?() }
        } label: {
            Group {
                if wide {
                    Label(action.label, systemImage: action.glyph)
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(1)
                        .padding(.horizontal, 12)
                        .frame(minHeight: 32)
                        .overlay(Capsule().strokeBorder(Color.accentLine, lineWidth: 1))
                } else {
                    Image(systemName: action.glyph)
                        .font(.subheadline.weight(.semibold))
                        .frame(width: docRing, height: docRing)
                        .overlay(Circle().strokeBorder(Color.accentLine, lineWidth: 1))
                        .frame(minWidth: 44, minHeight: 44)
                }
            }
            .foregroundStyle(Color.accentColor)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .fixedSize()
        .layoutPriority(2)
        .modifier(KeyShortcut(key: action.key))
        .disabled(!enabled || sending)
        .opacity(enabled ? 1 : 0.5)
        .sensoryFeedback(.impact(weight: .light), trigger: askedDoc)
        .accessibilityLabel(action.label)
        .accessibilityHint(action.hint(question.answeredTitles(question.askDocAnswers(draft, composer: composer))))
        .accessibilityIdentifier("elicitation.askdoc")
    }

    private var enabled: Bool {
        blocked == nil
    }

    private var armed: Bool {
        armedPage == page
    }

    private var answerable: Bool {
        enabled && armed && !sending
    }

    private var questions: [Elicitation.Question] {
        question.questions
    }

    private var paged: Bool {
        questions.count > 1
    }

    private var page: Int {
        min(draft.page, max(questions.count - 1, 0))
    }

    private func stepper(count: Bool) -> some View {
        HStack(spacing: 8) {
            HStack(spacing: 6) {
                ForEach(questions.indices, id: \.self) { index in
                    Capsule()
                        .fill(index == page ? Color.primary : Color.faint)
                        .frame(width: index == page ? 18 : 7, height: 7)
                }
            }
            if count {
                Text("\(page + 1) of \(questions.count)")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .fixedSize()
            }
        }
        .fixedSize()
    }

    @ViewBuilder
    private var message: some View {
        if paged {
            Text(Markdown.inline(question.request.message))
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
        } else {
            Text(Markdown.inline(question.request.message))
                .font(.title3.weight(.semibold))
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
        }
    }

    @ViewBuilder
    private var docs: some View {
        if let openDoc {
            ForEach(question.docs) { card in
                DocCardButton(card: card) { openDoc(card.path) }
            }
        }
    }

    @ViewBuilder
    private var link: some View {
        if let url = question.request.url {
            CodeBlock(text: url, lines: 2)
        }
    }

    private var fields: some View {
        let single = question.singleChoice
        return VStack(alignment: .leading, spacing: 12) {
            ForEach(paged ? [questions[page]] : questions) { item in
                let field = item.field
                VStack(alignment: .leading, spacing: 6) {
                    if paged {
                        Text(Markdown.inline(heading(field)))
                            .font(.title3.weight(.semibold))
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                            .padding(.bottom, 6)
                    } else if field.key != single?.key, !field.title.isEmpty || !field.description.isEmpty {
                        Text(heading(field))
                            .font(.footnote.weight(.semibold))
                            .foregroundStyle(Color.captionInk)
                            .textSelection(.enabled)
                    }
                    input(field, single: field.key == single?.key)
                    if let other = item.other {
                        otherRow(other, of: field, single: field.key == single?.key)
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var labels: Elicitation.Labels { question.request.labels }

    private func heading(_ field: Elicitation.Field) -> String {
        field.description.isEmpty || field.type == "text" ? field.label : field.description
    }

    @ViewBuilder
    private func input(_ field: Elicitation.Field, single: Bool, placeholder: String? = nil) -> some View {
        switch field.type {
        case "choice", "multi":
            ForEach(field.options) { option in
                let selected = draft.picks[field.key, default: []].contains(option.value)
                let anchor = AsideAnchor(elicitation: question.id, field: question.request.fields.firstIndex { $0.key == field.key }, option: option.value)
                Button {
                    if single {
                        submit("accept", draft.answers(question.request.fields, picking: option, in: field))
                    } else {
                        draft.toggle(field, option)
                    }
                } label: {
                    ChoiceRow(title: option.label, detail: option.description, symbol: symbol(field, selected: selected, single: single), selected: selected, aside: asideEntry?.mark(anchor))
                }
                .buttonStyle(.plain)
                .disabled(!answerable)
                .accessibilityAddTraits(selected ? .isSelected : [])
                .asideMenu(anchor)
            }
        case "boolean":
            Toggle(field.label, isOn: Binding(get: { draft.toggles[field.key] ?? false }, set: { draft.toggles[field.key] = $0 }))
        default:
            TextField(placeholder ?? (field.type == "text" ? (field.description.isEmpty ? field.label : field.description) : field.label), text: Binding(get: { draft.texts[field.key] ?? "" }, set: { draft.texts[field.key] = $0 }), axis: .vertical)
                .lineLimit(1...4)
                .keyboardType(field.type == "text" ? .default : .decimalPad)
                .focused(focused, equals: field.key)
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(Color.surface2, in: .rect(cornerRadius: 14))
                .id(field.key)
        }
    }

    @ViewBuilder
    private func otherRow(_ other: Elicitation.Field, of field: Elicitation.Field, single: Bool) -> some View {
        let open = draft.opened.contains(other.key)
        Button {
            draft.toggleOther(other)
            focused.wrappedValue = open ? nil : other.key
        } label: {
            ChoiceRow(title: labels.other, symbol: symbol(field, selected: open, single: single), selected: open, muted: true)
        }
        .buttonStyle(.plain)
        .disabled(!answerable)
        .accessibilityAddTraits(open ? .isSelected : [])
        if open {
            input(other, single: false, placeholder: labels.answer)
        }
    }

    private func symbol(_ field: Elicitation.Field, selected: Bool, single: Bool) -> String? {
        single ? nil : ChoiceRow.symbol(multi: field.type == "multi", selected: selected)
    }

    @ViewBuilder
    private var actions: some View {
        if question.isURL {
            VStack(spacing: 10) {
                PrimaryCapsule(title: "Open") {
                    guard let link = question.request.url, let url = URL(string: link), MarkdownLinkPolicy.allows(url) else { return }
                    openURL(url)
                    submit("accept", [])
                }
                PlainCapsule(title: "Decline", tint: Color.danger) { submit("decline", []) }
            }
            .answering(answerable, enabled: enabled)
        } else if paged {
            HStack(spacing: 10) {
                Group {
                    if page == 0 {
                        skip
                    } else {
                        PlainCapsule(title: labels.back, tint: .primary) { turn(to: page - 1) }
                            .disabled(!armed)
                    }
                }
                .frame(maxWidth: 110)
                if page < questions.count - 1 {
                    PrimaryCapsule(title: labels.next) { turn(to: page + 1) }
                        .disabled(!armed)
                } else {
                    sendButton
                }
            }
        } else {
            HStack(spacing: 10) {
                if question.singleChoice == nil || !draft.opened.isEmpty {
                    sendButton
                }
                skip
            }
        }
    }

    private var skip: some View {
        PlainCapsule(title: labels.skip, tint: .primary) { submit("decline", []) }
            .answering(answerable, enabled: enabled)
    }

    private var sendButton: some View {
        let canSend = question.canSend(draft)
        return PrimaryCapsule(title: labels.send) { submit("accept", draft.answers(question.request.fields)) }
            .answering(answerable && canSend, enabled: enabled && canSend)
    }

    private func turn(to target: Int) {
        focused.wrappedValue = nil
        draft.page = target
        rearm()
    }

    private func submit(_ action: String, _ answers: [Elicitation.Answer]) {
        run { try await send(action, answers) }
    }

    private func run(_ work: @escaping @MainActor () async throws -> Void) {
        sending = true
        failure = nil
        Task {
            do {
                try await work()
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
                sending = false
            }
        }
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

struct HeldCallBlock: View {
    let call: ToolCall
    @Environment(\.openSession) private var openSession

    var body: some View {
        if let block = call.gate {
            VStack(alignment: .leading, spacing: 8) {
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    Image(systemName: "checkmark.shield")
                        .foregroundStyle(block.neutral ? AnyShapeStyle(Color.captionInk) : AnyShapeStyle(.tint))
                        .frame(width: 20)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(block.title ?? "")
                            .font(.callout.weight(.semibold))
                        if let caption = block.caption?.nilIfEmpty {
                            Text(caption)
                                .font(.footnote)
                                .foregroundStyle(Color.captionInk)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                if block.input?.isEmpty == false || block.tool?.isEmpty == false {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        if let tool = block.tool?.nilIfEmpty {
                            Text(tool)
                                .font(.caption)
                                .foregroundStyle(Color.captionInk)
                        }
                        Text(block.input ?? "")
                            .font(.mono(.footnote))
                            .lineLimit(3)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .background(Color.surface2, in: .rect(cornerRadius: 8))
                }
                ForEach(Array(block.lines.enumerated()), id: \.offset) { index, line in
                    lineRow(line, index: index, neutral: block.neutral)
                }
                if let note = block.note?.nilIfEmpty {
                    Text(note)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.surface1, in: .rect(cornerRadius: 16))
            .overlay {
                if block.neutral {
                    RoundedRectangle(cornerRadius: 16).strokeBorder(Color.border, lineWidth: 1)
                } else {
                    RoundedRectangle(cornerRadius: 16).strokeBorder(Color.accentLineSoft, lineWidth: 1.5)
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("held." + call.id)
        }
    }

    @ViewBuilder
    private func lineRow(_ line: CallBlock.Line, index: Int, neutral: Bool) -> some View {
        if let review = line.review?.nilIfEmpty, let openSession {
            Button { openSession(review) } label: {
                lineLabel(line, neutral: neutral, opens: true)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("held.line.\(index)")
            .accessibilityHint("Opens the review")
        } else {
            lineLabel(line, neutral: neutral, opens: false)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("held.line.\(index)")
        }
    }

    private func lineLabel(_ line: CallBlock.Line, neutral: Bool, opens: Bool) -> some View {
        HStack(spacing: 8) {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) {
                    lineText(line, lineLimit: 1)
                    state(line, neutral: neutral)
                    Spacer(minLength: 0)
                }
                VStack(alignment: .leading, spacing: 2) {
                    lineText(line, lineLimit: 2)
                    state(line, neutral: neutral)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            if opens {
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.captionInk)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .background(Color.surface2, in: .rect(cornerRadius: 10))
        .contentShape(.rect(cornerRadius: 10))
    }

    private func lineText(_ line: CallBlock.Line, lineLimit: Int) -> some View {
        Text(line.text)
            .font(.footnote)
            .foregroundStyle(Color.primary)
            .lineLimit(lineLimit)
    }

    @ViewBuilder
    private func state(_ line: CallBlock.Line, neutral: Bool) -> some View {
        if let state = line.state?.nilIfEmpty {
            Text(state)
                .font(.footnote)
                .foregroundStyle(neutral ? AnyShapeStyle(Color.captionInk) : AnyShapeStyle(.tint))
                .lineLimit(1)
        }
    }
}

struct GateMessageBubble: View {
    let message: GateMessage

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(Array(message.groups.enumerated()), id: \.offset) { _, group in
                Label(group.title, systemImage: "checkmark.shield")
                    .font(.footnote)
                    .foregroundStyle(message.captionTitle ? AnyShapeStyle(Color.captionInk) : AnyShapeStyle(.tint))
                ForEach(Array(group.findings.enumerated()), id: \.offset) { _, finding in
                    Text("· " + finding)
                        .font(.subheadline)
                }
                if !group.deferred.isEmpty {
                    Text("Not blocking:")
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                    ForEach(Array(group.deferred.enumerated()), id: \.offset) { _, item in
                        Text("· " + item)
                            .font(.subheadline)
                    }
                }
            }
            if !message.tail.isEmpty {
                Text(message.tail)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
        }
        .textSelection(.enabled)
        .fixedSize(horizontal: false, vertical: true)
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .background(Color.surface1, in: .rect(cornerRadius: 20))
        .frame(maxWidth: .infinity, alignment: .trailing)
        .padding(.leading, 48)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("gateMessage")
    }
}

struct PermissionNote: View {
    let text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Divider()
            Label(text, systemImage: "info.circle")
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}
