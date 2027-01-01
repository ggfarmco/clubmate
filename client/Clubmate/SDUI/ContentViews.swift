import AppKit
import SwiftUI

import ClubmateKit
import ClubmateShared

enum SymbolName {
    static func resolve(_ name: String?, fallback: String = "questionmark.square") -> String {
        guard let name, NSImage(systemSymbolName: name, accessibilityDescription: nil) != nil else {
            return fallback
        }
        return name
    }
}

extension View {
    @ViewBuilder func selectableText(_ node: SDUINode) -> some View {
        if node.type == "text" { textSelection(.enabled) } else { self }
    }
}

struct TextNodeView: View {
    let node: SDUINode

    @Environment(\.sduiReading) private var reading
    @Environment(\.decisionDesk) private var desk
    @Environment(\.captionHang) private var captionHang
    @Environment(\.theme) private var theme

    private var lines: Int? {
        node.props["lines"]?.numberValue.flatMap { Int(exactly: $0) }.flatMap { $0 >= 1 ? min($0, 50) : nil }
    }

    var body: some View {
        let text = node.string("text") ?? ""
        if node.string("style") == "block" {
            blockText(text)
                .textSelection(.enabled)
                .padding(.horizontal, max(theme.gutter, theme.spacing.l))
                .padding(.vertical, theme.spacing.m)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(desk == nil ? theme.background : theme.surface2))
                .overlay(RoundedRectangle(cornerRadius: theme.radius.m).stroke(theme.border, lineWidth: 1))
        } else if node.string("style") == "title" {
            Text(text)
                .font(reading ? theme.heading : theme.title)
                .foregroundStyle(theme.foreground)
                .lineLimit(lines ?? 1)
                .truncationMode(.label)
                .fixedSize(horizontal: false, vertical: (lines ?? 1) > 1)
                .help(text)
                .layoutPriority(1)
        } else if let style = node.string("style"), let font = resultFont(style) {
            Text(text)
                .font(font)
                .lineSpacing(style == "lead" ? theme.spacing.s : theme.spacing.xs)
                .foregroundStyle(theme.tone(node.string("tone")) ?? resultColor(style))
                .lineLimit(lines)
                .truncationMode(.tail)
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
                .help(lines == nil ? "" : text)
                .padding(.leading, style == "caption" ? captionHang : 0)
        } else if node.string("style") == "strong" {
            Text(text)
                .font(theme.strong)
                .foregroundStyle(theme.tone(node.string("tone")) ?? theme.foreground)
                .lineLimit(lines ?? 1)
                .truncationMode(.label)
                .fixedSize(horizontal: false, vertical: (lines ?? 1) > 1)
                .help(text)
                .layoutPriority(1)
        } else if let short = node.string("short") {
            ViewThatFits(in: .horizontal) {
                Text(text).fixedSize()
                Text(short).fixedSize()
                Color.clear.frame(width: 0, height: 0)
            }
            .font(theme.ui)
            .foregroundStyle(color)
            .help(text)
        } else if lines == 1 {
            Text(text)
                .font(font)
                .foregroundStyle(color)
                .lineLimit(1)
                .truncationMode(node.string("truncate") == "middle" ? .middle : node.string("truncate") == "head" ? .head : .tail)
                .help(text)
        } else if let lines, node.string("truncate") == nil {
            ClampedText(text: Text(text), help: text, lines: lines, color: color)
        } else {
            Text(text)
                .font(font)
                .lineLimit(lines)
                .foregroundStyle(color)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    @ViewBuilder
    private func blockText(_ text: String) -> some View {
        if let lines {
            ClampedText(text: Text(text), help: "", lines: lines, color: color)
        } else {
            Text(text)
                .font(theme.ui)
                .foregroundStyle(color)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func resultFont(_ style: String) -> Font? {
        switch style {
        case "heading": theme.heading
        case "lead": theme.lead
        case "secondary": theme.ui
        case "caption": theme.uiSmall
        default: nil
        }
    }

    private func resultColor(_ style: String) -> Color {
        switch style {
        case "secondary": theme.text2
        case "caption": theme.muted
        default: theme.foreground
        }
    }

    private var font: Font {
        node.string("style") == "mono" ? theme.ui.monospaced() : theme.ui
    }

    private var color: Color {
        theme.tone(node.string("tone")) ?? (node.string("style") == "muted" ? theme.muted : theme.foreground)
    }
}

private struct ClampedText: View {
    let text: Text
    let help: String
    let lines: Int
    let color: Color

    @State private var expanded = false
    @State private var clamped: CGFloat = 0
    @State private var full: CGFloat = 0
    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            text
                .font(theme.ui)
                .foregroundStyle(color)
                .lineLimit(expanded ? nil : lines)
                .fixedSize(horizontal: false, vertical: true)
                .help(expanded ? "" : help)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { clamped = $0 }
                .background(alignment: .topLeading) {
                    text
                        .font(theme.ui)
                        .fixedSize(horizontal: false, vertical: true)
                        .hidden()
                        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { full = $0 }
                }
            if expanded || full > clamped + 0.5 { ShowAllLink(expanded: $expanded) }
        }
    }
}

private struct ShowAllLink: View {
    @Binding var expanded: Bool

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button { expanded.toggle() } label: {
            Text(expanded ? "Show less" : "Show all")
                .font(theme.uiSmall)
                .foregroundStyle(hovering ? theme.foreground : theme.text2)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
    }
}

private struct ClampedBlocks<Content: View>: View {
    let content: Content
    let lines: Int

    @State private var expanded = false
    @State private var full: CGFloat = 0
    @Environment(\.theme) private var theme

    private var line: CGFloat { theme.uiSize * 1.6 }
    private var long: Bool { full > line * CGFloat(lines + 1) }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            content
                .fixedSize(horizontal: false, vertical: true)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { full = $0 }
                .frame(height: long && !expanded ? line * CGFloat(lines) : nil, alignment: .top)
                .clipped()
                .mask(alignment: .bottom) {
                    VStack(spacing: 0) {
                        Color.black
                        if long, !expanded {
                            LinearGradient(colors: [.black, .clear], startPoint: .top, endPoint: .bottom).frame(height: line * 2)
                        }
                    }
                }
            if long { ShowAllLink(expanded: $expanded) }
        }
    }
}

struct DiffLinesNodeView: View {
    let node: SDUINode

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let lines = node.diffLines()
        let expanded = node.id.map { MessageExpansion.shared.expanded.contains($0) } ?? false
        let rows = DiffLine.rows(lines, fold: node.diffFolds() && !expanded)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                switch row {
                case .line(let line):
                    HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                        Text(theme.diffSign(line.kind))
                            .foregroundStyle(theme.diffInk(line.kind))
                            .textSelection(.disabled)
                        Text(line.text.isEmpty ? " " : line.text)
                            .foregroundStyle(line.kind == .context ? theme.text2 : theme.foreground)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .padding(.horizontal, theme.spacing.l)
                    .padding(.vertical, 1)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(theme.diffTint(line.kind))
                case .unchanged(let count):
                    Button {
                        if let id = node.id { MessageExpansion.shared.toggle(id) }
                    } label: {
                        Text("  \(count) unchanged \(count == 1 ? "line" : "lines")")
                            .foregroundStyle(hovering ? theme.text2 : theme.faint)
                            .padding(.horizontal, theme.spacing.l)
                            .padding(.vertical, 1)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .onHover { hovering = $0 }
                }
            }
        }
        .font(theme.mono)
        .textSelection(.enabled)
        .padding(.vertical, theme.spacing.s)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.surface1))
        .clipShape(RoundedRectangle(cornerRadius: theme.radius.m))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).stroke(theme.border, lineWidth: 1))
    }
}

struct DividerNodeView: View {
    @Environment(\.theme) private var theme
    @Environment(\.sduiHang) private var hang

    var body: some View {
        Rectangle()
            .fill(theme.border)
            .frame(height: 1)
            .frame(maxWidth: .infinity)
            .padding(.leading, hang > 0 ? -hang - theme.gutter : 0)
            .padding(.trailing, hang > 0 ? -theme.gutter * 2 : 0)
    }
}

struct BadgeNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme

    var body: some View {
        BadgeLabel(text: node.string("text") ?? "", tone: theme.tone(node.string("tone")), outline: node.bool("outline") == true)
    }
}

struct BadgeLabel: View {
    let text: String
    let tone: Color?
    var outline = false
    var icon: String?

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.xs) {
            if let icon {
                Image(systemName: SymbolName.resolve(icon))
            }
            Text(text)
        }
            .font(theme.uiSmall)
            .foregroundStyle(tone ?? theme.text2)
            .padding(theme.spacing.badge)
            .background(Capsule().fill(outline ? .clear : tone.map(theme.toneBg) ?? theme.hover))
            .overlay {
                if outline {
                    Capsule().strokeBorder(tone.map(theme.toneBorder) ?? theme.borderStrong, lineWidth: 1)
                }
            }
    }
}

struct HeaderBackChip: View {
    let label: String
    let id: String
    var key: String?
    var yields = false
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            HStack(spacing: theme.spacing.s) {
                Image(systemName: "chevron.left")
                    .font(theme.glyph)
                Text(label)
                    .lineLimit(1)
                    .truncationMode(.label)
            }
            .font(theme.ui)
            .foregroundStyle(hovering ? theme.foreground : theme.text2)
            .padding(.horizontal, theme.spacing.l)
            .frame(maxWidth: theme.labelMaxWidth * 1.5, minHeight: theme.control)
            .fixedSize(horizontal: !yields, vertical: true)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.pressed : theme.hover))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help(KeyEntryLabel.tooltip("Back to \(label)", key: key))
        .accessibilityLabel("Back to \(label)")
        .testNode(id, role: "button", label: label)
    }
}

struct HeaderBadgeButton: View {
    let badge: SDUIHeaderBadge
    let id: String
    let action: String

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch

    var body: some View {
        Button {
            dispatch(SDUINode(type: "badge", id: id, props: ["action": .string(action)]), .click)
        } label: {
            BadgeLabel(text: badge.text, tone: theme.tone(badge.tone), outline: badge.outline)
                .background(Capsule().fill(hovering ? theme.tone(badge.tone).map(theme.toneBg) ?? theme.hover : .clear))
                .fixedSize()
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help("Show \(badge.text)")
        .testNode(id, role: "button", label: badge.text)
    }
}

struct ProgressNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme

    var body: some View {
        if let countdown = node.props["countdown"]?.objectValue, let until = countdown["until"]?.numberValue, let total = countdown["total"]?.numberValue, total > 0 {
            CountdownRing(until: Date(timeIntervalSince1970: until / 1000), total: total / 1000, tone: theme.tone(node.string("tone")) ?? theme.accent)
        } else {
            bar
        }
    }

    @ViewBuilder private var bar: some View {
        let total = node.props["total"]?.numberValue ?? 0
        let fraction = total > 0 ? min(1, max(0, (node.props["value"]?.numberValue ?? 0) / total)) : 0
        GeometryReader { proxy in
            ZStack(alignment: .leading) {
                Capsule().fill(theme.hover)
                Capsule().fill(theme.tone(node.string("tone")) ?? theme.accent)
                    .frame(width: proxy.size.width * fraction)
            }
        }
        .frame(minWidth: 40, maxWidth: .infinity)
        .frame(height: 4)
        .accessibilityElement()
        .accessibilityValue("\((node.props["value"]?.numberValue ?? 0).formatted()) of \(total.formatted())")
    }
}

struct CountdownRing: View {
    let until: Date
    let total: TimeInterval
    let tone: Color

    @Environment(\.theme) private var theme

    var body: some View {
        TimelineView(.animation(minimumInterval: 1.0 / 30)) { context in
            let left = min(1, max(0, until.timeIntervalSince(context.date) / total))
            ZStack {
                Circle().stroke(theme.hover, lineWidth: 2)
                Circle()
                    .trim(from: 0, to: left)
                    .stroke(tone, style: StrokeStyle(lineWidth: 2, lineCap: .round))
                    .rotationEffect(.degrees(-90))
            }
            .frame(width: theme.uiSize, height: theme.uiSize)
        }
        .accessibilityElement()
        .accessibilityLabel("Time left")
    }
}

struct IconNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme
    @Environment(\.sduiFlush) private var flush

    var body: some View {
        SymbolIcon(name: node.string("name"), size: theme.uiSize + 2)
            .font(theme.ui)
            .foregroundStyle(theme.tone(node.string("tone")) ?? (flush ? theme.text2 : theme.foreground))
            .frame(width: flush ? theme.uiSize + theme.spacing.xs : nil)
    }
}

struct MarkdownNodeView: View {
    let node: SDUINode

    @Environment(\.decisionDesk) private var desk
    @Environment(\.theme) private var theme
    @Environment(\.sduiQuote) private var quote
    @Environment(\.sduiDispatch) private var dispatch

    private var ink: Color { desk == nil ? theme.foreground : theme.text2 }
    private var links: ProseLinks { ProseLinks(tasks: node.taskLinks, cards: node.cardLinks) }
    private var linkTitles: String {
        (node.taskLinks.merging(node.cardLinks.mapValues(\.title)) { $1 })
            .sorted { $0.key.localizedStandardCompare($1.key) == .orderedAscending }
            .map { "#\($0.key) \($0.value.replacing("\n", with: " · "))" }
            .joined(separator: "\n")
    }

    var body: some View {
        let source = node.string("text") ?? ""
        if quote {
            MarkdownText(text: source, links: links, openDoc: openDoc).equatable()
                .environment(\.theme, theme.quoted())
        } else if ProseStore.plain(source) {
            inline(source)
        } else {
            let blocks = MarkdownText(text: source, links: links, openDoc: openDoc).equatable()
                .environment(\.theme, desk == nil ? theme : theme.quoted())
            if let lines {
                ClampedBlocks(content: blocks, lines: lines)
            } else {
                blocks
            }
        }
    }

    private var lines: Int? {
        node.props["lines"]?.numberValue.flatMap { Int(exactly: $0) }.map { min(max($0, 1), 50) }
    }

    private func openDoc(_ target: String) {
        dispatch(node, .named("openDoc", .string(target)))
    }

    private func inline(_ source: String) -> some View {
        let text = Text(theme.inlineMarkdown(source, links: links))
        return Group {
            if let lines {
                ClampedText(text: text, help: source, lines: lines, color: ink)
            } else {
                text
                    .font(theme.ui)
                    .foregroundStyle(ink)
                    .help(linkTitles)
            }
        }
        .safeLinks(openDoc: openDoc)
        .tint(theme.accent)
        .textSelection(.enabled)
    }
}

struct CrumbNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.m) {
            ForEach(Array(parts.enumerated()), id: \.offset) { _, part in
                Text(part)
                    .foregroundStyle(theme.muted)
                    .truncationMode(.label)
                    .help(part)
                Text("/")
                    .foregroundStyle(theme.faint)
                    .fixedSize()
            }
            if let icon = node.string("icon") {
                Image(systemName: SymbolName.resolve(icon))
                    .foregroundStyle(theme.muted)
            }
            Text(node.string("leaf") ?? "")
                .foregroundStyle(theme.foreground)
                .truncationMode(.label)
                .layoutPriority(1)
            Spacer(minLength: theme.spacing.m)
            if let note = node.string("note") {
                Text(note)
                    .foregroundStyle(theme.muted)
                    .fixedSize()
            }
            ForEach(Array(node.children.enumerated()), id: \.offset) { _, child in
                SDUINodeView(node: child)
            }
        }
        .font(theme.uiSmall)
        .lineLimit(1)
        .padding(.horizontal, theme.gutter)
        .frame(height: theme.control + theme.spacing.m)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
    }

    private var parts: [String] {
        node.props["parts"]?.arrayValue?.compactMap(\.stringValue) ?? []
    }
}

struct HeaderNodeView: View {
    let node: SDUINode

    @State private var width: CGFloat = 0
    @State private var metaWidth: CGFloat = .infinity
    @Environment(\.theme) private var theme
    @Environment(\.headerTrailingInset) private var trailingInset
    @Environment(\.pageBar) private var pageBar
    @Environment(\.sduiPageHeader) private var pageHeader
    @Environment(\.scrollProxy) private var scroll
    @Environment(\.sduiHang) private var hang
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.openActivity) private var openActivity
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.composerDrafts) private var drafts
    @Environment(\.quietKeys) private var quietKeys
    @Environment(\.keysPane) private var keysPane

    private static let inlineCaptionWidth: CGFloat = 640
    private static let waysCaptionWidth: CGFloat = 480

    @ViewBuilder var body: some View {
        if let pageBar, pageBar.part != .whole || scroll == nil, pageHeader == SDUIPageHeader(node) {
            VStack(alignment: .leading, spacing: 0) {
                if pageBar.part != .below { PageHeader(bar: pageBar, title: node.string("title") ?? "") { barContent } }
                if pageBar.part != .top { belowBar }
            }
        } else {
            full
        }
    }

    private struct BarFold: Hashable {
        var meta = false
        var icons = true
        var title: CGFloat?
        var below = false
        let inline: Int
    }

    private var editsTitle: Bool { node.string("field") != nil && (form != nil || pageBar?.part == .top) }

    /// A text that was refused goes again with a press: the page never sends it by itself.
    private var unsaved: Bool { node.headerState?.unsaved == true && form?.autosave == true && form?.saving == false }

    private var saveButton: SDUINode {
        SDUINode(type: "button", id: "form.save", props: ["label": .string("Save"), "variant": .string("secondary"), "disabled": .bool(node.bool("disabled") == true)])
    }

    private var barName: String? { node.string("number").flatMap { $0.isEmpty ? nil : $0 } ?? (editsTitle ? node.string("meta") : nil) }

    private var barActions: [SDUIChild] { editsTitle ? node.headerEnd : node.headerBar }

    private var barFolds: [BarFold] {
        let count = barActions.count
        // Clubmate's state and meta are never cut: once they do not fit beside the title they take a line below.
        let below = node.headerState != nil || node.string("meta") != nil && !editsTitle
        return [BarFold(meta: true, icons: false, inline: count), BarFold(icons: false, below: below, inline: count), BarFold(icons: false, title: 160, below: below, inline: count)]
            + stride(from: count, through: 0, by: -1).map { BarFold(title: 120, below: below, inline: $0) }
    }

    @ViewBuilder private var barContent: some View {
        if node.bool("compact") == true {
            SessionHeaderRow(node: node)
        } else {
            ViewThatFits(in: .horizontal) {
                ForEach(barFolds, id: \.self) { fold in
                    if fold.below {
                        VStack(alignment: .leading, spacing: theme.spacing.xs) {
                            barRow(fold)
                            barBelow
                        }
                        .padding(.vertical, theme.spacing.s)
                    } else {
                        barRow(fold)
                    }
                }
            }
        }
    }

    private func barRow(_ fold: BarFold) -> some View {
        HStack(spacing: theme.spacing.m) {
            back
            HeaderTitleMenu(node: node) { barTitle(fold.title) }
            epic
            if !fold.below, barState != nil {
                barStateText
                    .lineLimit(1)
            }
            if let tabs = node.headerTabs {
                SDUINodeView(node: tabs.node).equatable()
                    .environment(\.sduiGutter, false)
                    .fixedSize()
            }
            badges
            if fold.meta, !editsTitle { lineMeta }
            Spacer(minLength: theme.spacing.m)
            if let field = node.headerField {
                SDUINodeView(node: field.node)
                    .equatable()
                    .environment(\.sduiGutter, false)
                    .frame(minWidth: 80, idealWidth: fold.title == nil ? Self.filterWidth : 80, maxWidth: Self.filterWidth)
            }
            ForEach(barActions.prefix(fold.inline)) { child in
                SDUINodeView(node: fold.icons && child.node.string("icon") != nil ? Self.iconOnly(child.node) : child.node)
                    .equatable()
                    .fixedSize()
            }
            more(Array(barActions.dropFirst(fold.inline)) + node.headerButtons.filter { $0.node.bool("overflow") == true }, unseen: fold.inline >= barActions.count && !node.titleMenu.isEmpty)
            corner
        }
    }

    @ViewBuilder private var epic: some View {
        if let epic = node.headerEpic {
            EpicLinkView(epic: epic, font: theme.ui, focusable: true) { openActivity?(epic.activity) }
                .testNode("\(node.id ?? "header").epic", role: "button", label: epic.label)
        }
    }

    private var barState: String? {
        node.headerState.map { [$0.place, $0.text].compactMap(\.self).joined(separator: " · ") }
    }

    private var barStateText: some View {
        Text(barState ?? "")
            .font(theme.uiSmall)
            .foregroundStyle(theme.tone(node.headerState?.tone) ?? theme.text2)
    }

    private var barBelow: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            if barState != nil { barStateText.wholeText() }
            if !editsTitle, let meta = node.string("meta") {
                Text(meta)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .wholeText()
            }
        }
        // Its own width must not choose the fold of the row above it.
        .frame(idealWidth: 0, maxWidth: .infinity, alignment: .leading)
    }

    private func barTitle(_ width: CGFloat?) -> some View {
        let title = node.string("title") ?? ""
        let shown = barName ?? title
        return Text(shown)
            .font(theme.title)
            .foregroundStyle(theme.foreground)
            .lineLimit(1)
            .truncationMode(.label)
            .frame(minWidth: shown == title ? width : nil, idealWidth: shown == title ? width : nil, alignment: .leading)
            .fixedSize(horizontal: width == nil || shown != title, vertical: false)
            .help(title)
    }

    @ViewBuilder private var belowBar: some View {
        if editsTitle || keyWords != nil {
            VStack(alignment: .leading, spacing: theme.spacing.l) {
                if editsTitle {
                    HeaderTitleField(title: node.string("title") ?? "", field: node.string("field") ?? "", error: node.string("error").flatMap { $0.isEmpty ? nil : $0 })
                    if !node.headerWays.isEmpty || unsaved {
                        FlowLayout(spacing: theme.spacing.m) {
                            if unsaved { SDUINodeView(node: saveButton).equatable() }
                            buttons(node.headerWays)
                        }
                    }
                }
                keyLine
            }
            .padding(.horizontal, theme.gutter)
            .padding(.vertical, theme.spacing.l)
            .frame(maxWidth: .infinity, alignment: .leading)
            .overlay(alignment: .bottom) { theme.border.frame(height: 1).padding(.leading, -hang).padding(.trailing, hang > 0 ? -theme.gutter : 0) }
        }
    }

    private var full: some View {
        let title = node.string("title") ?? ""
        let compact = node.bool("compact") == true
        return VStack(alignment: .leading, spacing: theme.spacing.m) {
            Group {
                if compact {
                    SessionHeaderRow(node: node)
                        .padding(.trailing, trailingInset)
                } else if let number = node.string("number"), !number.isEmpty {
                    numbered(number, title)
                } else if node.props["titleLines"] != nil {
                    lined(title)
                } else if let tabs = node.headerTabs {
                    tabbed(title, tabs.node)
                } else if node.headerField != nil || node.bool("inline") == true {
                    ViewThatFits(in: .horizontal) {
                        oneLine(title)
                        stacked(title)
                    }
                } else {
                    stacked(title)
                }
            }
            keyLine
        }
        .padding(.horizontal, theme.gutter)
        .padding(.vertical, compact ? theme.spacing.xs : theme.spacing.l)
        .frame(maxWidth: .infinity, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .background(alignment: .topLeading) { metaProbe }
        .overlay(alignment: .bottom) { theme.border.frame(height: 1).padding(.leading, -hang).padding(.trailing, hang > 0 ? -theme.gutter : 0) }
    }

    @ViewBuilder
    private var keyLine: some View {
        if let words = keyWords {
            let keys = words.long, short = words.short
            ViewThatFits(in: .horizontal) {
                Text(keys).fixedSize()
                Text(short).fixedSize()
                Text(short)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .help(keys)
        }
    }

    private var keyWords: (long: String, short: String)? {
        let pick = GraphViews.shared.pick(SDUIPageHeader(node), dispatch)
        guard let keys = keysIn ?? pick?.keys ?? node.string("keys") else { return nil }
        return (keys, keysIn ?? (pick == nil ? node.string("keysShort") : pick?.keysShort) ?? keys)
    }

    private var keysIn: String? {
        guard let other = node.props["keysIn"], let form = other["form"]?.stringValue, drafts?.formTyping.form == dispatch.slot + "|" + form else { return nil }
        return other["keys"]?.stringValue
    }

    private func lined(_ title: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.xl) {
            back
            Text(title)
                .font(titleFont)
                .foregroundStyle(theme.foreground)
                .lineLimit(node.props["titleLines"]?.numberValue.flatMap { Int(exactly: $0) } ?? 2)
                .truncationMode(.tail)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: CGFloat(FactorySection.readingMax), alignment: .leading)
                .help(title)
            Spacer(minLength: 0)
            HStack(spacing: theme.spacing.m) {
                barAndMenu
            }
        }
        .padding(.trailing, trailingInset)
    }

    private func numbered(_ number: String, _ title: String) -> some View {
        ViewThatFits(in: .horizontal) {
            numberRow(number, title, short: false)
            numberRow(number, title, short: true)
        }
        .padding(.trailing, trailingInset)
    }

    private func numberRow(_ number: String, _ title: String, short: Bool) -> some View {
        HStack(spacing: theme.spacing.l) {
            back
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                Text(number)
                    .monospacedDigit()
                    .foregroundStyle(theme.text2)
                    .fixedSize()
                if let state = node.headerState {
                    Text(state.place)
                        .foregroundStyle(theme.tone(state.tone) ?? theme.text2)
                        .fixedSize()
                    if let text = state.text {
                        Text(text)
                            .foregroundStyle(theme.muted)
                            .truncationMode(.tail)
                    }
                }
            }
            .font(theme.ui)
            .lineLimit(1)
            .help(title)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel([number, title, node.headerState?.place, node.headerState?.text].compactMap(\.self).joined(separator: ", "))
            .testNode("\(node.id ?? "header").number", role: "text", label: [number, node.headerState?.place].compactMap(\.self).joined(separator: " "))
            epic
            badges
            if !short { lineMeta }
            Spacer(minLength: theme.spacing.m)
            HStack(spacing: theme.spacing.m) {
                ForEach(node.headerBar) { child in
                    SDUINodeView(node: short && child.node.string("icon") != nil ? Self.iconOnly(child.node) : child.node)
                        .equatable()
                        .fixedSize()
                }
                more(node.headerButtons.filter { $0.node.bool("overflow") == true })
            }
        }
    }

    private func tabbed(_ title: String, _ tabs: SDUINode) -> some View {
        let view = SDUINodeView(node: tabs).equatable().environment(\.sduiGutter, false)
        return ViewThatFits(in: .horizontal) {
            HStack(spacing: theme.spacing.l) {
                titleLine(title).fixedSize()
                view.fixedSize()
                lineMeta
                badges
                Spacer(minLength: theme.spacing.m)
                barAndMenu
            }
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                HStack(spacing: theme.spacing.l) {
                    titleLine(title).fixedSize()
                    view.fixedSize()
                    Spacer(minLength: theme.spacing.m)
                    barAndMenu
                }
                metaRow
            }
            VStack(alignment: .leading, spacing: theme.spacing.m) {
                HStack(spacing: theme.spacing.m) {
                    titleLine(title).frame(idealWidth: theme.uiSize * 12, alignment: .leading)
                    Spacer(minLength: theme.spacing.m)
                    barAndMenu
                }
                view
                metaRow
            }
            VStack(alignment: .leading, spacing: theme.spacing.m) {
                titleLine(title)
                view
                metaRow
                FlowLayout(spacing: theme.spacing.m) { barAndMenu }
                    .padding(.leading, plainStart ? -theme.gutter : 0)
            }
        }
        .padding(.trailing, trailingInset)
    }

    @ViewBuilder
    private var barAndMenu: some View {
        bar
        more(node.headerButtons.filter { $0.node.bool("overflow") == true })
    }

    @ViewBuilder
    private var metaRow: some View {
        if node.headerBadges().isEmpty {
            wrappedMeta
        } else {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                badges
                wrappedMeta
            }
        }
    }

    @ViewBuilder
    private var wrappedMeta: some View {
        if let meta = node.string("meta") {
            Text(meta)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .fixedSize(horizontal: false, vertical: true)
                .frame(minWidth: 0, idealWidth: 0, maxWidth: .infinity, alignment: .leading)
        }
    }

    @ViewBuilder
    private var bar: some View {
        ForEach(node.headerBar) { child in
            SDUINodeView(node: child.node).equatable()
                .fixedSize()
        }
    }

    private var metaInline: Bool {
        width >= (node.headerEnd.isEmpty ? Self.inlineCaptionWidth : Self.waysCaptionWidth) && node.string("status") == nil && metaWidth <= width / 3
    }

    @ViewBuilder
    private var metaProbe: some View {
        if let meta = node.string("meta") {
            Text(meta)
                .font(theme.uiSmall)
                .lineLimit(1)
                .fixedSize()
                .hidden()
                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { metaWidth = $0 }
                .frame(width: 0, height: 0, alignment: .topLeading)
                .clipped()
                .accessibilityHidden(true)
        }
    }

    private var large: Bool { node.bool("large") == true }

    private var plainStart: Bool {
        large && node.headerField == nil && node.headerBar.first.map { !StackNodeView.filled($0.node) } == true
    }

    private var titleFont: Font { large ? theme.page : theme.heading }

    private var iconHang: CGFloat { node.string("icon") == nil ? 0 : hang }

    @ViewBuilder
    private var icon: some View {
        if let icon = node.string("icon") {
            let image = Image(systemName: SymbolName.resolve(icon))
                .foregroundStyle(theme.tone(node.headerStatusTone) ?? theme.muted)
            if hang > 0 {
                image.frame(width: hang - theme.spacing.m, alignment: .leading)
            } else {
                image
            }
        }
    }

    private var backKey: String? {
        guard quietKeys, case .keys(_, let entries) = keysPane, entries.contains(where: { $0.keys.contains(Self.backCombo) }) else { return nil }
        return ShortcutOverrides.shared.label(Self.backCombo, slot: dispatch.slot)
    }

    private static let backCombo = "cmd+["

    @ViewBuilder
    private var back: some View {
        if let back = node.headerBack {
            let press = ButtonPress(node: back.node, dispatch: dispatch, form: nil)
            HeaderBackChip(label: back.label, id: back.id, key: press.combo?.label ?? backKey, action: press.click)
                .keyMonitor(active: press.combo != nil, handle: press.handle)
                .alignmentGuide(.firstTextBaseline) { $0[.firstTextBaseline] + (large ? theme.uiSize * 0.18 : 0) }
        }
    }

    private func oneLine(_ title: String) -> some View {
        HStack(spacing: theme.spacing.m) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                back
                if large { icon }
                Text(title)
                    .font(titleFont)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .fixedSize()
                badges
                lineMeta
            }
            Spacer(minLength: theme.spacing.xl)
            if let field = node.headerField {
                SDUINodeView(node: field.node)
                    .equatable()
                    .environment(\.sduiGutter, false)
                    .frame(width: Self.filterWidth)
            }
            ForEach(node.headerBar) { child in
                SDUINodeView(node: child.node).equatable()
                    .fixedSize()
            }
            let menu = node.headerButtons.filter { $0.node.bool("overflow") == true }
            if !menu.isEmpty {
                HeaderMoreMenu(id: "\(node.id ?? "header").more", actions: menu.map(\.node))
            }
            corner
        }
        .padding(.trailing, trailingInset)
    }

    private func stacked(_ title: String) -> some View {
        let session = node.string("status") != nil
        let inline = width >= Self.inlineCaptionWidth
        return VStack(alignment: .leading, spacing: theme.spacing.l) {
            if !session, node.string("field") == nil || form == nil, !node.headerBadges().isEmpty {
                ViewThatFits(in: .horizontal) {
                    HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                        titleLine(title)
                            .fixedSize()
                        badges
                        if large, metaInline { lineMeta }
                        Spacer(minLength: 0)
                        if !large, metaInline { lineMeta }
                        corner
                    }
                    HStack(alignment: .top, spacing: theme.spacing.m) {
                        VStack(alignment: .leading, spacing: theme.spacing.s) {
                            titleLine(title)
                            HStack(spacing: theme.spacing.m) { badges }
                        }
                        Spacer(minLength: 0)
                        if metaInline { lineMeta }
                        corner
                    }
                }
                .padding(.trailing, trailingInset)
            } else {
                titleRow(title, session: session, inline: inline)
            }
            if !metaInline, let meta = node.string("meta") {
                Text(meta)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            stateLine
            if !node.headerEnd.isEmpty {
                waysRow
            } else if node.headerField != nil || !node.headerButtons.isEmpty {
                Group {
                    if width > 0 && width < 480 {
                        overflowRow
                    } else {
                        ViewThatFits(in: .horizontal) {
                            HStack(spacing: theme.spacing.m) {
                                filter
                                let bar = node.headerBar
                                ForEach(bar.filter { $0.node.string("variant") != "danger" }) { child in
                                    SDUINodeView(node: child.node).equatable()
                                }
                                let danger = bar.filter { $0.node.string("variant") == "danger" }
                                let menu = node.headerButtons.filter { $0.node.bool("overflow") == true }
                                if !danger.isEmpty || !menu.isEmpty {
                                    Spacer(minLength: theme.spacing.m)
                                }
                                ForEach(danger) { child in
                                    SDUINodeView(node: child.node).equatable()
                                }
                                if !menu.isEmpty {
                                    HeaderMoreMenu(id: "\(node.id ?? "header").more", actions: menu.map(\.node))
                                }
                            }
                            overflowRow
                        }
                    }
                }
                .padding(.leading, plainStart ? -theme.gutter : 0)
            }
        }
    }

    @ViewBuilder
    private var stateLine: some View {
        if let state = node.headerState {
            let place = Text(state.place)
                .font(theme.strong)
                .foregroundStyle(theme.foreground)
            let text = state.text.map {
                Text($0)
                    .font(theme.ui)
                    .foregroundStyle(theme.tone(state.tone) ?? theme.text2)
            }
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) { place.fixedSize(); text?.fixedSize() }
                VStack(alignment: .leading, spacing: theme.spacing.xs) { place.wholeText(); text?.wholeText() }
            }
            .help([state.place, state.text].compactMap { $0 }.joined(separator: " · "))
            .accessibilityElement(children: .combine)
        }
    }

    private var waysRow: some View {
        let ways = node.headerWays
        let end = node.headerEnd
        let menu = node.headerButtons.filter { $0.node.bool("overflow") == true }
        return ViewThatFits(in: .horizontal) {
            HStack(spacing: theme.spacing.m) {
                buttons(ways)
                Spacer(minLength: theme.spacing.xl)
                buttons(end)
                more(menu)
            }
            HStack(spacing: theme.spacing.m) {
                buttons(ways)
                Spacer(minLength: theme.spacing.m)
                more(end + menu)
            }
            HStack(alignment: .top, spacing: theme.spacing.m) {
                FlowLayout(spacing: theme.spacing.m) { buttons(ways) }
                    .layoutPriority(1)
                Spacer(minLength: 0)
                more(end + menu)
            }
        }
    }

    private func buttons(_ children: [SDUIChild]) -> some View {
        ForEach(children) { child in
            SDUINodeView(node: child.node).equatable()
                .fixedSize()
        }
    }

    @ViewBuilder
    private func more(_ children: [SDUIChild], unseen: Bool = false) -> some View {
        if !children.isEmpty {
            HeaderMoreMenu(id: "\(node.id ?? "header").more", actions: children.map(\.node), unseen: unseen)
        }
    }

    private func titleRow(_ title: String, session: Bool, inline: Bool) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
            back
            icon
            if let field = node.string("field"), form != nil {
                HeaderTitleField(title: title, field: field, error: node.string("error").flatMap { $0.isEmpty ? nil : $0 })
                    .layoutPriority(1)
            } else {
                Text(title)
                    .font(titleFont)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(2)
                    .truncationMode(.label)
                    .fixedSize(horizontal: false, vertical: true)
                    .help(title)
                    .layoutPriority(1)
            }
            if !session { badges }
            if large, metaInline { lineMeta }
            Spacer(minLength: 0)
            if !large, metaInline { lineMeta }
            if session {
                if let pill = node.headerPill {
                    HeaderPillView(node: pill.node)
                }
                badges
                stop(compact: !inline)
            }
            corner
        }
        .padding(.leading, -iconHang)
        .padding(.trailing, trailingInset)
    }

    @ViewBuilder
    private var lineMeta: some View {
        if let meta = node.string("meta") {
            Text(meta)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .lineLimit(1)
                .fixedSize()
        }
    }

    @ViewBuilder
    private var corner: some View {
        if let corner = node.headerCorner {
            SDUINodeView(node: corner.node)
                .equatable()
                .fixedSize()
        }
    }

    private func titleLine(_ title: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
            back
            icon
            Text(title)
                .font(titleFont)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.label)
                .help(title)
        }
        .padding(.leading, -iconHang)
    }

    private var badges: some View {
        ForEach(Array(node.headerBadges().enumerated()), id: \.offset) { _, badge in
            if let id = badge.id, let action = badge.action {
                HeaderBadgeButton(badge: badge, id: id, action: action)
            } else {
                BadgeLabel(text: badge.text, tone: theme.tone(badge.tone), outline: badge.outline, icon: badge.icon)
                    .fixedSize()
                    .help(badge.help ?? "")
            }
        }
    }

    @ViewBuilder
    private func stop(compact: Bool) -> some View {
        if let stop = node.headerStop {
            SDUINodeView(node: compact ? Self.iconOnly(stop.node) : stop.node)
                .equatable()
                .fixedSize()
        }
    }

    private static func iconOnly(_ button: SDUINode) -> SDUINode {
        var props = button.props
        props["iconOnly"] = .bool(true)
        return SDUINode(type: button.type, id: button.id, props: props)
    }

    @ViewBuilder
    private var filter: some View {
        if let field = node.headerField {
            SDUINodeView(node: field.node)
                .equatable()
                .environment(\.sduiGutter, false)
                .frame(maxWidth: Self.filterWidth - theme.gutter * 2)
                .padding(.trailing, theme.gutter)
        }
    }

    private static let filterWidth: CGFloat = 220

    private var overflowRow: some View {
        let actions = node.headerOverflow()
        return HStack(alignment: .top, spacing: theme.spacing.m) {
            filter
            FlowLayout(spacing: theme.spacing.m) {
                ForEach(actions.shown) { child in
                    SDUINodeView(node: child.node)
                }
            }
            .layoutPriority(1)
            if !actions.more.isEmpty {
                Spacer(minLength: 0)
                HeaderMoreMenu(id: "\(node.id ?? "header").more", actions: actions.more.map(\.node))
            }
        }
    }
}

private struct HeaderTitleField: View {
    let title: String
    let field: String
    let error: String?

    @State private var editing = false
    @State private var text = ""
    @State private var committed: String?
    @State private var hovering = false
    @State private var keyboardFocus = false
    @FocusState private var focused: Bool
    @FocusState private var fieldFocused: Bool
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.theme) private var theme

    private static let placeholder = "Title"

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            if editing {
                TextField("", text: $text)
                    .fieldHint(Self.placeholder, shown: text.isEmpty)
                    .textFieldStyle(.plain)
                    .font(theme.heading)
                    .foregroundStyle(theme.foreground)
                    .padding(.horizontal, theme.spacing.m)
                    .frame(maxWidth: .infinity, minHeight: theme.control)
                    .fieldChrome(focused: fieldFocused, error: error)
                    .focused($fieldFocused)
                    .onSubmit { commit(refocus: true) }
                    .onExitCommand(perform: cancel)
                    .onChange(of: fieldFocused) { _, now in
                        if !now { commit(refocus: false) }
                    }
                    .onAppear { DispatchQueue.main.async { fieldFocused = true } }
            } else {
                Button(action: edit) { label }
                    .buttonStyle(.plain)
                    .focusable()
                    .focusEffectDisabled()
                    .focused($focused)
                    .onChange(of: focused) { _, now in
                        keyboardFocus = now && !ButtonNodeView.mouseEvents.contains(NSApp.currentEvent?.type ?? .keyDown)
                    }
                    .onKeyPress(keys: [.return]) { _ in
                        edit()
                        return .handled
                    }
                    .onHover { hovering = $0 }
                    .accessibilityLabel(shown)
                    .accessibilityHint("Edit title")
                if let error {
                    Text(error)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.dangerInk)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .help(error)
                }
            }
        }
        .onChange(of: title, initial: true) { _, value in
            committed = nil
            if !editing { form?.values[field] = .string(value) }
        }
    }

    private var shown: String { committed ?? title }

    private var label: some View {
        Text(shown.isEmpty ? Self.placeholder : shown)
            .font(theme.heading)
            .foregroundStyle(shown.isEmpty ? theme.muted : theme.foreground)
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
            .help(shown)
            .background {
                RoundedRectangle(cornerRadius: theme.radius.s)
                    .fill(hovering ? theme.hover : .clear)
                    .padding(.horizontal, -theme.spacing.xs)
            }
            .overlay {
                if keyboardFocus && focused {
                    RoundedRectangle(cornerRadius: theme.radius.s + ButtonNodeView.ringGap)
                        .stroke(theme.accent, lineWidth: theme.focusRing)
                        .padding(.horizontal, -theme.spacing.xs - ButtonNodeView.ringGap)
                        .padding(.vertical, -ButtonNodeView.ringGap)
                }
            }
            .contentShape(Rectangle())
    }

    private func edit() {
        text = shown
        editing = true
    }

    private func cancel() {
        editing = false
        refocus()
    }

    private func refocus() {
        DispatchQueue.main.async { focused = true }
    }

    private func commit(refocus: Bool) {
        guard editing else { return }
        editing = false
        if refocus { self.refocus() }
        guard text != shown else { return }
        committed = text
        form?.touch(field)
        form?.values[field] = .string(text)
        if form?.autosave == true {
            form?.edited()
        } else if refocus {
            form?.submit()
        }
    }
}

struct HeaderMoreMenu: View {
    let id: String
    let actions: [SDUINode]
    var unseen = false

    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.sduiClientAction) private var clientAction
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.theme) private var theme

    @Environment(\.quietKeys) private var quietKeys

    @State private var shown: String?
    @State private var popover = SDUIPopover()

    private func form(of node: SDUINode) -> SDUINode? { node.children.first { $0.type == "form" } }

    private var held: String? { actions.first { $0.bool("open") == true && form(of: $0) != nil }?.id }

    private var shownForm: SDUINode? {
        shown.flatMap { id in actions.first { $0.id == id } }.flatMap(form)
    }

    private func close() {
        guard let id = shown else { return }
        shown = nil
        guard held == id, let node = actions.first(where: { $0.id == id }) else { return }
        dispatch(node, .named(node.string("action") ?? id, .object(["open": .bool(false)])))
    }

    var body: some View {
        let presses = actions.map { node in
            ButtonPress(node: node, dispatch: dispatch, form: form, open: form(of: node) == nil ? nil : { shown = node.id }, client: clientAction)
        }
        Group {
            if unseen {
                Color.clear.frame(width: 0, height: theme.control)
            } else if quietKeys {
                ActionMenuButton(entries: presses.map(ActionMenuEntry.init))
            } else {
                menu(presses)
            }
        }
        .background {
            ForEach(Array(presses.enumerated()), id: \.offset) { _, press in
                Color.clear.keyMonitor(active: press.combo != nil && !press.disabled && shownForm == nil, overTerminals: press.combo?.passesTerminals == true, handle: press.handle)
            }
        }
        .keyMonitor(active: shownForm != nil, handle: popover.handle)
        .popover(isPresented: Binding(get: { shownForm != nil }, set: { if !$0 { close() } }), arrowEdge: .bottom) {
            if let shownForm {
                SDUIPopoverView(form: shownForm, popover: popover)
            }
        }
        .onAppear { popover.dismiss = close }
        .onChange(of: held, initial: true) { old, now in
            popover.dismiss = close
            if let now { shown = now } else if shown == old { shown = nil }
        }
        .testMenu(id, quietKeys ? presses.map { ActionMenuEntry($0).layout } : presses.map { LayoutMenuItem(title: title($0), enabled: !$0.disabled, destructive: $0.node.string("variant") == "danger") })
    }

    private func menu(_ presses: [ButtonPress]) -> some View {
        Menu {
            ForEach(Array(presses.enumerated()), id: \.offset) { _, press in
                Button(role: press.node.string("variant") == "danger" ? .destructive : nil, action: press.click) {
                    Text(title(press))
                }
                .disabled(press.disabled)
            }
        } label: {
            Image(systemName: "ellipsis")
                .font(theme.ui)
                .foregroundStyle(theme.text2)
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .frame(height: theme.control)
        .environment(\.colorScheme, theme.isDark ? .dark : .light)
        .help("More actions")
    }

    private func title(_ press: ButtonPress) -> String {
        let label = press.loading ?? press.node.string("label") ?? ""
        let key = press.combo?.label ?? ShortcutOverrides.shared.label(press.node.string("hint"), slot: dispatch.slot)
        return key.map { "\(label)    \($0)" } ?? label
    }
}

struct EmptyNodeView: View {
    let node: SDUINode

    init(node: SDUINode) {
        self.node = node
    }

    init(text: String) {
        node = SDUINode(type: "empty", props: ["text": .string(text)])
    }

    @Environment(\.theme) private var theme

    @Environment(\.railKeys) private var railKeys
    @Environment(\.quietKeys) private var quietKeys

    private var center: Bool { node.bool("center") == true }
    private var middle: Bool { center && quietKeys }

    private var note: String? {
        guard let text = node.string("note") else { return nil }
        guard let key = node.string("noteSection").flatMap({ railKeys[$0] }) else { return text }
        return text + " " + key
    }

    var body: some View {
        VStack(alignment: center ? .center : .leading, spacing: middle ? theme.spacing.xl : theme.spacing.m) {
            if node.bool("loading") == true {
                ProgressView()
                    .controlSize(.small)
            } else if let icon = node.string("icon") {
                Image(systemName: SymbolName.resolve(icon))
                    .font(.system(size: 16))
                    .foregroundStyle(theme.muted)
            }
            if let title = node.string("title") {
                Text(title)
                    .font(middle ? theme.page : theme.strong)
                    .foregroundStyle(theme.foreground)
            }
            Text(node.string("text") ?? "")
                .font(theme.ui)
                .foregroundStyle(middle ? theme.text2 : theme.muted)
                .multilineTextAlignment(center ? .center : .leading)
                .fixedSize(horizontal: false, vertical: true)
            if let hint = node.string("hint") {
                Text(hint)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.text2)
                    .textSelection(.enabled)
                    .padding(.horizontal, theme.spacing.m)
                    .padding(.vertical, theme.spacing.xs)
                    .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(theme.surface2))
            }
            SDUIChildren(node: node)
            if let note {
                Text(note)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.tone(node.string("noteTone")) ?? theme.muted)
                    .multilineTextAlignment(center ? .center : .leading)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .frame(maxWidth: center ? Self.centredWidth : nil)
        .padding(theme.gutter * 2)
        .padding(.top, center && !middle ? theme.spacing.section * 2 : 0)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: middle ? .center : center ? .top : .topLeading)
    }

    static let centredWidth: CGFloat = 560
}

struct UnsupportedNodeView: View {
    let type: String

    @Environment(\.theme) private var theme

    var body: some View {
        Text("unsupported: \(type)")
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
    }
}

private struct HeaderTrailingInsetKey: EnvironmentKey {
    static let defaultValue: CGFloat = 0
}

private struct ButtonKeyHintKey: EnvironmentKey {
    static let defaultValue: String? = nil
}

private struct ButtonIsDefaultKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    var headerTrailingInset: CGFloat {
        get { self[HeaderTrailingInsetKey.self] }
        set { self[HeaderTrailingInsetKey.self] = newValue }
    }

    var buttonKeyHint: String? {
        get { self[ButtonKeyHintKey.self] }
        set { self[ButtonKeyHintKey.self] = newValue }
    }

    var buttonIsDefault: Bool {
        get { self[ButtonIsDefaultKey.self] }
        set { self[ButtonIsDefaultKey.self] = newValue }
    }
}
