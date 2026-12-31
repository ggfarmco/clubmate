import AppKit
import SwiftUI

import ClubmateKit
import ClubmateShared

/// A form in a sheet whose title and buttons stay in sight while its fields scroll.
struct FramedForm<Rows: View>: View {
    let frame: UIFormFrame
    @ViewBuilder let rows: ([SDUIChild]) -> Rows

    @State private var headHeight: CGFloat = 0
    @State private var footHeight: CGFloat = 0
    @State private var nameAway = false
    @Environment(\.theme) private var theme

    /// The labels of the fields stand in one column, and a text about a field stands under the field.
    private var keyWidth: CGFloat { (theme.uiSize * 5.8).rounded() }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            head.onGeometryChange(for: CGFloat.self) { $0.size.height } action: { headHeight = $0 }
            SheetScroll(reserve: headHeight + footHeight + theme.rowHeight * 2, spacing: theme.spacing.l, bleed: theme.spacing.xl) {
                ForEach(frame.body.identifiedChildren) { child in
                    rows([child])
                        .padding(.top, Self.starts(child.node) ? theme.spacing.l : 0)
                        .padding(.bottom, child.id == frame.body.identifiedChildren.last?.id ? theme.spacing.l : 0)
                        .onGeometryChange(for: Bool.self) { $0.frame(in: .scrollView).maxY <= 0 } action: { away in
                            if child.id == frame.nameRow { nameAway = away }
                        }
                }
            }
            foot.onGeometryChange(for: CGFloat.self) { $0.size.height } action: { footHeight = $0 }
        }
        .environment(\.formKeyWidth, keyWidth)
        .environment(\.captionHang, keyWidth + theme.spacing.xl)
        .environment(\.formFramed, true)
        .environment(\.sduiGutter, false)
    }

    /// A group of fields stands apart from what is over it.
    private static func starts(_ node: SDUINode) -> Bool {
        node.type != "text" && node.string("direction") != "horizontal"
    }

    private var head: some View {
        HStack(spacing: theme.spacing.m) {
            if let icon = frame.icon { Image(systemName: SymbolName.resolve(icon)) }
            Text(frame.title).font(theme.title).lineLimit(1).layoutPriority(1)
            Spacer(minLength: theme.spacing.xl)
            if nameAway, !frame.name.isEmpty {
                Text(frame.name)
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .testNode("form.name", role: "text", label: frame.name)
            }
        }
        .foregroundStyle(theme.foreground)
        .padding(.bottom, theme.spacing.l)
        .overlay(alignment: .bottom) { rule.opacity(nameAway ? 1 : 0) }
        .testNode("form.title", role: "text", label: frame.title)
    }

    private var foot: some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            if let problem = frame.problem {
                Text(problem)
                    .foregroundStyle(theme.dangerInk)
                    .fixedSize(horizontal: false, vertical: true)
                    .testNode(SDUINode.formProblem, role: "text", label: problem)
            }
            ForEach(Array(frame.notes.dropFirst().enumerated()), id: \.offset) { _, note in
                Text(note.string("text") ?? "")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            // The words are enough when the font leaves no room for the icons.
            ViewThatFits(in: .horizontal) {
                buttons(icons: true).fixedSize(horizontal: false, vertical: true)
                buttons(icons: false)
            }
        }
        .padding(.top, theme.spacing.xl)
        .overlay(alignment: .top) { rule }
        .environment(\.captionHang, 0)
    }

    private var rule: some View {
        theme.border.frame(height: 1).padding(.horizontal, -theme.spacing.xl)
    }

    private func buttons(icons: Bool) -> some View {
        HStack(spacing: theme.spacing.m) {
            if let note = frame.notes.first {
                Text(note.string("text") ?? "").lineLimit(1).foregroundStyle(theme.foreground)
            }
            Spacer(minLength: theme.spacing.m)
            ForEach([frame.cancel] + frame.actions + [frame.submit], id: \.id) { button in
                SDUINodeView(node: icons ? button : button.without("icon"))
                    .equatable()
                    .fixedSize()
                    .environment(\.buttonKeyHint, FormSheetHost.hint(button))
            }
        }
    }
}

extension SDUINode {
    fileprivate func without(_ prop: String) -> SDUINode {
        var node = self
        node.props[prop] = nil
        return node
    }
}

extension EnvironmentValues {
    @Entry var formFramed = false
    /// How far a caption stands from the left, to be under the control it is about.
    @Entry var captionHang: CGFloat = 0
}

/// Tab stops here in a framed form also when the Mac moves the focus only between text fields.
struct FormStop: ViewModifier {
    var radius: CGFloat?
    var press: (() -> Void)?
    var step: ((Int) -> Void)?

    @FocusState private var focused: Bool
    @State private var byKey = false
    @State private var id = UUID()
    @Environment(\.formFramed) private var framed
    @Environment(\.scrollProxy) private var scroll
    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        if framed {
            content
                .focusable(interactions: [.activate, .edit])
                .focusEffectDisabled()
                .focused($focused)
                .onChange(of: focused) { _, now in
                    byKey = now && !ButtonNodeView.mouseEvents.contains(NSApp.currentEvent?.type ?? .keyDown)
                    if byKey { scroll?.scrollTo(id) }
                }
                .onKeyPress(keys: [.space]) { _ in
                    guard let press else { return .ignored }
                    press()
                    return .handled
                }
                .onKeyPress(keys: [.leftArrow, .rightArrow]) { key in
                    guard let step else { return .ignored }
                    step(key.key == .leftArrow ? -1 : 1)
                    return .handled
                }
                .overlay {
                    if focused, byKey {
                        RoundedRectangle(cornerRadius: (radius ?? theme.radius.m) + ButtonNodeView.ringGap)
                            .stroke(theme.accent, lineWidth: theme.focusRing)
                            .padding(-ButtonNodeView.ringGap)
                    }
                }
                .id(id)
        } else {
            content
        }
    }
}

/// A row with a label, a select that shows all its options, and texts that go under the select when the row is full.
struct InlineChoiceRow: View {
    let label: SDUINode
    let select: SDUINode
    let notes: [SDUINode]

    @Environment(\.theme) private var theme

    var body: some View {
        InlineChoiceLayout(key: Self.keyWidth(theme), gap: theme.spacing.l) {
            SDUINodeView(node: label).equatable()
            SDUINodeView(node: select).equatable()
            ForEach(Array(notes.enumerated()), id: \.offset) { SDUINodeView(node: $1).equatable() }
        }
        .environment(\.captionHang, 0)
        .environment(\.formKeyWidth, nil)
    }

    static func keyWidth(_ theme: Theme) -> CGFloat { (theme.uiSize * 4.8).rounded() }
    static func hang(_ theme: Theme) -> CGFloat { keyWidth(theme) + theme.spacing.l }
}

/// A layout that says where each view stands in a width.
private protocol FramesLayout: Layout where Cache == () {
    func frames(_ width: CGFloat, _ subviews: Subviews) -> [CGRect]
}

extension FramesLayout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let frames = frames(proposal.width ?? .infinity, subviews)
        return CGSize(width: proposal.width ?? frames.map(\.maxX).max() ?? 0, height: frames.map(\.maxY).max() ?? 0)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (view, frame) in zip(subviews, frames(bounds.width, subviews)) {
            view.place(at: CGPoint(x: bounds.minX + frame.minX, y: bounds.minY + frame.minY), proposal: ProposedViewSize(frame.size))
        }
    }
}

private struct InlineChoiceLayout: FramesLayout {
    let key: CGFloat
    let gap: CGFloat

    func frames(_ width: CGFloat, _ subviews: Subviews) -> [CGRect] {
        guard subviews.count > 1 else { return [] }
        let start = key + gap
        let label = subviews[0].sizeThatFits(.unspecified)
        let control = subviews[1].sizeThatFits(ProposedViewSize(width: width - start, height: nil))
        let row = max(label.height, control.height)
        var frames = [CGRect(x: 0, y: (row - label.height) / 2, width: key, height: label.height), CGRect(x: start, y: (row - control.height) / 2, width: control.width, height: control.height)]
        var x = start + control.width + gap, y: CGFloat = 0, line = row
        for view in subviews.dropFirst(2) {
            var size = view.sizeThatFits(.unspecified)
            if x > start, x + size.width > width {
                (x, y) = (start, y + line + gap / 2)
                size = view.sizeThatFits(ProposedViewSize(width: width - start, height: nil))
                line = size.height
            }
            frames.append(CGRect(x: x, y: y + (line - size.height) / 2, width: size.width, height: size.height))
            x += size.width + gap
        }
        return frames
    }
}

/// Checkboxes in columns that are filled from the top, with the other rows under them.
struct ToggleColumns: View {
    let node: SDUINode
    let columns: Int

    @Environment(\.theme) private var theme

    var body: some View {
        let children = node.identifiedChildren
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            ToggleColumnsLayout(columns: columns, gap: theme.spacing.xxl, rowGap: theme.spacing.l) {
                ForEach(children.filter { $0.node.type == "toggle" }) { SDUINodeView(node: $0.node).equatable() }
            }
            ForEach(children.filter { $0.node.type != "toggle" }) { SDUINodeView(node: $0.node).equatable() }
        }
        .environment(\.captionHang, 0)
        .environment(\.formKeyWidth, nil)
    }
}

private struct ToggleColumnsLayout: FramesLayout {
    let columns: Int
    let gap: CGFloat
    let rowGap: CGFloat

    func frames(_ width: CGFloat, _ subviews: Subviews) -> [CGRect] {
        let sizes = subviews.map { $0.sizeThatFits(.unspecified) }
        guard !sizes.isEmpty else { return [] }
        let height = sizes.map(\.height).max() ?? 0
        for count in stride(from: min(columns, sizes.count), through: 1, by: -1) {
            let rows = (sizes.count + count - 1) / count
            let widths = (0..<count).map { column in sizes.dropFirst(column * rows).prefix(rows).map(\.width).max() ?? 0 }
            let room = width - widths.reduce(0, +)
            guard count == 1 || room >= gap * CGFloat(count - 1) else { continue }
            let half = width / CGFloat(count)
            let isEven = rows > 1 && width.isFinite && widths.allSatisfy { $0 + gap <= half }
            let between = count == 1 ? 0 : width.isFinite ? room / CGFloat(count - 1) : gap
            return sizes.indices.map { index in
                let column = index / rows
                let x = isEven ? half * CGFloat(column) : widths.prefix(column).reduce(0, +) + between * CGFloat(column)
                return CGRect(x: x, y: CGFloat(index % rows) * (height + rowGap), width: sizes[index].width, height: height)
            }
        }
        return []
    }
}
