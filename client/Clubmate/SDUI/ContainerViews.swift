import Observation
import SwiftUI

import ClubmateDocument
import ClubmateKit
import ClubmateShared

struct StackNodeView: View {
    let node: SDUINode

    @Environment(\.formKeyWidth) private var keyWidth
    @Environment(\.sduiPopover) private var popover
    @Environment(\.formSheet) private var formSheet
    @Environment(\.theme) private var theme
    @Environment(\.sduiGutter) private var gutter
    @Environment(\.sduiInsetButtons) private var insetButtons
    @Environment(\.barNote) private var barNote
    @Environment(\.sduiHang) private var hang
    @Environment(\.sduiPage) private var page
    @Environment(\.captionHang) private var captionHang

    private var footer: Bool {
        (popover != nil || formSheet) && node.string("direction") == "horizontal" && !node.children.isEmpty && node.children.allSatisfy { $0.type == "button" }
    }

    private var gap: CGFloat {
        guard case .number(let value) = node.props["gap"] else { return 0 }
        return CGFloat(value)
    }

    private var alignment: HorizontalAlignment {
        switch node.string("align") {
        case "center": .center
        case "trailing": .trailing
        default: .leading
        }
    }

    private var propertyKey: SDUINode? {
        guard keyWidth != nil, node.string("direction") == "horizontal", node.children.count > 1, let first = node.children.first, first.type == "text", first.string("style") == "muted", node.children[1].type != "spacer" else { return nil }
        return first
    }

    /// The keys after the first one in a row with more than one field. Only the first key has a column of its own.
    private var innerKeys: Set<String> {
        let fields = node.identifiedChildren.dropFirst()
        return Set(zip(fields, fields.dropFirst()).filter { $0.node.type == "text" && $0.node.string("style") == "muted" && $1.node.type == "select" }.map(\.0.id))
    }

    static func buttons(_ node: SDUINode) -> Bool {
        node.type == "button" || node.type == "stack" && !node.children.isEmpty && node.children.allSatisfy(buttons)
    }

    static func filled(_ child: SDUINode) -> Bool {
        switch child.type {
        case "button": ["primary", "secondary", "danger"].contains(child.string("variant") ?? "")
        case "stack": child.string("direction") == "horizontal" && child.string("inset") == nil && child.children.contains(where: filled)
        default: false
        }
    }

    private var edgeButton: String? {
        guard page, gutter, node.string("inset") == nil, node.children.contains(where: { $0.type == "spacer" }), let last = node.identifiedChildren.last, Self.filled(last.node) else { return nil }
        return last.id
    }

    private var underTranscript: Set<String> {
        guard let transcript = node.children.firstIndex(where: { $0.type == "transcript" }) else { return [] }
        return Set(node.identifiedChildren.dropFirst(transcript + 1).filter { $0.node.type != "composer" }.map(\.id))
    }

    private static func priority(_ child: SDUINode) -> Double {
        if child.type == "text", ["strong", "title"].contains(child.string("style")) { return 1 }
        return child.string("short") == nil && child.props["lines"]?.numberValue != 1 ? 0 : -1
    }

    var body: some View {
        if node.bool("phoneOnly") == true {
            EmptyView()
        } else if let key = node.string("footer"), popover?.footer != key {
            EmptyView()
        } else if node.flushStack {
            FlushStack(node: node, gap: gap)
                .environment(\.sduiGutter, false)
                .environment(\.sduiFlush, true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, gutter ? theme.gutter : 0)
        } else {
            content
        }
    }

    @ViewBuilder
    private var content: some View {
        switch node.string("inset") {
        case "bar": bar
        case "page":
            stack
                .environment(\.sduiPage, true)
                .padding(.vertical, theme.spacing.xl)
                .frame(maxWidth: .infinity, alignment: .leading)
        case "reading", "sheet":
            let sheet = node.string("inset") == "sheet"
            stack
                .environment(\.sduiReading, true)
                .environment(\.sduiSheet, sheet)
                .environment(\.sduiGutter, false)
                .environment(\.theme, theme.withoutGutter())
                .font(theme.ui)
                .frame(maxWidth: CGFloat(FactorySection.readingMax), alignment: .leading)
                .frame(maxWidth: sheet ? .infinity : nil)
                .padding(.vertical, sheet ? theme.spacing.l : 0)
                .modifier(OnChatSheet())
        case "column":
            stack
                .environment(\.sduiGutter, false)
                .environment(\.theme, theme.withoutGutter())
                .environment(\.sduiFlush, true)
                .frame(maxWidth: theme.pageColumn, alignment: .leading)
                .padding(.vertical, theme.spacing.l)
                .modifier(OnChatSheet())
        case "foot":
            stack
                .environment(\.sduiGutter, false)
                .padding(.top, theme.spacing.l + theme.spacing.xs)
                .padding(.horizontal, theme.spacing.xl)
                .padding(.bottom, theme.spacing.xl)
                .frame(maxWidth: .infinity, alignment: .leading)
        case "hang":
            stack
                .environment(\.sduiHang, theme.hang)
                .padding(.leading, theme.hang)
                .padding(.trailing, theme.gutter)
        case "event":
            stack
                .environment(\.sduiGutter, false)
                .padding(.leading, theme.gutter + theme.eventColumn - theme.eventLead + (EventRow.leadWidth([], widest: node.string("lead"), theme: theme) ?? theme.eventLead))
                .padding(.trailing, theme.gutter)
        default: stack
        }
    }

    private var bar: some View {
        VStack(alignment: .leading, spacing: 0) {
            stack
                .environment(\.sduiGutter, false)
                .padding(.leading, theme.spacing.xl)
                .padding(.trailing, theme.spacing.m)
                .frame(maxWidth: .infinity, minHeight: theme.control + theme.spacing.m, maxHeight: theme.control + theme.spacing.m, alignment: .leading)
                .background(theme.surface1)
                .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
            if let barNote, node.bool("notes") == true {
                BarNoteView(note: barNote)
            }
        }
    }

    @ViewBuilder private var stack: some View {
        if let choice = node.inlineChoice {
            InlineChoiceRow(label: choice.label, select: choice.select, notes: choice.notes)
        } else if let columns = node.toggleColumns {
            ToggleColumns(node: node, columns: columns)
        } else if let fold = node.fold {
            FoldRow(id: node.id ?? "", fold: fold)
        } else if !node.children.isEmpty, node.children.allSatisfy({ $0.fold != nil }) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(node.identifiedChildren) { child in
                    if child.id != node.identifiedChildren.first?.id { theme.border.frame(height: 1) }
                    SDUINodeView(node: child.node).equatable()
                }
            }
        } else if let keyWidth, let key = propertyKey {
            HStack(alignment: .firstTextBaseline, spacing: gap) {
                SDUINodeView(node: key)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .help(key.string("text") ?? "")
                    .frame(width: keyWidth, alignment: .leading)
                ForEach(node.identifiedChildren.dropFirst()) { child in
                    SDUINodeView(node: child.node).equatable()
                        .padding(.leading, gutter && child.node.type == "button" && Self.filled(child.node) && child.id == node.identifiedChildren.dropFirst().first?.id ? theme.gutter : 0)
                        .padding(.horizontal, innerKeys.contains(child.id) ? max(0, theme.spacing.l - gap) : 0)
                }
            }
            .frame(minHeight: hang > 0 ? theme.control : nil)
            .environment(\.formKeyWidth, nil)
        } else if footer {
            HStack(spacing: theme.spacing.m) {
                Spacer(minLength: 0)
                ForEach(node.identifiedChildren) { child in
                    SDUINodeView(node: child.node)
                        .equatable()
                        .environment(\.buttonKeyHint, formSheet ? FormSheetHost.hint(child.node) : nil)
                }
            }
            .frame(maxWidth: .infinity)
        } else if let from = node.props["wideFrom"]?.numberValue {
            WideStack(from: from * theme.uiSize / Theme.baseSize, gap: gap) {
                ForEach(node.identifiedChildren) { child in
                    SDUINodeView(node: child.node).equatable()
                }
            }
        } else if node.string("direction") == "horizontal", node.bool("twoRows") == true, node.children.count == 2 {
            twoRows
        } else if node.string("direction") == "horizontal" {
            let edge = edgeButton
            HStack(alignment: node.labelsLines ? .firstTextBaseline : node.string("align") == "top" ? .top : .center, spacing: gap) {
                ForEach(node.identifiedChildren) { child in
                    if child.node.type == "spacer" {
                        Spacer(minLength: 0)
                    } else if child.node.type == "divider" {
                        VerticalRule(node: child.node)
                    } else {
                        SDUINodeView(node: child.node)
                            .equatable()
                            .padding(.trailing, child.id == edge ? theme.gutter : 0)
                            .layoutPriority(node.string("inset") == "bar" && child.node.type == "button" ? 2 : Self.priority(child.node))
                    }
                }
            }
        } else {
            let docked = underTranscript
            let answers = node.children.contains { AskingCard.foldedAnswer(in: $0) != nil }
            VStack(alignment: alignment, spacing: gap) {
                ForEach(node.identifiedChildren.filter { !answers || $0.node.type != "composer" }) { child in
                    SDUINodeView(node: child.node)
                        .equatable()
                        .modifier(ChatSheetDock(on: docked.contains(child.id)))
                        .padding(.horizontal, gutter && insetButtons && [nil, "page", "hang"].contains(node.string("inset")) && Self.filled(child.node) ? theme.gutter : 0)
                        .layoutPriority(child.node.bool("dock") == true ? 1 : 0)
                }
            }
            .modifier(ChatHeight(on: !docked.isEmpty))
            .environment(\.captionHang, node.children.first?.inlineChoice == nil ? captionHang : InlineChoiceRow.hang(theme))
        }
    }

    private var twoRows: some View {
        let first = node.children[0]
        let second = node.children[1]
        return ViewThatFits(in: .horizontal) {
            HStack(alignment: .center, spacing: max(gap, theme.spacing.m)) {
                SDUINodeView(node: first).equatable()
                    .lineLimit(1)
                    .fixedSize()
                SDUINodeView(node: second).equatable()
            }
            .environment(\.sduiWholeLabel, true)
            VStack(alignment: .leading, spacing: Self.buttons(second) ? theme.spacing.m : theme.spacing.xs) {
                ViewThatFits(in: .horizontal) {
                    SDUINodeView(node: first).equatable()
                        .lineLimit(1)
                        .fixedSize()
                        .environment(\.sduiWholeLabel, true)
                    SDUINodeView(node: first).equatable()
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                SDUINodeView(node: second).equatable()
                    .padding(.leading, Self.buttons(second) ? 0 : theme.indent)
            }
        }
    }
}

struct WideStack: Layout {
    static let lead = 1.4

    let from: Double
    let gap: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? from
        let heights = heights(width, subviews)
        return CGSize(width: width, height: wide(width) ? heights.max() ?? 0 : heights.reduce(gap * CGFloat(max(subviews.count - 1, 0)), +))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var at = bounds.origin
        let columns = columns(bounds.width, subviews.count)
        for (index, height) in heights(bounds.width, subviews).enumerated() {
            subviews[index].place(at: at, proposal: ProposedViewSize(width: columns[index], height: height))
            if wide(bounds.width) { at.x += columns[index] + gap } else { at.y += height + gap }
        }
    }

    private func wide(_ width: CGFloat) -> Bool { width >= from }

    private func columns(_ width: CGFloat, _ count: Int) -> [CGFloat] {
        guard wide(width), count > 1 else { return Array(repeating: width, count: count) }
        let unit = (width - gap * CGFloat(count - 1)) / (Self.lead + Double(count - 1))
        return (0..<count).map { $0 == 0 ? unit * Self.lead : unit }
    }

    private func heights(_ width: CGFloat, _ subviews: Subviews) -> [CGFloat] {
        zip(columns(width, subviews.count), subviews).map { $1.sizeThatFits(ProposedViewSize(width: $0, height: nil)).height }
    }
}

private struct FlushStack: View {
    let node: SDUINode
    let gap: CGFloat

    @State private var hovering = false
    @FocusState private var focused: Bool
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    private var horizontal: Bool { node.string("direction") == "horizontal" }
    private var labels: Bool { node.bool("labelled") == true || node.children.contains { $0.bool("labelled") == true } }

    var body: some View {
        if node.string("action") != nil {
            Button { dispatch(node, .click) } label: {
                inset
                    .frame(maxWidth: .infinity, minHeight: theme.rowHeight, alignment: .leading)
                    .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.hover : .clear).padding(.horizontal, -theme.spacing.s))
                    .overlay {
                        if focused { RoundedRectangle(cornerRadius: theme.radius.m).stroke(theme.accent, lineWidth: theme.focusRing).padding(.horizontal, -theme.spacing.s) }
                    }
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .focusable(interactions: .activate)
            .focusEffectDisabled()
            .focused($focused)
            .onKeyPress(keys: [.space, .return]) { _ in
                dispatch(node, .click)
                return .handled
            }
            .onHover { hovering = $0 }
        } else {
            inset
        }
    }

    @ViewBuilder private var inset: some View {
        switch node.string("inset") {
        case "quote":
            stack
                .environment(\.sduiQuote, true)
                .padding(.vertical, theme.spacing.xs)
                .padding(.leading, theme.spacing.xl)
                .overlay(alignment: .leading) { theme.borderStrong.frame(width: 2) }
        case "icon":
            stack
                .environment(\.sduiUnderRow, true)
                .padding(.leading, theme.iconColumn)
        default:
            stack
        }
    }

    @ViewBuilder private var stack: some View {
        if labels {
            LabelledRows(rowGap: gap, columnGap: columnGap, labelGap: theme.spacing.s, shortLabel: theme.uiSize * 6) {
                ForEach(rows) { cell in
                    SDUINodeView(node: cell.node).equatable().layoutValue(key: LabelledRows.RoleKey.self, value: cell.role)
                }
            }
        } else if horizontal, node.bool("wrap") == true {
            FlowLayout(spacing: gap, rowSpacing: theme.spacing.m) {
                ForEach(node.identifiedChildren) { child($0) }
            }
        } else if horizontal {
            HStack(alignment: .center, spacing: gap) {
                ForEach(node.identifiedChildren) { item in
                    if item.node.type == "divider" {
                        theme.border.frame(height: 1).frame(maxWidth: .infinity)
                    } else {
                        child(item).layoutPriority(item.node.string("style") == "muted" ? 1 : 0)
                    }
                }
            }
        } else {
            VStack(alignment: .leading, spacing: gap) {
                ForEach(node.identifiedChildren) { child($0) }
            }
        }
    }

    private struct Cell: Identifiable {
        let id: String
        let node: SDUINode
        let role: LabelledRows.Role
    }

    private var columnGap: CGFloat {
        let row = node.bool("labelled") == true ? node : node.children.first { $0.bool("labelled") == true }
        return row?.props["gap"]?.numberValue.map { CGFloat($0) } ?? 0
    }

    private var rows: [Cell] {
        if node.bool("labelled") == true { return cells(node.identifiedChildren) }
        return node.identifiedChildren.flatMap { item in
            guard item.node.bool("labelled") == true else { return [Cell(id: item.id, node: item.node, role: .full)] }
            return cells(item.node.identifiedChildren, in: item.id + "/")
        }
    }

    private func cells(_ children: [SDUIChild], in row: String = "") -> [Cell] {
        children.enumerated().map { index, item in
            Cell(id: row + item.id, node: item.node, role: children.count != 2 ? .full : index == 0 ? .label : .content)
        }
    }

    private func child(_ item: SDUIChild) -> some View {
        SDUINodeView(node: item.node).equatable()
    }
}

private struct VerticalRule: View {
    let node: SDUINode

    @Environment(\.theme) private var theme

    var body: some View {
        if TestMode.current {
            rule.modifier(SDUIProbe(node: node))
        } else {
            rule
        }
    }

    private var rule: some View {
        Rectangle()
            .fill(theme.border)
            .frame(width: 1, height: theme.spacing.xxl)
    }
}

struct SplitNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme
    @Environment(\.asideColumn) private var asideColumn

    var body: some View {
        if node.bool("asideColumn") == true, node.children.count == 2 {
            let children = node.identifiedChildren
            HStack(spacing: 0) {
                SDUINodeView(node: children[0].node)
                    .equatable()
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                    .environment(\.foldedAside, asideColumn == nil ? children[1].node : nil)
                if let asideColumn {
                    theme.border.frame(width: 1)
                    SDUINodeView(node: children[1].node)
                        .equatable()
                        .padding(.horizontal, theme.spacing.l)
                        .frame(width: asideColumn - 1, alignment: .topLeading)
                        .frame(maxHeight: .infinity, alignment: .top)
                        .clipped()
                }
            }
        } else if node.bool("aside") == true, node.string("direction") != "vertical" {
            GeometryReader { geo in
                let width = min(max(geo.size.width * 0.27, theme.uiSize * 18), theme.uiSize * 30)
                let children = node.identifiedChildren
                HStack(spacing: 0) {
                    ForEach(Array(children.enumerated()), id: \.element.id) { index, child in
                        if index > 0 { theme.border.frame(width: 1) }
                        SDUINodeView(node: child.node)
                            .equatable()
                            .frame(maxWidth: index == children.count - 1 ? width : .infinity, maxHeight: .infinity, alignment: .topLeading)
                            .clipped()
                    }
                }
            }
        } else if node.string("direction") == "vertical" {
            VSplitView { panes }
        } else {
            HSplitView { panes }
        }
    }

    private var panes: some View {
        ForEach(node.identifiedChildren) { child in
            SDUINodeView(node: child.node)
                .equatable()
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
    }
}

struct AsideFoldView: View {
    let node: SDUINode

    @Environment(\.foldedAside) private var aside
    @Environment(\.theme) private var theme

    private var content: SDUINode? {
        aside.flatMap { $0.type == "scroll" ? $0.children.first : $0 }
    }

    var body: some View {
        if let content, let id = node.id {
            let holds = content.showsStepSession
            let open = SDUITimeViews.shared.isOpen(id, default: holds)
            VStack(alignment: .leading, spacing: theme.spacing.xl) {
                Button { Motion.disclose { SDUITimeViews.shared.toggle(id, default: holds) } } label: {
                    HStack(spacing: theme.spacing.m) {
                        Image(systemName: open ? "chevron.down" : "chevron.right")
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.muted)
                        Text(node.string("label") ?? "")
                            .font(theme.strong)
                            .foregroundStyle(theme.foreground)
                            .lineLimit(1)
                            .truncationMode(.tail)
                        Spacer(minLength: theme.spacing.l)
                        if let value = node.string("value") {
                            Text(value)
                                .foregroundStyle(theme.text2)
                                .fixedSize()
                        }
                        if let note = node.string("note") {
                            Text(note)
                                .foregroundStyle(theme.muted)
                                .fixedSize()
                        }
                    }
                    .frame(maxWidth: .infinity, minHeight: theme.control + theme.spacing.xl, alignment: .leading)
                    .overlay(alignment: .top) { theme.border.frame(height: 1) }
                    .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .focusEffectDisabled()
                if open {
                    SDUINodeView(node: content)
                        .equatable()
                        .environment(\.sduiFoldedContent, true)
                }
            }
            .onChange(of: holds, initial: true) { if holds { SDUITimeViews.shared.open(id) } }
        }
    }
}

struct ScrollNodeView: View {
    let node: SDUINode

    @Environment(\.sduiDispatch) private var dispatch

    var body: some View {
        if node.bool("fit") == true {
            FitScrollView(node: node)
        } else {
            ScrollViewReader { proxy in
                ScrollView {
                    SDUIChildren(node: node)
                        .frame(maxWidth: .infinity, alignment: .topLeading)
                }
                .id(dispatch.slot)
                .environment(\.scrollProxy, proxy)
            }
        }
    }
}

private struct FitScrollView: View {
    let node: SDUINode

    @State private var height: CGFloat = 0
    @Environment(\.paneHeight) private var pane

    private var tallest: CGFloat {
        guard let share = node.props["tallest"]?.numberValue, pane > 0 else { return height }
        return min(height, pane * share)
    }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                SDUIChildren(node: node)
                    .frame(maxWidth: .infinity, alignment: .topLeading)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            }
            .frame(maxHeight: tallest)
            .clipped()
            .environment(\.scrollProxy, proxy)
        }
    }
}

extension EnvironmentValues {
    @Entry var paneHeight: CGFloat = 0
}

struct OwnScroll<Content: View>: View {
    @ViewBuilder let content: Content

    @Environment(\.scrollProxy) private var scroll

    var body: some View {
        if scroll == nil {
            ScrollViewReader { proxy in
                ScrollView {
                    content
                        .frame(maxWidth: .infinity, alignment: .topLeading)
                }
                .clipped()
                .environment(\.scrollProxy, proxy)
            }
        } else {
            content
        }
    }
}

private struct ScrollProxyKey: EnvironmentKey {
    static var defaultValue: ScrollViewProxy? { nil }
}

extension EnvironmentValues {
    var scrollProxy: ScrollViewProxy? {
        get { self[ScrollProxyKey.self] }
        set { self[ScrollProxyKey.self] = newValue }
    }
}

private struct FormSetup: Equatable {
    let state: FormState
    let autosave: Bool
    let keeps: Bool
    let needsAny: [String]
    let needsEdit: Bool
    let needsOther: Bool
    let questions: [String]
    let counter: FormCounter?
    let others: [String: String]
    let multis: Set<String>
    let actionless: Bool
    let folds: Bool

    nonisolated static func == (lhs: FormSetup, rhs: FormSetup) -> Bool {
        lhs.state === rhs.state && lhs.autosave == rhs.autosave && lhs.keeps == rhs.keeps && lhs.needsAny == rhs.needsAny
            && lhs.needsEdit == rhs.needsEdit && lhs.needsOther == rhs.needsOther && lhs.questions == rhs.questions && lhs.counter == rhs.counter
            && lhs.others == rhs.others && lhs.multis == rhs.multis && lhs.actionless == rhs.actionless && lhs.folds == rhs.folds
    }

    @MainActor
    func apply() {
        state.autosave = autosave
        state.keeps = keeps
        state.needsAny = needsAny
        state.hold.needsEdit = needsEdit
        state.needsOther = needsOther
        state.questions = questions
        state.counter = counter
        state.others = others
        state.multis = multis
        state.actionless = actionless
        state.folds = folds
    }
}

struct FormNodeView: View {
    let node: SDUINode

    @State private var local = FormState()
    @Environment(\.composerDrafts) private var drafts
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme
    @Environment(\.sduiPopover) private var popover
    @Environment(\.sduiGutter) private var gutter
    @Environment(\.sduiReading) private var reading
    @Environment(\.sduiInsetButtons) private var insetButtons
    @Environment(\.sduiFlush) private var flush
    @Environment(\.formSheet) private var formSheet
    @Environment(\.sduiSheet) private var sheet
    @Environment(\.screenField) private var screenField

    @Environment(\.focusRouter) private var router
    @Environment(\.keysRefocus) private var keysRefocus
    @Environment(\.quietKeys) private var quietKeys

    @State private var width: CGFloat = 0
    @State private var mount = UUID()

    private static let compactWidth: CGFloat = 640

    private var fold: FormFold? { FormFold(node.props["folded"]) }

    private var gap: CGFloat { reading && fold == nil && node.bool("pinned") != true ? theme.spacing.l : (flush && !reading ? theme.withGutter() : theme).gutter }

    private var key: String? { node.id.map { CardVisit.without(dispatch.slot) + "|" + $0 } }

    private var page: Bool { node.children.first?.type == "decision" }

    private var lone: Bool { screenField != nil && node.children.map(\.type) == ["textField"] }

    private var state: FormState { key.flatMap { drafts?.form(for: $0) } ?? local }

    var body: some View {
        VStack(alignment: .leading, spacing: gap) {
            let children = node.identifiedChildren
            if formSheet, let frame = UIFormFrame(node) {
                FramedForm(frame: frame) { rows($0) }
            } else if formSheet {
                let pinned = node.actionRow == nil ? 0 : children.dropLast().last?.node.id == SDUINode.formProblem ? 2 : 1
                SheetScroll { rows(Array(children.dropLast(pinned))) }
                rows(Array(children.suffix(pinned)))
            } else if let fold {
                FormFoldHead(fold: fold, draft: draft, open: state.unfolded) { unfold() } close: { state.unfolded = false }
                if state.unfolded {
                    VStack(alignment: .leading, spacing: theme.spacing.l) { rows(children) }
                        .padding(.top, theme.spacing.m)
                        .environment(\.keysRefocus, KeysRefocus { [state] in state.unfolded = false })
                }
            } else if node.bool("pinned") == true, node.actionRow != nil || header != nil {
                let pinned = node.actionRow == nil ? 0 : 1
                let foot = sheet && pinned > 0
                if !foot, let header, let first = children.first, let title = first.node.children.first {
                    headed(title, first.node, header)
                    rows(Array(children.dropFirst().dropLast(pinned)))
                } else {
                    rows(Array(children.dropLast(pinned)))
                }
                if pinned > 0 {
                    rows(Array(children.suffix(pinned)))
                        .overlay(alignment: .leading) { if foot, let header { FormHeaderActionView(header: header) } }
                        .modifier(PinnedRow())
                }
            } else {
                rows(children)
            }
        }
        .environment(\.formKeyWidth, theme.uiSize * (width < 480 ? 7.5 : 10) + theme.gutter * 2)
        .coordinateSpace(.named(PinnedRow.form))
        .environment(\.formAnchor, node.id)
        .environment(\.formDocked, node.bool("dock") == true)
        .environment(\.formHeader, header)
        .environment(\.formHeaderKeyed, node.bool("dock") == true || node.bool("pinned") == true)
        .environment(\.formNarrow, width <= ChoiceNodeView.foldWidth)
        .environment(\.formCompact, width <= Self.compactWidth)
        .environment(\.formAccordion, node.bool("accordion") == true || width <= ChoiceNodeView.foldWidth)
        .font(theme.ui)
        .padding(.vertical, page || lone || node.bool("pinned") == true ? 0 : theme.spacing.l)
        .frame(maxWidth: .infinity, maxHeight: page ? .infinity : nil, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .environment(state)
        .onChange(of: setup, initial: true) { _, setup in setup.apply() }
        .onChange(of: state.values) { old, values in
            guard let screenField else { return }
            for (id, value) in values where old[id] != value && state.typed(id) { screenField(id, value) }
        }
        .onChange(of: state.unfolded) { _, open in
            if fold != nil, !open { keysRefocus?.take() }
        }
        .onChange(of: state.focusedField != nil) { _, on in
            if let key { drafts?.formTyping.focus(key, on) }
        }
        .onFocusPending(router, initial: true) {
            guard fold != nil, !state.unfolded, let target = router?.pending, target.slot == dispatch.slot, let field = target.node, UIForm.fieldIDs(in: node).contains(field) else { return }
            state.unfolded = true
        }
        .onChange(of: state.submissions) {
            guard state.sends(mount) else { return }
            send()
            popover?.dismiss()
        }
        .keyMonitor(active: formSheet && FormSheetHost.sends(node)) { event in
            guard SDUIPopover.submits(event) else { return false }
            state.submit()
            return true
        }
        .onAppear {
            state.mount(mount)
            popover?.submit = { [state] in state.submit() }
            if fold?.open == true { unfold() }
        }
        .onDisappear {
            if state.dirty, state.sends(mount) { send() }
            state.unmount(mount)
            if let key {
                drafts?.left(form: key)
                drafts?.formTyping.focus(key, false)
            }
        }
        // A kept state can hold picks of fields that left while the form was not on screen, so it also runs at the start.
        .onChange(of: UIForm.fieldIDs(in: node), initial: true) { old, ids in
            if state.dirty, state.sends(mount), !old.isSubset(of: ids) {
                send(.object(state.values.filter { old.contains($0.key) }))
            }
            if !page { state.values = state.values.filter { ids.contains($0.key) } }
        }
    }

    private var setup: FormSetup {
        FormSetup(
            state: state,
            autosave: node.bool("autosave") == true,
            keeps: Decision.find(in: node) != nil,
            needsAny: node.props["needsAny"]?.arrayValue?.compactMap(\.stringValue) ?? [],
            needsEdit: node.bool("needsEdit") == true,
            needsOther: quietKeys,
            questions: UIForm.questionIDs(in: node),
            counter: FormCounter(node.props["counter"]),
            others: UIForm.otherIDs(in: node),
            multis: UIForm.multiIDs(in: node),
            actionless: node.string("action") == nil,
            folds: fold != nil
        )
    }

    private var header: FormHeader? { FormHeaderAction(form: node).map { FormHeader(action: $0, form: node) } }

    private func headed(_ title: SDUINode, _ stack: SDUINode, _ header: FormHeader) -> some View {
        var rest = stack
        rest.children = Array(stack.children.dropFirst())
        return VStack(alignment: .leading, spacing: stack.props["gap"]?.numberValue.map { CGFloat($0) } ?? theme.spacing.l) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                SDUINodeView(node: title)
                    .frame(maxWidth: .infinity, alignment: .leading)
                FormHeaderActionView(header: header)
            }
            if !rest.children.isEmpty { SDUINodeView(node: rest).equatable() }
        }
    }

    private var draft: String? {
        UIForm.fieldIDs(in: node).sorted().lazy.compactMap { state.draft($0)?.stringValue }.first { !$0.isEmpty }
    }

    private func unfold() {
        state.unfolded = true
        if let field = UIForm.fieldIDs(in: node).sorted().first { router?.request(dispatch.slot, node: field) }
    }

    private func rows(_ children: [SDUIChild]) -> some View {
        ForEach(children) { child in
            SDUINodeView(node: child.node)
                .equatable()
                .padding(.horizontal, gutter && insetButtons && StackNodeView.filled(child.node) ? theme.gutter : 0)
                .layoutPriority(child.node.bool("dock") == true ? 1 : 0)
                .layoutValue(key: Shrinks.self, value: child.node.type == "scroll" && child.node.bool("fit") == true)
        }
    }

    private func send(_ values: JSONValue? = nil) {
        state.sent()
        dispatch(node, .submit(values ?? UIForm.collect(state.values, in: node))) { [state] ok in
            state.answered(ok)
            if ok, !state.autosave { state.posted() }
        }
    }
}

struct FormFold: Equatable {
    let label: String
    let key: String?
    let title: String?
    let note: String?
    let close: String?
    let open: Bool

    init?(_ value: JSONValue?) {
        guard let label = value?["label"]?.stringValue else { return nil }
        self.label = label
        key = value?["key"]?.stringValue
        title = value?["title"]?.stringValue
        note = value?["note"]?.stringValue
        close = value?["close"]?.stringValue
        open = value?["open"]?.boolValue == true
    }
}

private struct FormFoldHead: View {
    let fold: FormFold
    let draft: String?
    let open: Bool
    let unfold: () -> Void
    let close: () -> Void

    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            theme.border.frame(height: 1)
            if open {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.xl) {
                    Text(fold.title ?? fold.label)
                        .font(theme.strong)
                        .foregroundStyle(theme.foreground)
                        .fixedSize()
                    Text(fold.note ?? "")
                        .foregroundStyle(theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 0)
                    row(fold.close ?? "", key: KeyCombo("esc")?.label, press: close)
                        .fixedSize()
                }
                .frame(minHeight: theme.control)
            } else {
                row(draft ?? fold.label, key: ShortcutOverrides.shared.label(fold.key, slot: dispatch.slot), icon: "pencil", press: unfold)
            }
        }
    }

    private func row(_ label: String, key: String?, icon: String? = nil, press: @escaping () -> Void) -> some View {
        Button(action: press) {
            HStack(spacing: theme.spacing.m) {
                if let icon { Image(systemName: icon) }
                Text(label)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
            .foregroundStyle(theme.text2)
            .frame(maxWidth: open ? nil : .infinity, minHeight: theme.control, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusEffectDisabled()
        .help(KeyEntryLabel.tooltip(label, key: key))
    }
}

private struct PinnedRow: ViewModifier {
    nonisolated static let form = "pinnedForm"

    @Environment(\.cardFill) private var cardFill
    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        content
            .padding(.top, theme.spacing.xl)
            .padding(.bottom, theme.spacing.m)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(cardFill ?? .clear)
            .background(theme.background)
            .overlay {
                VStack(spacing: 0) {
                    theme.border.frame(height: 1)
                    Spacer(minLength: 0)
                }
                .visualEffect { effect, proxy in effect.opacity(Self.lift(proxy) < 0 ? 1 : 0) }
                .allowsHitTesting(false)
            }
            .visualEffect { effect, proxy in effect.offset(y: Self.lift(proxy)) }
            .zIndex(1)
    }

    nonisolated private static func lift(_ proxy: GeometryProxy) -> CGFloat {
        guard let visible = proxy.bounds(of: .scrollView(axis: .vertical)) else { return 0 }
        return max(min(0, visible.maxY - proxy.size.height), -proxy.frame(in: .named(form)).minY)
    }
}

struct SheetScroll<Content: View>: View {
    /// What the rest of the sheet takes of the window.
    var reserve: CGFloat?
    var spacing: CGFloat?
    /// How far the scroll view goes over the padding of the sheet.
    var bleed: CGFloat = 0
    @ViewBuilder let content: Content

    @State private var height: CGFloat = 0
    @Environment(\.formSheetRoom) private var room
    @Environment(\.theme) private var theme

    private var limit: CGFloat { max(min(SheetNodeView.maxBodyHeight, room - (reserve ?? theme.rowHeight * 5)), theme.rowHeight * 5) }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                ShrinkingColumn(spacing: spacing ?? theme.gutter, limit: limit - theme.spacing.xs * 2, least: theme.rowHeight * 5) { content }
                    .padding(.vertical, theme.spacing.xs)
                    .padding(.horizontal, bleed)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            }
            .modifier(ScrollMark(bleed > 0 ? theme.muted : nil))
            .clipped()
            .padding(.horizontal, -bleed)
            .frame(height: min(max(height, 1), limit))
            .environment(\.scrollProxy, proxy)
        }
    }
}

private struct Shrinks: LayoutValueKey {
    static let defaultValue = false
}

private struct ShrinkingColumn: Layout {
    let spacing: CGFloat
    let limit: CGFloat
    let least: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let sizes = sizes(proposal.width, subviews)
        return CGSize(width: proposal.width ?? sizes.map(\.width).max() ?? 0, height: total(sizes))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var y = bounds.minY
        for (view, size) in zip(subviews, sizes(bounds.width, subviews)) {
            view.place(at: CGPoint(x: bounds.minX, y: y), proposal: ProposedViewSize(width: bounds.width, height: size.height))
            y += size.height + spacing
        }
    }

    private func sizes(_ width: CGFloat?, _ subviews: Subviews) -> [CGSize] {
        var sizes = subviews.map { $0.sizeThatFits(ProposedViewSize(width: width, height: nil)) }
        guard let at = subviews.firstIndex(where: { $0[Shrinks.self] }), total(sizes) > limit else { return sizes }
        let full = sizes[at].height
        sizes[at].height = max(full - (total(sizes) - limit), min(full, least))
        return sizes
    }

    private func total(_ sizes: [CGSize]) -> CGFloat {
        sizes.reduce(0) { $0 + $1.height } + spacing * CGFloat(max(sizes.count - 1, 0))
    }
}

private struct FormNarrowKey: EnvironmentKey {
    static let defaultValue = false
}

private struct FormAccordionKey: EnvironmentKey {
    static let defaultValue = false
}

private struct FormKeyWidthKey: EnvironmentKey {
    static let defaultValue: CGFloat? = nil
}

extension EnvironmentValues {
    var formKeyWidth: CGFloat? {
        get { self[FormKeyWidthKey.self] }
        set { self[FormKeyWidthKey.self] = newValue }
    }

    var formNarrow: Bool {
        get { self[FormNarrowKey.self] }
        set { self[FormNarrowKey.self] = newValue }
    }

    var formAccordion: Bool {
        get { self[FormAccordionKey.self] }
        set { self[FormAccordionKey.self] = newValue }
    }

    @Entry var asideColumn: CGFloat?
    @Entry var foldedAside: SDUINode?
    @Entry var sduiFoldedContent = false
    @Entry var sduiReading = false
    /// The one page of a card: a centred column with ruled rows, and a card with a tone has a bar at its edge.
    @Entry var sduiSheet = false
    @Entry var formDocked = false
    @Entry var formHeaderKeyed = false
    @Entry var formCompact = false
}
