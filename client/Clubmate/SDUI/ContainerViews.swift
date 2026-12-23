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
        guard keyWidth != nil, node.string("direction") == "horizontal", node.children.count > 1, let first = node.children.first, first.type == "text", first.string("style") == "muted" else { return nil }
        return first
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

    private static func priority(_ child: SDUINode) -> Double {
        if child.type == "text", ["strong", "title"].contains(child.string("style")) { return 1 }
        return child.string("short") == nil && child.props["lines"]?.numberValue != 1 ? 0 : -1
    }

    var body: some View {
        if let key = node.string("footer"), popover?.footer != key {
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
        if let keyWidth, let key = propertyKey {
            HStack(alignment: .firstTextBaseline, spacing: gap) {
                SDUINodeView(node: key)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .help(key.string("text") ?? "")
                    .frame(width: keyWidth, alignment: .leading)
                ForEach(node.identifiedChildren.dropFirst()) { child in
                    SDUINodeView(node: child.node).equatable()
                        .padding(.leading, gutter && child.node.type == "button" && Self.filled(child.node) && child.id == node.identifiedChildren.dropFirst().first?.id ? theme.gutter : 0)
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
                        .environment(\.buttonKeyHint, formSheet && child.node.string("action") == FormSheetHost.cancelAction ? FormSheetHost.cancelHint : nil)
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
            HStack(alignment: node.string("align") == "top" ? .top : .center, spacing: gap) {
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
            VStack(alignment: alignment, spacing: gap) {
                ForEach(node.identifiedChildren) { child in
                    SDUINodeView(node: child.node)
                        .equatable()
                        .padding(.horizontal, gutter && insetButtons && [nil, "page", "hang"].contains(node.string("inset")) && Self.filled(child.node) ? theme.gutter : 0)
                        .layoutPriority(child.node.bool("dock") == true ? 1 : 0)
                }
            }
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
            VStack(alignment: .leading, spacing: Self.buttons(second) ? theme.spacing.m : theme.spacing.xs) {
                SDUINodeView(node: first).equatable()
                    .lineLimit(1)
                    .truncationMode(.tail)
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
            stack.padding(.leading, theme.iconColumn)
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

    var body: some View {
        if node.bool("aside") == true, node.string("direction") != "vertical" {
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

struct ScrollNodeView: View {
    let node: SDUINode

    var body: some View {
        if node.bool("fit") == true {
            FitScrollView(node: node)
        } else {
            ScrollViewReader { proxy in
                ScrollView {
                    SDUIChildren(node: node)
                        .frame(maxWidth: .infinity, alignment: .topLeading)
                }
                .environment(\.scrollProxy, proxy)
            }
        }
    }
}

private struct FitScrollView: View {
    let node: SDUINode

    @State private var height: CGFloat = 0

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                SDUIChildren(node: node)
                    .frame(maxWidth: .infinity, alignment: .topLeading)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            }
            .frame(maxHeight: height)
            .clipped()
            .environment(\.scrollProxy, proxy)
        }
    }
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

struct FormNodeView: View {
    let node: SDUINode

    @State private var local = FormState()
    @Environment(\.composerDrafts) private var drafts
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme
    @Environment(\.sduiPopover) private var popover
    @Environment(\.sduiGutter) private var gutter
    @Environment(\.sduiInsetButtons) private var insetButtons
    @Environment(\.formSheet) private var formSheet

    @State private var width: CGFloat = 0
    @State private var mount = UUID()

    private static let compactWidth: CGFloat = 640

    private var key: String? { node.id.map { dispatch.slot + "|" + $0 } }

    private var page: Bool { node.children.first?.type == "decision" }

    private var state: FormState { key.flatMap { drafts?.form(for: $0) } ?? local }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.gutter) {
            let children = node.identifiedChildren
            if formSheet {
                let pinned = node.actionRow == nil ? 0 : 1
                SheetScroll { rows(Array(children.dropLast(pinned))) }
                rows(Array(children.suffix(pinned)))
            } else {
                rows(children)
            }
        }
        .environment(\.formKeyWidth, theme.uiSize * (width < 480 ? 7.5 : 10) + theme.gutter * 2)
        .environment(\.formDocked, node.bool("dock") == true)
        .environment(\.formHeader, FormHeaderAction(form: node).map { FormHeader(action: $0, form: node) })
        .environment(\.formNarrow, width <= ChoiceNodeView.foldWidth)
        .environment(\.formCompact, width <= Self.compactWidth)
        .environment(\.formAccordion, node.bool("accordion") == true || width <= ChoiceNodeView.foldWidth)
        .padding(.vertical, page ? 0 : theme.spacing.l)
        .frame(maxWidth: .infinity, maxHeight: page ? .infinity : nil, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .environment(state)
        .onChange(of: node.bool("autosave") == true, initial: true) { _, on in
            state.autosave = on
        }
        .onChange(of: Decision.find(in: node) != nil, initial: true) { _, on in
            state.keeps = on
        }
        .onChange(of: node.props["needsAny"]?.arrayValue?.compactMap(\.stringValue) ?? [], initial: true) { _, ids in
            state.needsAny = ids
        }
        .onChange(of: UIForm.questionIDs(in: node), initial: true) { _, ids in
            state.questions = ids
        }
        .onChange(of: FormCounter(node.props["counter"]), initial: true) { _, counter in
            state.counter = counter
        }
        .onChange(of: UIForm.otherIDs(in: node), initial: true) { _, ids in
            state.others = ids
        }
        .onChange(of: state.submissions) {
            guard state.sends(mount) else { return }
            send()
            popover?.dismiss()
        }
        .onAppear {
            state.mount(mount)
            popover?.submit = { [state] in state.submit() }
        }
        .onDisappear {
            if state.dirty, state.sends(mount) { send() }
            state.unmount(mount)
            if let key { drafts?.left(form: key) }
        }
        .onChange(of: UIForm.fieldIDs(in: node)) { old, ids in
            if state.dirty, state.sends(mount), !old.isSubset(of: ids) {
                send(.object(state.values.filter { old.contains($0.key) }))
            }
            if !page { state.values = state.values.filter { ids.contains($0.key) } }
        }
    }

    private func rows(_ children: [SDUIChild]) -> some View {
        ForEach(children) { child in
            SDUINodeView(node: child.node)
                .equatable()
                .padding(.horizontal, gutter && insetButtons && StackNodeView.filled(child.node) ? theme.gutter : 0)
                .layoutPriority(child.node.bool("dock") == true ? 1 : 0)
        }
    }

    private func send(_ values: JSONValue? = nil) {
        state.sent()
        dispatch(node, .submit(values ?? UIForm.collect(state.values, in: node))) { [state] ok in
            state.answered(ok)
        }
    }
}

private struct SheetScroll<Content: View>: View {
    @ViewBuilder let content: Content

    @State private var height: CGFloat = 0
    @Environment(\.theme) private var theme

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: theme.gutter) { content }
                    .padding(.vertical, theme.spacing.xs)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            }
            .frame(height: min(max(height, 1), SheetNodeView.maxBodyHeight))
            .clipped()
            .environment(\.scrollProxy, proxy)
        }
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

    @Entry var formDocked = false
    @Entry var formCompact = false
}
