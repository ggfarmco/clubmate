import AppKit
import SwiftUI

import ClubmateDocument
import ClubmateKit

extension Theme {
    func inlineMarkdown(_ text: String, links: ProseLinks = ProseLinks()) -> AttributedString {
        var content = Markdown.inline(text, docLinks: links.docs, imageLinks: links.images, taskLinks: links.tasks, cardLinks: links.cards, codeLinks: links.code)
        for run in content.runs where run.inlinePresentationIntent?.contains(.code) == true {
            content[run.range].font = mono
            content[run.range].backgroundColor = pressed
        }
        return content
    }
}

extension View {
    func safeLinks(openDoc: ((String) -> Void)? = nil) -> some View {
        environment(\.openURL, OpenURLAction { url in
            if let openDoc, let target = MarkdownDocLink.target(url) {
                openDoc(target)
                return .handled
            }
            return MarkdownLinkPolicy.allows(url) ? .systemAction : .discarded
        })
    }
}

struct ProseLinks: Hashable {
    var docs: [String: String] = [:]
    var images: [String: String] = [:]
    var tasks: [String: String] = [:]
    var cards: [String: CardLink] = [:]
    var code: [String: CodeLink] = [:]
}

enum ProseReading: Hashable {
    case open
    case column(inset: CGFloat)

    static let column = ProseReading.column(inset: 0)
}

struct MarkdownText: View, Equatable {
    let text: String
    var muted = false
    var reading: ProseReading = .open
    var links = ProseLinks()
    var openDoc: ((String) -> Void)?
    var openImage: ((String) -> Void)?
    var openCode: ((CodeLink) -> Void)?

    nonisolated static func == (lhs: MarkdownText, rhs: MarkdownText) -> Bool {
        lhs.text == rhs.text && lhs.muted == rhs.muted && lhs.reading == rhs.reading && lhs.links == rhs.links
    }

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            ForEach(Array(ProseStore.sections(text).enumerated()), id: \.offset) { _, section in
                switch section {
                case .prose(let blocks):
                    ProseText(content: ProseStore.content(blocks, muted: muted, reading: reading, links: links, theme: theme), linkColor: NSColor(theme.accent), openDoc: openDoc, openImage: openImage, openCode: openCode)
                case .code(let language, let text):
                    CodeBlock(language: language, text: text)
                case .mermaid(let source):
                    MermaidBlock(source: source)
                }
            }
        }
    }
}

enum MarkdownSection: Sendable {
    case prose([MarkdownBlock])
    case code(language: String, text: String)
    case mermaid(String)

    static func split(_ blocks: [MarkdownBlock]) -> [MarkdownSection] {
        var sections: [MarkdownSection] = []
        var prose: [MarkdownBlock] = []
        for block in blocks {
            if case .code(let language, let text) = block {
                if !prose.isEmpty { sections.append(.prose(prose)) }
                prose = []
                sections.append(.code(language: language, text: text))
            } else if case .mermaid(let source) = block {
                if !prose.isEmpty { sections.append(.prose(prose)) }
                prose = []
                sections.append(.mermaid(source))
            } else {
                prose.append(block)
            }
        }
        if !prose.isEmpty { sections.append(.prose(prose)) }
        return sections
    }
}

enum ProseStore {
    static let limit = 16 << 20

    private struct Piece: Hashable {
        let block: MarkdownBlock
        let first: Bool
        let muted: Bool
        let reading: ProseReading
        let links: ProseLinks
        let theme: String
    }

    private struct Content: Hashable {
        let blocks: [MarkdownBlock]
        let muted: Bool
        let reading: ProseReading
        let links: ProseLinks
        let theme: String
    }

    private struct Fit: Hashable {
        let content: ObjectIdentifier
        let width: CGFloat
        let finite: Bool
    }

    private struct State {
        var sections: [String: [MarkdownSection]] = [:]
        var pieces: [Piece: NSAttributedString] = [:]
        var contents: [Content: NSAttributedString] = [:]
        var fits: [Fit: CGSize] = [:]
        var held: Set<ObjectIdentifier> = []
        var bytes = 0

        mutating func spend(_ count: Int) {
            bytes += count
            if bytes > ProseStore.limit { self = State() }
        }
    }

    private static let lock = NSLock()
    nonisolated(unsafe) private static var state = State()

    private static func locked<T>(_ work: (inout State) -> T) -> T {
        lock.lock()
        defer { lock.unlock() }
        return work(&state)
    }

    static func sections(_ text: String) -> [MarkdownSection] {
        if let sections = locked({ $0.sections[text] }) { return sections }
        let sections = MarkdownSection.split(Markdown.blocks(text))
        locked {
            $0.spend(text.utf8.count * 2)
            $0.sections[text] = sections
        }
        return sections
    }

    static func plain(_ text: String) -> Bool {
        sections(text).allSatisfy { section in
            guard case .prose(let blocks) = section else { return false }
            return blocks.allSatisfy { if case .paragraph = $0 { true } else { false } }
        }
    }

    static func content(_ blocks: [MarkdownBlock], muted: Bool, reading: ProseReading, links: ProseLinks, theme: Theme) -> NSAttributedString {
        let key = Content(blocks: blocks, muted: muted, reading: reading, links: links, theme: theme.proseKey)
        if let content = locked({ $0.contents[key] }) { return content }
        let content = NSAttributedString(attributedString: theme.prose(blocks, muted: muted, reading: reading, links: links))
        return locked {
            if let raced = $0.contents[key] { return raced }
            $0.spend(content.length * 8)
            $0.contents[key] = content
            $0.held.insert(ObjectIdentifier(content))
            return content
        }
    }

    fileprivate static func piece(_ block: MarkdownBlock, first: Bool, muted: Bool, reading: ProseReading, links: ProseLinks, theme: String, make: () -> NSAttributedString) -> NSAttributedString {
        let key = Piece(block: block, first: first, muted: muted, reading: reading, links: links, theme: theme)
        if let piece = locked({ $0.pieces[key] }) { return piece }
        let piece = make()
        locked {
            $0.spend(piece.length * 8)
            $0.pieces[key] = piece
        }
        return piece
    }

    static func fit(_ content: NSAttributedString, width: CGFloat, finite: Bool) -> CGSize? {
        locked { $0.fits[Fit(content: ObjectIdentifier(content), width: width, finite: finite)] }
    }

    static func keep(_ size: CGSize, for content: NSAttributedString, width: CGFloat, finite: Bool) {
        locked {
            guard $0.held.contains(ObjectIdentifier(content)) else { return }
            $0.fits[Fit(content: ObjectIdentifier(content), width: width, finite: finite)] = size
        }
    }

    static func measure(_ content: NSAttributedString, width: CGFloat) -> CGSize {
        if let size = fit(content, width: width, finite: true) { return size }
        let storage = NSTextStorage(attributedString: content)
        let layout = NSLayoutManager()
        layout.backgroundLayoutEnabled = false
        let container = NSTextContainer(size: NSSize(width: width, height: .greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        layout.addTextContainer(container)
        storage.addLayoutManager(layout)
        let size = fitted(container, layout, width: width, finite: true)
        keep(size, for: content, width: width, finite: true)
        return size
    }

    static func fitted(_ container: NSTextContainer, _ layout: NSLayoutManager, width: CGFloat, finite: Bool) -> CGSize {
        let used = layOut(container, layout, width: width)
        let fitted = ceil(used.width)
        guard fitted < width else { return CGSize(width: width, height: ceil(used.height)) }
        let narrow = layOut(container, layout, width: fitted)
        if ceil(narrow.height) == ceil(used.height) || !finite { return CGSize(width: fitted, height: ceil(narrow.height)) }
        layOut(container, layout, width: width)
        return CGSize(width: width, height: ceil(used.height))
    }

    @discardableResult
    private static func layOut(_ container: NSTextContainer, _ layout: NSLayoutManager, width: CGFloat) -> NSRect {
        container.containerSize = NSSize(width: width, height: .greatestFiniteMagnitude)
        layout.ensureLayout(for: container)
        return layout.usedRect(for: container)
    }
}

extension Theme {
    var proseKey: String {
        [fontFamily ?? "", interfaceFamily, fallbackFamily, "\(uiSize)", foregroundHex, backgroundHex].joined(separator: "\u{1}")
    }

    func prose(_ blocks: [MarkdownBlock], muted: Bool, reading: ProseReading, links: ProseLinks = ProseLinks()) -> NSAttributedString {
        let result = NSMutableAttributedString()
        let body = nsFont(size: uiSize, bold: false)
        let theme = proseKey
        for (index, block) in blocks.enumerated() {
            if index > 0 { result.append(NSAttributedString(string: "\n", attributes: [.font: body])) }
            result.append(ProseStore.piece(block, first: index == 0, muted: muted, reading: reading, links: links, theme: theme) { prose(block, gap: index == 0 ? 0 : spacing.l, muted: muted, tail: tail(reading), links: links) })
        }
        return result
    }

    private func prose(_ block: MarkdownBlock, gap: CGFloat, muted: Bool, tail: CGFloat, links: ProseLinks) -> NSAttributedString {
        let result = NSMutableAttributedString()
        let body = nsFont(size: uiSize, bold: false)
        let color = NSColor(muted ? self.muted : foreground)
        switch block {
        case .heading(let level, let text):
            let font = level <= 2 ? nsFont(size: uiSize + 1, bold: true) : nsFont(size: uiSize, bold: true)
            result.append(paragraph(text, font: font, color: color, indent: 0, before: gap, tail: tail, links: links))
        case .paragraph(let text):
            result.append(paragraph(text, font: body, color: color, indent: 0, before: gap, tail: tail, links: links))
        case .list(let items):
            for (number, item) in items.enumerated() {
                if number > 0 { result.append(NSAttributedString(string: "\n", attributes: [.font: body])) }
                let lead = CGFloat(item.depth) * indent
                let hang = lead + (item.marker as NSString).size(withAttributes: [.font: body]).width + spacing.m
                let line = paragraph(item.text, font: body, color: color, indent: hang, before: number == 0 ? gap : spacing.xs, tail: tail, links: links)
                let first = paragraphStyle(lead: lead, hang: hang, before: number == 0 ? gap : spacing.xs, tail: tail)
                first.tabStops = [NSTextTab(textAlignment: .natural, location: hang)]
                let marker = NSMutableAttributedString(string: item.marker + "\t", attributes: [.font: body, .foregroundColor: NSColor(self.muted)])
                marker.append(line)
                let head = (marker.string as NSString).paragraphRange(for: NSRange(location: 0, length: 0))
                marker.addAttribute(.paragraphStyle, value: first, range: head)
                result.append(marker)
            }
        case .quote(let text):
            let quote = NSMutableAttributedString(attributedString: paragraph(text, font: body, color: NSColor(self.muted), indent: 0, before: gap, tail: tail, links: links))
            let range = NSRange(location: 0, length: quote.length)
            quote.enumerateAttribute(.paragraphStyle, in: range) { value, range, _ in
                guard let style = (value as? NSParagraphStyle)?.mutableCopy() as? NSMutableParagraphStyle else { return }
                style.firstLineHeadIndent = gutter
                style.headIndent = gutter
                quote.addAttribute(.paragraphStyle, value: style, range: range)
            }
            quote.addAttribute(.quoteBar, value: NSColor(border), range: range)
            result.append(quote)
        case .table(let header, let align, let rows):
            result.append(table(header: header, align: align, rows: rows, gap: gap, color: color, links: links))
        case .code, .mermaid:
            break
        }
        return result
    }

    private func table(header: [String], align: [MarkdownAlign], rows: [[String]], gap: CGFloat, color: NSColor, links: ProseLinks) -> NSAttributedString {
        let result = NSMutableAttributedString()
        let table = NSTextTable()
        table.numberOfColumns = header.count
        table.layoutAlgorithm = .automaticLayoutAlgorithm
        table.collapsesBorders = true
        table.setWidth(gap, type: .absoluteValueType, for: .margin, edge: .minY)
        let lines = [header] + rows
        for (row, cells) in lines.enumerated() {
            for (column, text) in cells.enumerated() {
                let block = NSTextTableBlock(table: table, startingRow: row, rowSpan: 1, startingColumn: column, columnSpan: 1)
                block.setWidth(spacing.s, type: .absoluteValueType, for: .padding, edge: .minY)
                block.setWidth(spacing.s, type: .absoluteValueType, for: .padding, edge: .maxY)
                block.setWidth(column == 0 ? 0 : spacing.l, type: .absoluteValueType, for: .padding, edge: .minX)
                if row < lines.count - 1 {
                    block.setWidth(1, type: .absoluteValueType, for: .border, edge: .maxY)
                    block.setBorderColor(NSColor(row == 0 ? borderStrong : border), for: .maxY)
                }
                let font = row == 0 ? nsFont(size: uiSize, bold: true) : nsFont(size: uiSize, bold: false)
                let cell = NSMutableAttributedString(attributedString: paragraph(text, font: font, color: row == 0 ? NSColor(muted) : color, indent: 0, before: 0, tail: 0, links: links))
                if cell.length == 0 { cell.append(NSAttributedString(string: " ", attributes: [.font: font])) }
                if row < lines.count - 1 || column < cells.count - 1 { cell.append(NSAttributedString(string: "\n", attributes: [.font: font])) }
                let style = paragraphStyle(lead: 0, hang: 0, before: 0, tail: 0)
                style.textBlocks = [block]
                style.alignment = switch align.indices.contains(column) ? align[column] : .none {
                case .center: .center
                case .right: .right
                case .none, .left: .natural
                }
                cell.addAttribute(.paragraphStyle, value: style, range: NSRange(location: 0, length: cell.length))
                result.append(cell)
            }
        }
        return result
    }

    private func paragraph(_ text: String, font: NSFont, color: NSColor, indent: CGFloat, before: CGFloat, tail: CGFloat, links: ProseLinks) -> NSAttributedString {
        let source = Markdown.inline(text, docLinks: links.docs, imageLinks: links.images, taskLinks: links.tasks, cardLinks: links.cards, codeLinks: links.code)
        let result = NSMutableAttributedString()
        for run in source.runs {
            let intent = run.inlinePresentationIntent ?? []
            var runFont = font
            if intent.contains(.stronglyEmphasized) { runFont = runFont.with(.bold) }
            if intent.contains(.emphasized) { runFont = runFont.with(.italic) }
            var attributes: [NSAttributedString.Key: Any] = [.font: runFont, .foregroundColor: color, .paragraphStyle: paragraphStyle(lead: indent, hang: indent, before: 0, tail: tail)]
            if intent.contains(.code) {
                attributes[.font] = nsMono(size: runFont.pointSize, bold: runFont.fontDescriptor.symbolicTraits.contains(.bold))
                attributes[.backgroundColor] = NSColor(pressed)
            }
            if intent.contains(.strikethrough) { attributes[.strikethroughStyle] = NSUnderlineStyle.single.rawValue }
            if let link = run.link, MarkdownLinkPolicy.allows(link) || MarkdownDocLink.target(link) != nil || MarkdownImageLink.target(link) != nil || MarkdownCodeLink.target(link) != nil { attributes[.link] = link }
            if let link = run.link, let id = MarkdownDocLink.target(link).flatMap(MarkdownTaskLink.id), let title = links.tasks[String(id)] { attributes[.toolTip] = title }
            if let link = run.link, let id = MarkdownDocLink.target(link).flatMap(MarkdownCardLink.id), let card = links.cards.values.first(where: { $0.id == id }) { attributes[.toolTip] = card.title }
            let piece = NSMutableAttributedString(string: String(source[run.range].characters), attributes: attributes)
            if !intent.contains(.code) { markNumbers(in: piece) }
            result.append(piece)
        }
        if result.length == 0 { return result }
        let head = (result.string as NSString).paragraphRange(for: NSRange(location: 0, length: 0))
        result.addAttribute(.paragraphStyle, value: paragraphStyle(lead: indent, hang: indent, before: before, tail: tail), range: head)
        return result
    }

    private func markNumbers(in piece: NSMutableAttributedString) {
        let text = piece.string as NSString
        for index in 0..<text.length where CircledNumber.value(text.character(at: index)) != nil {
            piece.addAttributes([.foregroundColor: NSColor.clear, .proseNumber: NSColor(warningInk)], range: NSRange(location: index, length: 1))
        }
    }

    private func tail(_ reading: ProseReading) -> CGFloat {
        switch reading {
        case .open: 0
        case .column(let inset): max(1, readingColumn - inset)
        }
    }

    private func paragraphStyle(lead: CGFloat, hang: CGFloat, before: CGFloat, tail: CGFloat) -> NSMutableParagraphStyle {
        let style = NSMutableParagraphStyle()
        style.firstLineHeadIndent = lead
        style.headIndent = hang
        style.tailIndent = tail
        style.paragraphSpacingBefore = before
        style.minimumLineHeight = proseLine
        return style
    }
}

private extension NSFont {
    func with(_ trait: NSFontDescriptor.SymbolicTraits) -> NSFont {
        NSFont(descriptor: fontDescriptor.withSymbolicTraits(fontDescriptor.symbolicTraits.union(trait)), size: pointSize) ?? self
    }
}

private extension NSAttributedString.Key {
    static let quoteBar = NSAttributedString.Key("clubmateQuoteBar")
    static let proseNumber = NSAttributedString.Key("clubmateProseNumber")
}

final class ProseTextView: NSTextView {
    var askAside: ((String?) -> Void)?
    var askPerson: ((String?) -> Void)?
    var onClick: (() -> Void)?
    private var pendingClick: DispatchWorkItem?

    override func mouseDown(with event: NSEvent) {
        pendingClick?.cancel()
        pendingClick = nil
        let selected = selectedRange().length > 0
        super.mouseDown(with: event)
        guard let onClick, event.clickCount == 1, !selected, selectedRange().length == 0, !onLink(event) else { return }
        let click = DispatchWorkItem { onClick() }
        pendingClick = click
        DispatchQueue.main.asyncAfter(deadline: .now() + NSEvent.doubleClickInterval, execute: click)
    }

    private func onLink(_ event: NSEvent) -> Bool {
        let index = characterIndexForInsertion(at: convert(event.locationInWindow, from: nil))
        guard let storage = textStorage, index < storage.length else { return false }
        return storage.attribute(.link, at: index, effectiveRange: nil) != nil
    }

    var selectedQuote: String? {
        let range = selectedRange()
        guard range.length > 0 else { return nil }
        let quote = (string as NSString).substring(with: range).trimmingCharacters(in: .whitespacesAndNewlines)
        return quote.isEmpty ? nil : quote
    }

    override func menu(for event: NSEvent) -> NSMenu? {
        // AppKit can select the word under the pointer for the menu, and can drop the selection when the menu closes.
        let quote = selectedQuote
        let menu = super.menu(for: event) ?? NSMenu()
        var items: [NSMenuItem] = []
        if askAside != nil {
            let item = NSMenuItem(title: "Ask aside", action: #selector(askAsideItem), keyEquivalent: AsideKey.character)
            item.keyEquivalentModifierMask = .command
            items.append(item)
        }
        if askPerson != nil {
            items.append(NSMenuItem(title: SDUIAskPerson.label, action: #selector(askPersonItem), keyEquivalent: ""))
        }
        guard !items.isEmpty else { return menu }
        for (index, item) in items.enumerated() {
            item.target = self
            item.representedObject = quote
            menu.insertItem(item, at: index)
        }
        menu.insertItem(.separator(), at: items.count)
        return menu
    }

    @objc private func askPersonItem(_ item: NSMenuItem) {
        askPerson?(item.representedObject as? String)
    }

    @objc private func askAsideItem(_ item: NSMenuItem) {
        askAside?(item.representedObject as? String)
    }

    override func draw(_ dirtyRect: NSRect) {
        super.draw(dirtyRect)
        guard let storage = textStorage, let layout = layoutManager else { return }
        storage.enumerateAttribute(.quoteBar, in: NSRange(location: 0, length: storage.length)) { value, range, _ in
            guard let color = value as? NSColor else { return }
            var bar = NSRect.null
            layout.enumerateLineFragments(forGlyphRange: layout.glyphRange(forCharacterRange: range, actualCharacterRange: nil)) { _, used, _, _, _ in
                bar = bar.union(used)
            }
            color.setFill()
            NSRect(x: textContainerOrigin.x, y: bar.minY + textContainerOrigin.y, width: 2, height: bar.height).fill()
        }
        storage.enumerateAttribute(.proseNumber, in: NSRange(location: 0, length: storage.length)) { value, range, _ in
            guard let ink = value as? NSColor else { return }
            for index in range.location..<NSMaxRange(range) {
                drawNumber(at: index, ink: ink, storage: storage, layout: layout)
            }
        }
    }

    private func drawNumber(at index: Int, ink: NSColor, storage: NSTextStorage, layout: NSLayoutManager) {
        guard let container = textContainer, let font = storage.attribute(.font, at: index, effectiveRange: nil) as? NSFont, let number = CircledNumber.value((storage.string as NSString).character(at: index)) else { return }
        let glyph = layout.glyphIndexForCharacter(at: index)
        let cell = layout.boundingRect(forGlyphRange: NSRange(location: glyph, length: 1), in: container)
        let line = layout.lineFragmentRect(forGlyphAt: glyph, effectiveRange: nil)
        let baseline = line.minY + layout.location(forGlyphAt: glyph).y + textContainerOrigin.y
        let digits = NSAttributedString(string: String(number), attributes: [.font: NSFont(descriptor: font.fontDescriptor, size: font.pointSize - Self.numberShrink) ?? font, .foregroundColor: ink])
        let size = digits.size()
        let height = font.pointSize + Self.ringGrow
        let width = max(height, ceil(size.width) + Self.ringPadding)
        let ring = NSRect(x: cell.midX + textContainerOrigin.x - width / 2, y: baseline - font.xHeight / 2 - height / 2, width: width, height: height)
        let path = NSBezierPath(roundedRect: ring.insetBy(dx: 0.5, dy: 0.5), xRadius: height / 2, yRadius: height / 2)
        ink.withAlphaComponent(Self.ringAlpha).setStroke()
        path.stroke()
        digits.draw(at: NSPoint(x: ring.midX - size.width / 2, y: ring.midY - size.height / 2))
    }

    private static let numberShrink: CGFloat = 2
    private static let ringGrow: CGFloat = 3
    private static let ringPadding: CGFloat = 6
    private static let ringAlpha: CGFloat = 0.48
}

private struct ProseText: NSViewRepresentable {
    let content: NSAttributedString
    let linkColor: NSColor
    let openDoc: ((String) -> Void)?
    var openImage: ((String) -> Void)?
    var openCode: ((CodeLink) -> Void)?

    final class Coordinator: NSObject, NSTextViewDelegate {
        var openDoc: ((String) -> Void)?
        var openImage: ((String) -> Void)?
        var openCode: ((CodeLink) -> Void)?

        func textView(_ textView: NSTextView, clickedOnLink link: Any, at charIndex: Int) -> Bool {
            guard let url = link as? URL else { return false }
            if let target = MarkdownDocLink.target(url) {
                openDoc?(target)
            } else if let path = MarkdownImageLink.target(url) {
                openImage?(path)
            } else if let code = MarkdownCodeLink.target(url) {
                openCode?(code)
            } else {
                return false
            }
            return true
        }
    }

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    func makeNSView(context: Context) -> ProseTextView {
        let view = ProseTextView(usingTextLayoutManager: false)
        view.delegate = context.coordinator
        view.isEditable = false
        view.isSelectable = true
        view.isRichText = false
        view.drawsBackground = false
        view.textContainerInset = .zero
        view.textContainer?.lineFragmentPadding = 0
        view.textContainer?.widthTracksTextView = true
        view.isVerticallyResizable = false
        view.isHorizontallyResizable = false
        return view
    }

    func updateNSView(_ view: ProseTextView, context: Context) {
        view.askAside = context.environment.askAside
        view.askPerson = context.environment.askPerson
        view.onClick = context.environment.proseClick
        context.coordinator.openDoc = openDoc
        context.coordinator.openImage = openImage
        context.coordinator.openCode = openCode
        view.linkTextAttributes = [.foregroundColor: linkColor, .cursor: NSCursor.pointingHand]
        guard let storage = view.textStorage, !storage.isEqual(to: content) else { return }
        storage.setAttributedString(content)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView view: ProseTextView, context: Context) -> CGSize? {
        guard let container = view.textContainer, let layout = view.layoutManager else { return nil }
        let width = proposal.width.flatMap { $0.isFinite ? $0 : nil } ?? .greatestFiniteMagnitude
        let finite = proposal.width?.isFinite == true
        if let size = ProseStore.fit(content, width: width, finite: finite) { return size }
        let size = ProseStore.fitted(container, layout, width: width, finite: finite)
        ProseStore.keep(size, for: content, width: width, finite: finite)
        if view.bounds.width > 0, container.containerSize.width != view.bounds.width {
            container.containerSize.width = view.bounds.width
        }
        return size
    }
}

private struct CodeBlock: View {
    let language: String
    let text: String

    @State private var copied = false
    @State private var labelWidth: CGFloat = 0
    @Environment(\.theme) private var theme

    var body: some View {
        ScrollView(.horizontal) {
            Text(text)
                .font(theme.mono)
                .foregroundStyle(theme.foreground)
                .textSelection(.enabled)
                .fixedSize()
                .padding(theme.gutter)
                .padding(.trailing, max(0, labelWidth - theme.gutter))
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.surface2))
        .overlay(alignment: .topTrailing) {
            HStack(spacing: theme.spacing.s) {
                if !language.isEmpty {
                    Text(language)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                }
                Button(action: copy) {
                    Image(systemName: copied ? "checkmark" : "doc.on.doc")
                        .foregroundStyle(copied ? theme.successInk : theme.muted)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help("Copy")
                .accessibilityLabel(copied ? "Copied" : "Copy")
            }
            .padding(theme.spacing.s)
            .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(theme.surface2))
            .padding(theme.spacing.xs)
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { labelWidth = $0 }
        }
    }

    private func copy() {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
        copied = true
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            copied = false
        }
    }
}

private struct MermaidBlock: View {
    static let width: CGFloat = 960
    static let maxHeight: CGFloat = 480

    let source: String

    @State private var image: CGImage?
    @State private var enlarged = false
    @Environment(\.theme) private var theme

    var body: some View {
        let shown = MermaidRenderer.shared.cached(source: source, theme: theme.document, width: Self.width) ?? image
        Group {
            if let shown {
                Button { enlarged = true } label: {
                    diagram(shown)
                }
                .buttonStyle(.plain)
                .help("Enlarge diagram")
                .accessibilityLabel("Diagram")
            } else {
                CodeBlock(language: "mermaid", text: source)
            }
        }
        .task(id: theme.document) {
            image = await MermaidRenderer.shared.image(source: source, theme: theme.document, width: Self.width)
        }
        .sheet(isPresented: $enlarged) {
            MermaidSheet(source: source, size: NSApp.keyWindow?.contentLayoutRect.size)
        }
    }

    private func diagram(_ image: CGImage) -> some View {
        let natural = CGSize(width: CGFloat(image.width) / 2, height: CGFloat(image.height) / 2)
        let width = natural.width * min(1, Self.maxHeight / max(natural.height, 1))
        return Image(decorative: image, scale: 2)
            .resizable()
            .aspectRatio(contentMode: .fit)
            .frame(maxWidth: width)
            .padding(theme.spacing.m)
            .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.border))
            .contentShape(Rectangle())
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

private struct MermaidSheet: View {
    let source: String
    let size: CGSize?

    @State private var image: CGImage?
    @Environment(\.theme) private var theme

    var body: some View {
        ZoomSheet(title: "Diagram", image: image, scale: 4, size: size)
            .task(id: theme.document) {
                image = await MermaidRenderer.shared.image(source: source, theme: theme.document, width: ZoomSheet.width(size), scale: 4)
            }
    }
}

struct ZoomSheet: View {
    let title: String
    var detail: String?
    let image: CGImage?
    /// Why there is no image to wait for.
    var missing: String?
    let scale: CGFloat
    let size: CGSize?
    var gallery: ZoomGallery?

    @State private var zoom: ZoomRequest?
    @Environment(\.theme) private var theme
    @Environment(\.dismiss) private var dismiss

    static func width(_ size: CGSize?) -> CGFloat { max(640, (size?.width ?? 1040) - 80) }
    static func height(_ size: CGSize?) -> CGFloat { max(420, (size?.height ?? 760) - 80) }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: theme.spacing.s) {
                Text(title)
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.label)
                    .layoutPriority(1)
                if let detail {
                    Text(detail)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .lineLimit(1)
                        .truncationMode(.path)
                        .help(detail)
                }
                if let gallery { HStack(spacing: theme.spacing.s) { gallery.sides }.padding(.leading, theme.spacing.s) }
                Spacer(minLength: 0)
                if let gallery { gallery.hint }
                zoomButton("minus.magnifyingglass", "Zoom out", .zoomOut)
                if gallery == nil { zoomButton("arrow.up.left.and.down.right.magnifyingglass", "Fit", .fit) }
                zoomButton("plus.magnifyingglass", "Zoom in", .zoomIn)
                CardButton(label: "Close", shortcut: "Esc") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding(.horizontal, theme.spacing.l)
            .frame(height: theme.header)
            Rectangle().fill(theme.border).frame(height: 1)
            Group {
                if let image {
                    ZoomableImage(image: image, scale: scale, request: zoom)
                        .id(gallery?.index ?? 0)
                } else if let missing {
                    Text(missing)
                        .font(theme.ui)
                        .foregroundStyle(theme.muted)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ProgressView()
                        .controlSize(.small)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
        }
        .frame(width: Self.width(size), height: Self.height(size))
        .background(theme.background)
        .keyMonitor(active: (gallery?.count ?? 0) > 1) { event in
            gallery?.turn(event) == true
        }
        .onChange(of: gallery?.index) { zoom = nil }
    }

    private func zoomButton(_ icon: String, _ help: String, _ action: ZoomAction) -> some View {
        Button { zoom = ZoomRequest(action) } label: {
            Image(systemName: icon)
                .font(theme.ui)
                .foregroundStyle(theme.muted)
                .frame(width: theme.control, height: theme.control)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(help)
        .accessibilityLabel(help)
    }
}
