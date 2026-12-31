import Charts
import SwiftUI

import ClubmateDocument
import ClubmateShared
import CompanionKit

struct DiffLinesNode: View {
    let node: SDUINode
    @State private var expanded = false
    @Environment(\.sduiInset) private var inset

    var body: some View {
        let rows = DiffLine.rows(node.diffLines(), fold: node.diffFolds() && !expanded)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                switch row {
                case .line(let line):
                    Text(sign(line.kind) + " " + (line.text.isEmpty ? " " : line.text))
                        .font(.mono(.caption))
                        .foregroundStyle(line.kind == .context ? Color.captionInk : .primary)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 2)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(tint(line.kind), in: Rectangle())
                case .unchanged(let count):
                    Button { Motion.disclose { expanded = true } } label: {
                        Text("  \(count) unchanged \(count == 1 ? "line" : "lines")")
                            .font(.mono(.caption))
                            .foregroundStyle(Color.captionInk)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 2)
                            .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)
                            .contentShape(.rect)
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .textSelection(.enabled)
        .padding(.vertical, 6)
        .background(Color.surface1, in: .rect(cornerRadius: 12))
        .clipShape(.rect(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Color.border, lineWidth: 1))
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, inset)
    }

    private func sign(_ kind: DiffLine.Kind) -> String {
        switch kind {
        case .added: "+"
        case .removed: "−"
        default: " "
        }
    }

    private func tint(_ kind: DiffLine.Kind) -> Color {
        switch kind {
        case .added: Color.success.opacity(0.13)
        case .removed: Color.danger.opacity(0.13)
        default: .clear
        }
    }
}

struct TextNode: View {
    let node: SDUINode
    @State private var expanded = false
    @Environment(\.sduiInset) private var inset
    @Environment(\.sduiFlush) private var flush
    @Environment(DecisionDesk.self) private var desk: DecisionDesk?

    private var text: String { node.string("text") ?? "" }

    private var lines: Int? {
        node.props["lines"]?.numberValue.flatMap { Int(exactly: $0) }.flatMap { $0 >= 1 ? min($0, 50) : nil }
    }

    private var clamped: Bool {
        guard let lines, lines > 1 else { return false }
        return text.split(whereSeparator: \.isNewline).count > lines || text.count > lines * 45
    }

    private var font: Font {
        switch node.string("style") {
        case "muted": .subheadline
        case "title": .title3.weight(.semibold)
        case "strong": .body.weight(.semibold)
        case "mono", "block": .mono(.callout)
        case "heading": .title2.bold()
        case "secondary": .callout
        case "caption": .footnote
        default: .body
        }
    }

    private var color: Color {
        Color.tone(node.string("tone")) ?? (["muted", "caption"].contains(node.string("style")) ? Color.captionInk : .primary)
    }

    var body: some View {
        if flush { FlushText(node: node) } else { block }
    }

    private var block: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(text)
                .font(font)
                .foregroundStyle(color)
                .lineLimit(expanded ? nil : lines)
                .truncationMode(.tail)
                .textSelection(.enabled)
                .modifier(TitleInText(title: node.string("style") == "title" ? text : nil))
                .padding(node.string("style") == "block" ? desk == nil ? 10 : 16 : 0)
                .frame(maxWidth: node.string("style") == "block" ? .infinity : nil, alignment: .leading)
                .background(node.string("style") == "block" ? desk == nil ? Color.raisedGround : .surface1 : .clear, in: .rect(cornerRadius: desk == nil ? 8 : 22))
            if clamped {
                Button(expanded ? "Show less" : "Show all") { Motion.disclose { expanded.toggle() } }
                    .font(.footnote.weight(.semibold))
                    .frame(minHeight: 32)
            }
        }
        .frame(maxWidth: inset > 0 ? .infinity : nil, alignment: .leading)
        .padding(.horizontal, inset)
    }
}

struct DividerNode: View {
    @Environment(\.sduiInset) private var inset

    var body: some View {
        Divider()
            .padding(.horizontal, inset)
    }
}

struct BadgeNode: View {
    let node: SDUINode

    var body: some View {
        BadgeView(text: node.string("text") ?? "", tone: node.string("tone"))
    }
}

struct BadgeView: View {
    let text: String
    let tone: String?

    var body: some View {
        Text(text)
            .font(.caption.weight(.semibold))
            .monospacedDigit()
            .lineLimit(1)
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .foregroundStyle(Color.tone(tone) ?? Color.captionInk)
            .background(Color.toneFill(tone)?.opacity(0.15) ?? Color.surface2, in: .capsule)
            .fixedSize()
    }
}

struct IconNode: View {
    let node: SDUINode
    @Environment(\.sduiFlush) private var flush

    var body: some View {
        Image(systemName: node.string("name") ?? "questionmark")
            .font(flush ? .subheadline : nil)
            .foregroundStyle(Color.tone(node.string("tone")) ?? (flush ? .primary : Color.captionInk))
            .frame(width: flush ? FlushStack.icon : nil)
    }
}

struct MarkdownNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.sduiInset) private var inset
    @Environment(\.sduiQuote) private var quote

    var body: some View {
        Group {
            if quote {
                MarkdownView(text: node.string("text") ?? "", taskLinks: node.taskLinks, cardLinks: node.cardLinks, style: .callout)
                    .font(.callout)
            } else if let lines = node.props["lines"]?.numberValue {
                ClampedMarkdown(text: node.string("text") ?? "", taskLinks: node.taskLinks, cardLinks: node.cardLinks, lines: lines)
            } else {
                MarkdownView(text: node.string("text") ?? "", taskLinks: node.taskLinks, cardLinks: node.cardLinks)
            }
        }
        .padding(.horizontal, inset)
        .environment(\.openTask, opener { $0 })
        .environment(\.openCard, opener { MarkdownCardLink.path + $0 })
    }

    private func opener(_ target: @escaping (String) -> String) -> Opener {
        Opener(key: "\(context.slot)/\(node.id ?? "")") { [node, context] link in
            context.run { await $0.fire(node, .named("openDoc", .string(target(link)))) }
        }
    }
}

private struct ClampedMarkdown: View {
    let text: String
    let taskLinks: [String: String]
    let cardLinks: [String: CardLink]
    let lines: Double
    @State private var expanded = false
    @State private var full: CGFloat = 0
    @ScaledMetric(relativeTo: .body) private var lineHeight: CGFloat = 22

    private var limit: CGFloat { lineHeight * CGFloat(lines) }
    private var long: Bool { full > limit + lineHeight }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            MarkdownView(text: text, taskLinks: taskLinks, cardLinks: cardLinks)
                .fixedSize(horizontal: false, vertical: true)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { full = $0 }
                .frame(height: long && !expanded ? limit : nil, alignment: .top)
                .clipped()
            if long {
                Button(expanded ? "Show less" : "Show all") { Motion.disclose { expanded.toggle() } }
                    .font(.footnote.weight(.semibold))
                    .frame(minHeight: 32)
            }
        }
    }
}

struct SDUIDiff: View {
    let text: String
    var limit = 12
    @State private var full = false

    var body: some View {
        let files = DiffCache.parse(text).files
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(files.enumerated()), id: \.offset) { _, file in
                lines(file, limit: limit)
            }
            if files.contains(where: { $0.lines.count > limit }) {
                Button("Full diff") { full = true }
                    .font(.footnote.weight(.semibold))
                    .frame(minHeight: 32)
            }
        }
        .sheet(isPresented: $full) {
            NavigationStack {
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) {
                        ForEach(Array(files.enumerated()), id: \.offset) { _, file in
                            lines(file, limit: Int.max)
                        }
                    }
                    .padding()
                }
                .navigationTitle("Diff")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { full = false }
                    }
                }
            }
        }
    }

    private func lines(_ file: DiffFile, limit: Int) -> some View {
        DiffView(fileName: file.path ?? "Diff", lines: file.lines.map { DiffLine(text: $0.text, kind: $0.kind) }, limit: limit)
    }

    static func changes(_ text: String) -> (added: Int, removed: Int) {
        DiffCache.parse(text).changes
    }
}

struct DocumentNode: View {
    let node: SDUINode
    let context: SDUIContext
    var header: AnyView?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openURL) private var openURL
    @Environment(\.sduiInScroll) private var inScroll
    @Environment(\.sduiInset) private var inset
    @Environment(\.sduiPage) private var page
    @Environment(\.documentReading) private var reading
    @Environment(\.documentHeld) private var held
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.readingView) private var readingView
    @State private var figure: DocumentFigure?

    private var fit: Bool { node.string("size") == "fit" }

    private var content: DocumentContent {
        DocumentContent(path: node.string("path") ?? "", html: node.string("html") ?? "", rev: Int(node.props["rev"]?.numberValue ?? 0), anchor: node.string("anchor"), kind: node.string("kind") == "artifact" ? .artifact : .markdown, remote: !(node.bool("offline") ?? false))
    }

    private func pageContent(_ page: SDUIPage) -> DocumentContent {
        let content = content
        guard content.kind == .markdown else { return content }
        return DocumentContent(path: content.path, html: page.dropTitle(content.html), rev: content.rev, anchor: content.anchor, kind: content.kind, remote: content.remote)
    }

    private var pad: Bool { PadLayout.on(sizeClass) }

    /// A document that is as high as its text lies on the page and has no ground of its own.
    private var plainTheme: DocumentTheme {
        var theme = DocumentTheme.system(dark: scheme == .dark)
        if fit { theme.background = "transparent" }
        return theme
    }

    private var pageTheme: DocumentTheme {
        var theme = DocumentTheme.phone(dark: scheme == .dark)
        theme.top = 0
        if pad {
            theme.inset = PadLayout.margin
            theme.column = PadLayout.measure
            if !readingView, PadLayout.hasAside(node.string("html")) { theme.aside = PadLayout.aside }
        }
        return theme
    }

    var body: some View {
        if page != nil, !fit, !inScroll, held {
            Color.clear
        } else if let page, !fit, !inScroll {
            DocumentWebView(content: pageContent(page), theme: pageTheme, size: .fill, find: page.find, header: header, onScroll: reading.map { reading in { reading.scroll(to: $0) } }, warm: true, onEnlarge: { figure = $0 }, menuItem: context.askPersonItem(node), onLink: follow)
                .frame(maxWidth: sizeClass == .regular && !pad ? 680 : .infinity, maxHeight: .infinity)
                .frame(maxWidth: .infinity)
                .ignoresSafeArea(.container, edges: [.top, .bottom])
                .navigationDestination(item: $figure) { FigureScreen(figure: $0) }
        } else {
            DocumentWebView(content: content, theme: plainTheme, size: fit ? .fit : .fill, menuItem: context.askPersonItem(node), onLink: follow)
                .frame(maxWidth: .infinity)
                .frame(height: !fit && inScroll ? 480 : nil)
                .frame(maxHeight: fit || inScroll ? nil : .infinity)
                .padding(.horizontal, fit ? inset : 0)
        }
    }

    private func follow(_ link: DocumentLink) {
        switch link {
        case .doc(let path, let anchor):
            context.run { await $0.fire(node, .named("openDoc", .string(anchor.map { "\(path)#\($0)" } ?? path))) }
        case .file(let path):
            context.run { await $0.fire(node, .named("openFile", .string(path))) }
        case .external(let url):
            openURL(url)
        case .anchor, .ignore:
            break
        }
    }
}

struct SparklineNode: View {
    let node: SDUINode
    @Environment(\.sduiInset) private var inset

    var body: some View {
        if let spark = node.spark() {
            if let height = node.sparklineHeight() {
                SparkChart(spark: spark)
                    .frame(maxWidth: .infinity)
                    .frame(height: height)
                    .padding(.horizontal, inset)
            } else {
                SparkChart(spark: spark)
                    .frame(width: 60, height: 16)
            }
        }
    }
}

struct ProgressNode: View {
    let node: SDUINode
    @Environment(\.sduiInset) private var inset

    var body: some View {
        let total = node.props["total"]?.numberValue ?? 0
        let value = node.props["value"]?.numberValue ?? 0
        ProgressView(value: total > 0 ? min(max(value, 0), total) : 0, total: max(total, 1))
            .tint(Color.toneFill(node.string("tone")) ?? (node.string("tone") == "neutral" ? .secondary : .accentColor))
            .frame(minWidth: 44)
            .padding(.horizontal, inset)
            .accessibilityValue("\(value.formatted()) of \(total.formatted())")
    }
}

struct SparkChart: View {
    let spark: SDUISpark
    var tint: Color = .accentColor

    var body: some View {
        Chart(Array(spark.values.enumerated()), id: \.offset) { index, value in
            LineMark(x: .value("Sample", index), y: .value("Value", min(max(value, 0), spark.max)))
                .interpolationMethod(.monotone)
        }
        .chartXAxis(.hidden)
        .chartYAxis(.hidden)
        .chartLegend(.hidden)
        .chartYScale(domain: 0...spark.max)
        .foregroundStyle(tint)
        .accessibilityHidden(true)
    }
}

struct HeaderNode: View {
    @Environment(\.hideChatHeader) private var hideChatHeader
    let node: SDUINode
    let context: SDUIContext
    @State private var confirming: SDUINode?
    @Environment(\.sduiInset) private var inset
    @Environment(\.sduiForm) private var form
    @Environment(\.showIn) private var showIn
    @Environment(\.sduiPage) private var page
    @Environment(\.sectionLine) private var sectionLine
    @Environment(\.chatSeat) private var seat
    @Environment(\.chatStop) private var stop

    var body: some View {
        if hideChatHeader && node.isPageHeader {
            EmptyView()
        } else if let page, node.isPageHeader {
            pageHeader(page)
                .modifier(PageHeaderBar(node: node, context: context, find: nil))
        } else if WaysHeader.fits(node) {
            WaysHeader(node: node, context: context)
        } else if seat != nil, node.headerMaterials != nil {
            VStack(spacing: 0) {
                let used = ChatContextLine.fits(node)
                SessionRows(header: node, context: context, border: !used)
                if used { ChatContextLine(header: node, context: context) }
            }
        } else if seat != nil, ChatContextLine.fits(node) {
            VStack(spacing: 8) {
                standard
                ChatContextLine(header: node, context: context)
            }
        } else {
            standard
        }
    }

    @ViewBuilder
    private func pageHeader(_ page: SDUIPage) -> some View {
        let inline = PageHeaderInline(node: node, page: page, sectionLine: sectionLine, inset: inset)
        if inline.isEmpty {
            Color.clear.frame(height: 0)
        } else {
            inline
        }
    }

    @ViewBuilder
    private var standard: some View {
        let split = node.headerOverflow()
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                if let icon = node.string("icon") {
                    Image(systemName: icon)
                        .font(.title3)
                        .foregroundStyle(Color.tone(node.headerStatusTone) ?? Color.captionInk)
                }
                title
                Spacer(minLength: 4)
                if !split.more.isEmpty || showIn != nil {
                    Menu {
                        ShowInButton()
                        HeaderMenuItems(buttons: split.more, press: press)
                    } label: {
                        Image(systemName: "ellipsis")
                            .font(.body.weight(.semibold))
                            .frame(width: 44, height: 44)
                            .contentShape(.rect)
                    }
                    .tint(Color.captionInk)
                    .accessibilityLabel("More Actions")
                }
            }
            let badges = node.headerBadges()
            if !badges.isEmpty {
                FlowLayout(spacing: 6) {
                    ForEach(Array(badges.enumerated()), id: \.offset) { _, badge in
                        BadgeView(text: badge.text, tone: badge.tone)
                    }
                }
            }
            if let meta = node.string("meta"), !meta.isEmpty {
                Text(meta)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            if let error = node.string("error"), !error.isEmpty, form != nil {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(Color.dangerInk)
            }
            if let field = node.headerField, field.node.string("search") == nil {
                SDUINodeView(node: field.node, context: context)
            }
            let bar = split.shown.filter { seat == nil || $0.id != ChatContextLine.handoff(node)?.id } + (node.headerStop.map { [$0] } ?? []) + (node.headerCorner.map { [$0] } ?? [])
            let beforeStop = bar.first { ["asideFull", "asideBeside"].contains($0.node.string("action")) }?.id
            if !bar.isEmpty {
                FlowLayout(spacing: 8) {
                    ForEach(bar) { child in
                        if child.id == beforeStop { stopButton }
                        SDUINodeView(node: child.node, context: context)
                    }
                    if beforeStop == nil { stopButton }
                }
            } else {
                stopButton
            }
        }
        .environment(\.sduiInset, 0)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, inset)
        .modifier(HeaderConfirm(button: $confirming, context: context, form: form))
    }

    @ViewBuilder
    private var stopButton: some View {
        if let stop { ChatStopButton(stop: stop) }
    }

    @ViewBuilder
    private var title: some View {
        if let field = node.string("field"), !field.isEmpty, let form {
            HeaderTitleField(title: node.string("title") ?? "", field: field, form: form, error: node.string("error"))
                .disabled(node.bool("disabled") == true)
        } else {
            Text(node.string("title") ?? "")
                .font(.title2.weight(.bold))
                // The node does not say who wrote the title: ours needs the room, a user's stays short.
                .lineLimit(3)
                .modifier(TitleInText(title: node.string("title")))
        }
    }

    private func press(_ button: SDUINode) {
        if button.confirmation() != nil { confirming = button } else { SDUIPress.run(button, context: context, form: form) }
    }
}

private struct HeaderTitleField: View {
    let title: String
    let field: String
    let form: SDUIFormState
    let error: String?
    @State private var text = ""
    @FocusState private var focused: Bool

    var body: some View {
        TextField("Title", text: Binding(get: { text }, set: { value in
            text = value.split(whereSeparator: \.isNewline).joined(separator: " ")
            form.values[field] = .string(text)
            form.typed(nil)
            if value.contains(where: \.isNewline) {
                focused = false
                if !form.autosave { form.submit() }
            }
        }), axis: .vertical)
            .font(.title2.weight(.bold))
            .lineLimit(1...3)
            .focused($focused)
            .submitLabel(.done)
            .onChange(of: focused) { _, now in if !now { form.flush() } }
            .onChange(of: title, initial: true) { _, value in
                if focused { return }
                text = value
                form.values[field] = .string(value)
            }
    }
}

/// A line of short units of ours, such as "At usage limit · back 04:00". When it is too wide, it breaks between the units and drops the dot there.
struct UnitLine: View {
    let text: String

    var body: some View {
        ViewThatFits(in: .horizontal) {
            Text(text).lineLimit(1)
            FlowLayout(spacing: 10, rowSpacing: 2) {
                ForEach(Array(text.components(separatedBy: " · ").enumerated()), id: \.offset) { _, unit in
                    Text(unit).multilineTextAlignment(.leading)
                }
            }
        }
    }
}

extension View {
    /// Words that Clubmate writes: every line they need at the width they get.
    func wholeText() -> some View {
        lineLimit(nil).fixedSize(horizontal: false, vertical: true)
    }
}

struct EmptyNode: View {
    let node: SDUINode
    let context: SDUIContext
    @ScaledMetric private var columnWidth: CGFloat = 240

    var body: some View {
        let text = node.string("text") ?? ""
        let title = node.string("title")
        ContentUnavailableView {
            if node.bool("loading") == true {
                VStack(spacing: 12) {
                    ProgressView()
                    Text(title ?? text)
                }
            } else if let icon = node.string("icon") {
                Label(title ?? text, systemImage: icon)
            } else {
                Text(title ?? text)
            }
        } description: {
            VStack(spacing: 8) {
                if title != nil { Text(text) }
                if let hint = node.string("hint"), !hint.isEmpty {
                    Text(hint)
                        .font(.mono(.footnote))
                        .foregroundStyle(Color.captionInk)
                }
            }
        } actions: {
            VStack(spacing: 12) {
                SDUIChildren(node: node, context: context)
                    .environment(\.sduiInset, 0)
                    .environment(\.sduiInScroll, true)
                    .frame(maxWidth: node.children.first?.string("direction") == "vertical" ? columnWidth : nil)
                if let note = node.string("note"), !note.isEmpty {
                    Text(note)
                        .font(.footnote)
                        .foregroundStyle(Color.tone(node.string("noteTone")) ?? Color.captionInk)
                        .multilineTextAlignment(.center)
                }
            }
        }
    }
}
