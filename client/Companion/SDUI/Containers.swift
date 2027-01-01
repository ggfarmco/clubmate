import SwiftUI

import ClubmateShared
import CompanionKit

struct StackNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.pageNote) private var pageNote
    @Environment(\.sduiInset) private var inset
    @Environment(\.sduiFormRow) private var formRow
    @Environment(\.sduiPage) private var page
    @Environment(\.sectionLine) private var sectionLine
    @Environment(\.documentReading) private var reading
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.readingView) private var readingView
    @Environment(\.sduiRowHeight) private var panelRows
    @Environment(\.sduiFlush) private var flush
    @Environment(\.sduiQuiet) private var quiet
    @Environment(\.livePage) private var livePage
    @Environment(\.pageScroll) private var framed
    @Environment(\.textTitle) private var textTitle
    @Environment(\.sduiInScroll) private var inScroll
    /// The second row starts under the words of the first, after its icon.
    @ScaledMetric private var iconLead: CGFloat = 28
    @ScaledMetric(relativeTo: .subheadline) private var labelWidth: CGFloat = 44
    @Environment(\.dynamicTypeSize) private var typeSize

    private var frame: PageParts? {
        quiet && framed == nil && livePage ? PageParts(node) : nil
    }

    static let footInsets = (top: CGFloat(12), sides: CGFloat(20), bottom: CGFloat(20))

    static func chromeBar(_ node: SDUINode) -> Bool {
        node.string("inset") == "bar" && node.children.allSatisfy { ["text", "spacer", "icon"].contains($0.type) || $0.string("clientAction") != nil }
    }

    /// The name of the page scrolls away with its text: its header is in the scrolled part, not above it.
    private var headed: Bool {
        guard livePage, !inScroll, node.type == "stack", node.string("direction") != "horizontal", let first = node.children.first, first.isPageHeader, first.string("title") == textTitle, textTitle != nil else { return false }
        return node.children.last?.type == "scroll" && !node.children.dropLast().contains(where: \.scrollsItself)
    }

    private var gap: CGFloat? {
        node.props["gap"]?.numberValue.map { CGFloat($0) }
    }

    private var iconLine: Bool {
        node.children.map(\.type) == ["icon", "text"]
    }

    private var row: some View {
        HStack(alignment: iconLine || node.labelsLines ? .firstTextBaseline : .center, spacing: gap ?? 8) {
            ForEach(node.identifiedChildren) { child in
                if child.node.type == "spacer" {
                    Spacer(minLength: 0)
                } else {
                    SDUINodeView(node: child.node, context: context)
                        .layoutPriority(child.node.props["lines"]?.numberValue == 1 ? -1 : 0)
                }
            }
        }
    }

    /// A label and its text. The texts of all such rows start at one edge.
    private var labelled: some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 12))
        return layout {
            SDUINodeView(node: node.children[0], context: context)
                .frame(width: typeSize.isAccessibilitySize ? nil : labelWidth, alignment: .leading)
            SDUINodeView(node: node.children[1], context: context)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .environment(\.sduiInset, 0)
        .padding(.horizontal, inset)
        .accessibilityElement(children: .combine)
    }

    private static func buttons(_ node: SDUINode) -> Bool {
        node.type == "button" || node.type == "stack" && !node.children.isEmpty && node.children.allSatisfy(buttons)
    }

    /// The icon buttons that end a row, such as the × that closes it.
    private var endButtons: [SDUIChild] {
        let end = node.identifiedChildren.reversed().prefix { $0.node.type == "button" && $0.node.bool("iconOnly") == true }
        return end.count < node.children.count ? end.reversed() : []
    }

    /// The narrow form of such a row: the first text keeps the buttons on its line, the rest goes below.
    private func closed(by end: [SDUIChild]) -> some View {
        let before = node.identifiedChildren.dropLast(end.count).filter { $0.node.type != "spacer" }
        let first = before.firstIndex { $0.node.type == "text" } ?? before.count - 1
        let lead = before.prefix(first + 1)
        let rest = before.dropFirst(first + 1)
        return VStack(alignment: .leading, spacing: gap ?? 8) {
            HStack(spacing: gap ?? 8) {
                ForEach(lead) { SDUINodeView(node: $0.node, context: context) }
                Spacer(minLength: 0)
                ForEach(end) { SDUINodeView(node: $0.node, context: context) }
            }
            if !rest.isEmpty {
                FlowLayout(spacing: gap ?? 8, centred: true) {
                    ForEach(rest) { SDUINodeView(node: $0.node, context: context) }
                }
            }
        }
    }

    private var horizontal: some View {
        Group {
            if node.bool("twoRows") == true, node.children.count == 2, endButtons.isEmpty {
                ViewThatFits(in: .horizontal) {
                    if node.children[1].children.contains(where: { $0.type == "spacer" }) {
                        // The spacer takes the free width, so the two halves stand together.
                        HStack(spacing: gap ?? 8) {
                            SDUINodeView(node: node.children[0], context: context).fixedSize()
                            SDUINodeView(node: node.children[1], context: context)
                        }
                    } else {
                        row
                    }
                    VStack(alignment: .leading, spacing: 4) {
                        SDUINodeView(node: node.children[0], context: context)
                        SDUINodeView(node: node.children[1], context: context)
                            .padding(.leading, Self.buttons(node.children[1]) ? 0 : node.children[0].children.first?.type == "icon" ? iconLead : 16)
                    }
                }
            } else if iconLine || node.children.contains(where: { $0.props["lines"]?.numberValue == 1 }) {
                row
            } else {
                ViewThatFits(in: .horizontal) {
                    row
                    if node.children.contains(where: { $0.string("short") != nil }) {
                        row.environment(\.sduiShort, true)
                    }
                    if endButtons.isEmpty {
                        FlowLayout(spacing: gap ?? 8, centred: true) { SDUIChildren(node: node, context: context) }
                    } else {
                        closed(by: endButtons)
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .fixedSize(horizontal: false, vertical: node.children.contains { $0.type == "divider" })
        .environment(\.sduiInset, 0)
        .environment(\.sduiFilterRow, node.children.allSatisfy { $0.type == "select" })
        .padding(.horizontal, inset)
    }

    private func noted(_ header: AnyView?) -> AnyView? {
        guard header != nil || pageNote != nil else { return nil }
        return AnyView(VStack(spacing: 0) {
            if let pageNote {
                if PadLayout.on(sizeClass) {
                    PadProse(aside: aside) { pageNote.environment(\.noteInset, 0) }
                } else {
                    pageNote
                }
            }
            header
        }
        .coordinateSpace(.named(PageHeaderColumn.space)))
    }

    private var aside: Bool {
        !readingView && PadLayout.hasAside(node.pageDocument?.document.string("html"))
    }

    private func pageHeader(_ header: SDUINode, document: SDUINode, page: SDUIPage) -> AnyView? {
        let pad = PadLayout.on(sizeClass)
        if pad || document.string("kind") != "artifact" {
            return AnyView(PageHeaderColumn(title: page.title, meta: PageHeaderColumn.meta(sectionLine, header.string("meta")), badges: header.headerBadges(), aside: aside, pad: pad, reading: reading))
        }
        let inline = PageHeaderInline(node: header, page: page, sectionLine: sectionLine, titled: false)
        return inline.isEmpty ? nil : AnyView(inline)
    }

    var body: some View {
        if node.children.first?.id == "decisions" || headed {
            ScrollNode(node: node, context: context)
        } else if panelRows != nil, Self.chromeBar(node) {
            EmptyView()
        } else if let frame {
            if let decision = frame.decision {
                SDUINodeView(node: decision, context: context).environment(\.pageParts, frame)
            } else {
                PageFrame(parts: frame, context: context)
            }
        } else if context.layout == .card, node.bool("labelled") == true, node.children.count == 2, node.children.allSatisfy({ $0.type == "text" }) {
            labelled
        } else if flush || node.flushStack {
            FlushStack(node: node, context: context)
                .scrollsUnlessNested(node)
        } else if let page, let parts = node.pageDocument {
            DocumentNode(node: parts.document, context: context, header: noted(pageHeader(parts.header, document: parts.document, page: page)))
                .modifier(PageHeaderBar(node: parts.header, context: context, find: page.find, document: parts.document))
        } else if let choice = node.inlineChoice {
            InlineChoiceRow(label: choice.label, select: choice.select, notes: choice.notes, context: context)
        } else if let fold = node.fold {
            FoldRow(id: node.id ?? "", fold: fold, context: context)
        } else if node.toggleColumns != nil || !node.children.isEmpty && node.children.allSatisfy({ $0.fold != nil }) {
            RowsCard(rows: node.identifiedChildren, context: context)
        } else if formRow, let key = node.propertyKey {
            PropertyRow(node: node, key: key, context: context)
        } else if panelRows != nil, node.string("inset") == "bar" {
            VStack(spacing: 0) {
                horizontal
                Divider()
            }
            .background(Color.surface1)
        } else if node.string("inset") == "folds" {
            FoldsCard(node: node, context: context)
        } else if node.string("direction") == "horizontal" {
            horizontal
        } else if panelRows != nil, node.string("inset") == "foot" {
            VStack(alignment: .leading, spacing: gap ?? 6) { SDUIChildren(node: node, context: context) }
                .environment(\.sduiInset, 0)
                .padding(.top, Self.footInsets.top)
                .padding(.horizontal, Self.footInsets.sides)
                .padding(.bottom, Self.footInsets.bottom)
                .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            VStack(alignment: .leading, spacing: gap ?? 12) { SDUIChildren(node: node, context: context) }
                .frame(maxWidth: .infinity, alignment: .leading)
                .scrollsUnlessNested(node)
        }
    }
}

/// A key at the left and its control at the right, or under the key when the two do not fit in one line.
private struct PropertyRow: View {
    let node: SDUINode
    let key: SDUINode
    let context: SDUIContext
    @State private var room = 0.0
    @State private var wanted = 0.0
    @Environment(\.fieldKeys) private var keys
    @Environment(\.sduiForm) private var form
    @Environment(\.dynamicTypeSize) private var textSize

    private var control: SDUINode? { node.children.last }
    private var typed: Bool { control?.type == "textField" }

    /// The chosen option of a select, which it shows whole.
    private var words: String {
        guard let control, control.type == "select" else { return "" }
        let chosen = control.id.flatMap { form?.values[$0]?.stringValue } ?? control.string("value")
        return control.options().first { $0.value == chosen }?.label ?? ""
    }

    /// The text fields of a card stack together; a select only when its own row is too narrow.
    private var stacked: Bool {
        if typed { return keys?.stacked == true }
        return textSize.isAccessibilitySize && control?.type == "select" || room > 0 && wanted > room
    }

    var body: some View {
        // AnyLayout keeps the control's own state when the row changes shape.
        let layout = stacked ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4))
                             : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 12))
        layout {
            Text(key.string("text") ?? "")
                .foregroundStyle(Color.captionInk)
                .lineLimit(stacked ? nil : 1)
                .frame(width: typed && !stacked ? keys?.width : nil, alignment: .leading)
            if !stacked, !typed { Spacer(minLength: 8) }
            ForEach(node.identifiedChildren.dropFirst()) { child in
                SDUINodeView(node: child.node, context: context)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onGeometryChange(for: Double.self) { $0.size.width } action: { room = $0 }
        .background(alignment: .leading) {
            if !words.isEmpty {
                HStack(spacing: 12) {
                    Text(key.string("text") ?? "")
                    Spacer(minLength: 8)
                    HStack(spacing: 6) {
                        Text(words)
                        Image(systemName: "chevron.up.chevron.down").font(.footnote.weight(.semibold))
                    }
                }
                .fixedSize()
                .hidden()
                .onGeometryChange(for: Double.self) { $0.size.width } action: { wanted = $0 }
            }
        }
    }
}

extension SDUINode {
    private static let scrolling: Set<String> = ["scroll", "split", "list", "tree", "table", "transcript", "decision", "board"]

    /// The page ends with an empty state that stands in the middle of the free space.
    var centresEmpty: Bool {
        type == "empty" ? bool("center") == true : ["stack", "scroll", "keys"].contains(type) && children.last?.centresEmpty == true
    }

    var scrollsItself: Bool {
        if Self.scrolling.contains(type) { return true }
        if type == "document", string("size") != "fit" { return true }
        if type == "timedays" { return false }
        return children.contains(where: \.scrollsItself)
    }
}

/// An empty state in the middle needs a page as high as the free space. A page with larger text still scrolls.
struct FillsScroll: ViewModifier {
    let on: Bool
    @State private var room = 0.0

    func body(content: Content) -> some View {
        content
            .frame(minHeight: on ? room : nil, alignment: .top)
            .background(alignment: .top) {
                if on {
                    Color.clear
                        .containerRelativeFrame(.vertical)
                        .onGeometryChange(for: Double.self) { $0.size.height } action: { room = $0 }
                }
            }
    }
}

private struct ScrollsUnlessNested: ViewModifier {
    let node: SDUINode
    @Environment(\.sduiInScroll) private var inScroll
    @Environment(\.sduiFramed) private var framed

    func body(content: Content) -> some View {
        if inScroll || framed || node.scrollsItself {
            content.environment(\.sduiFramed, true)
        } else {
            ScrollView {
                content.padding(.vertical, 12).modifier(FillsScroll(on: node.centresEmpty)).coordinateSpace(.named(PageHeaderColumn.space))
            }
            .modifier(ReadingScroll())
            .scrollDismissesKeyboard(.interactively)
            .dismissesLiveField()
            .environment(\.sduiInScroll, true)
        }
    }
}

extension View {
    func scrollsUnlessNested(_ node: SDUINode) -> some View {
        modifier(ScrollsUnlessNested(node: node))
    }
}

struct SplitNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.horizontalSizeClass) private var size
    @Environment(\.sduiInScroll) private var inScroll

    var body: some View {
        if size == .regular, node.string("direction") == "horizontal" {
            let children = node.identifiedChildren
            HStack(alignment: .top, spacing: 0) {
                ForEach(Array(children.enumerated()), id: \.element.id) { index, child in
                    if index > 0 { Divider() }
                    pane(child)
                        .frame(maxWidth: node.bool("aside") == true && index == children.count - 1 ? 320 : .infinity)
                }
            }
        } else {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(node.identifiedChildren.enumerated()), id: \.element.id) { index, child in
                    if index > 0 { Divider().padding(.vertical, inScroll ? 12 : 0) }
                    pane(child)
                }
            }
        }
    }

    private func pane(_ child: SDUIChild) -> some View {
        SDUINodeView(node: child.node, context: context)
            .fixedSize(horizontal: false, vertical: inScroll)
            .frame(maxWidth: .infinity, maxHeight: inScroll ? nil : .infinity, alignment: .topLeading)
    }
}

struct ScrollNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.sduiInScroll) private var inScroll
    @Environment(\.sduiColumn) private var width

    var body: some View {
        let column = VStack(alignment: .leading, spacing: 12) { SDUIChildren(node: node, context: context) }
            .frame(maxWidth: width, alignment: .topLeading)
            .frame(maxWidth: .infinity, alignment: .topLeading)
        if context.layout == .home, let home = node.children.first,
           home.children.contains(where: { $0.id == "boards/touch" }) {
            FactoryHome(node: home, context: context)
        } else if inScroll {
            column
        } else {
            ScrollView {
                column.padding(.vertical, 12).modifier(FillsScroll(on: node.centresEmpty)).coordinateSpace(.named(PageHeaderColumn.space))
            }
            .modifier(ReadingScroll())
            .scrollDismissesKeyboard(.interactively)
            .dismissesLiveField()
            .environment(\.sduiInScroll, true)
        }
    }
}

struct CardNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.sduiInset) private var inset
    @Environment(\.sduiQuiet) private var quiet
    @Environment(\.dockRoom) private var room

    var body: some View {
        if quiet, let tone = Color.toneFill(node.string("tone")) { barred(tone) } else { filled }
    }

    private func barred(_ tone: Color) -> some View {
        VStack(alignment: .leading, spacing: 10) { SDUIChildren(node: node, context: context) }
            .environment(\.sduiInset, 0)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(14)
            .padding(.leading, 3)
            .background(Color.surface1)
            .overlay(alignment: .leading) { Rectangle().fill(tone).frame(width: 3) }
            .clipShape(.rect(cornerRadius: 12))
            .padding(.horizontal, inset)
    }

    /// The place after the fields of a question, where its row of answers starts.
    private var answers: Int? { room == nil ? nil : node.answersFrom }

    private func parts(_ children: some RandomAccessCollection<SDUIChild>) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            if let icon = node.string("icon") {
                Image(systemName: icon)
                    .foregroundStyle(Color.tone(node.string("tone")) ?? Color.captionInk)
            }
            VStack(alignment: .leading, spacing: 10) {
                ForEach(children) { SDUINodeView(node: $0.node, context: context) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private var filled: some View {
        let tone = Color.toneFill(node.string("tone"))
        let children = node.identifiedChildren
        return Group {
            if let answers {
                PinnedAnswers(around: 32) {
                    parts(children[..<answers])
                } foot: { _ in
                    ForEach(children[answers...]) { QuestionFoot(row: $0.node, context: context) }
                }
            } else {
                parts(children)
            }
        }
        .environment(\.sduiInset, 0)
        .padding(16)
        .background {
            RoundedRectangle(cornerRadius: 20).fill(Color.surface1)
            if let tone { RoundedRectangle(cornerRadius: 20).fill(tone.opacity(0.15)) }
        }
        .clipShape(.rect(cornerRadius: 20))
        .overlay {
            if let tone { RoundedRectangle(cornerRadius: 20).strokeBorder(tone.opacity(0.55), lineWidth: 1) }
        }
        .padding(.horizontal, inset)
    }
}

extension SDUINode {
    /// A question has one row of answers after the fields, which are in a `scroll` of their own height.
    var answersFrom: Int? {
        guard let fields = children.firstIndex(where: { $0.type == "scroll" && $0.bool("fit") == true }),
              fields + 2 == children.count, children[fields + 1].string("direction") == "horizontal" else { return nil }
        return fields + 1
    }
}

struct FormNode: View {
    let node: SDUINode
    let context: SDUIContext
    var shared: SDUIFormState?
    @Environment(\.dockRoom) private var room
    @Environment(\.choiceTiles) private var tiles
    @State private var own = SDUIFormState()
    @Environment(\.sduiInset) private var inset
    @Environment(DecisionDesk.self) private var desk: DecisionDesk?

    private var state: SDUIFormState { shared ?? desk?.form(node.id) ?? own }

    private struct Chunk: Identifiable {
        let id: String
        let rows: [SDUIChild]
        let grouped: Bool
    }

    private var chunks: [Chunk] {
        var chunks: [Chunk] = []
        for child in node.identifiedChildren {
            let grouped = Self.isRow(child.node) && !(tiles && child.node.type == "choice")
            if grouped, let last = chunks.last, last.grouped {
                chunks[chunks.count - 1] = Chunk(id: last.id, rows: last.rows + [child], grouped: true)
            } else {
                chunks.append(Chunk(id: child.id, rows: [child], grouped: grouped))
            }
        }
        return chunks
    }

    private static func isRow(_ node: SDUINode) -> Bool {
        if UIForm.fieldTypes.contains(node.type) { return true }
        guard node.type == "stack", node.string("direction") == "horizontal" else { return false }
        if node.children.first?.type == "text", node.children.first?.string("style") == "muted" { return true }
        return node.children.contains { UIForm.fieldTypes.contains($0.type) } && !node.children.contains { $0.type == "button" }
    }

    private var ask: AskInDoc? { FormHeaderAction(form: node).map { AskInDoc(action: $0, form: node) } }

    private var pins: Bool { room != nil && node.children.contains { $0.type == "card" && $0.answersFrom != nil } }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            if let ask, !pins {
                AskInDocButton(ask: ask, context: context).padding(.horizontal, inset)
            }
            ForEach(chunks) { chunk in
                if chunk.grouped {
                    RowsCard(rows: chunk.rows, context: context)
                } else {
                    ForEach(chunk.rows) { row in
                        SDUINodeView(node: row.node, context: context)
                            .padding(.horizontal, row.node.type == "button" ? inset : 0)
                            .modifier(NameAway(row: row.id))
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .scrollsUnlessNested(node)
        .environment(\.sduiForm, state)
        .environment(\.askInDoc, pins ? ask : nil)
        .onChange(of: node, initial: true) { state.update(node, context: context) }
        .onDisappear { state.flush() }
        .holdsScreen(when: state.unsent)
    }
}
