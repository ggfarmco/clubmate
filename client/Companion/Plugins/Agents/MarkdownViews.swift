import SwiftUI

import ClubmateDocument
import CompanionKit

struct MarkdownView: View {
    let blocks: [MarkdownBlock]
    var docLinks: [String: String] = [:]
    var imageLinks: [String: String] = [:]
    var taskLinks: [String: String] = [:]
    var cardLinks: [String: CardLink] = [:]
    var style: Font.TextStyle = .body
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

    init(text: String, docLinks: [String: String] = [:], imageLinks: [String: String] = [:], taskLinks: [String: String] = [:], cardLinks: [String: CardLink] = [:], style: Font.TextStyle = .body) {
        blocks = MarkdownCache.blocks(text)
        self.docLinks = docLinks
        self.imageLinks = imageLinks
        self.taskLinks = taskLinks
        self.cardLinks = cardLinks
        self.style = style
    }

    private func inline(_ text: String) -> AttributedString {
        MarkdownCache.inline(text, docLinks: docLinks, imageLinks: openImage == nil ? [:] : imageLinks, taskLinks: openTask == nil ? [:] : taskLinks, cardLinks: openCard == nil ? [:] : cardLinks).monoCode(style)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                switch block {
                case .heading(let level, let text):
                    Text(inline(text))
                        .font(level <= 1 ? .title2.bold() : level == 2 ? .title3.bold() : .headline)
                        .proseColumn()
                case .paragraph(let text):
                    Text(inline(text))
                        .proseColumn()
                case .list(let items):
                    VStack(alignment: .leading, spacing: 4) {
                        ForEach(Array(items.enumerated()), id: \.offset) { _, item in
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                Text(item.marker)
                                    .font(.system(style))
                                    .monospacedDigit()
                                    .foregroundStyle(.primary)
                                Text(inline(item.text))
                            }
                            .padding(.leading, CGFloat(item.depth) * 16)
                        }
                    }
                    .proseColumn()
                case .quote(let text):
                    Text(inline(text))
                        .foregroundStyle(Color.captionInk)
                        .padding(.leading, 12)
                        .overlay(alignment: .leading) {
                            Capsule().fill(Color.chipFill).frame(width: 3)
                        }
                        .proseColumn()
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
    @Environment(\.proseColumn) private var proseColumn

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
        CappedWidth(cap: proseColumn == nil ? 240 : 420) {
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
            .padding(.vertical, Self.inset)
    }

    private static let inset: CGFloat = 10

    /// As tall as the block from its top to the end of its first line.
    static var firstLine: some View {
        Text(verbatim: "X").font(.mono(.callout)).lineLimit(1).fixedSize().padding(.top, inset)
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
