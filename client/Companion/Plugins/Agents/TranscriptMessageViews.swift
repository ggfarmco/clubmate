import SwiftUI

import CompanionKit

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
        .readingColumn(.trailing)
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
        .readingColumn(.trailing)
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
        .readsInColumn()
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
                    .readingColumn(.leading)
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
        .readingColumn(.trailing)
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
