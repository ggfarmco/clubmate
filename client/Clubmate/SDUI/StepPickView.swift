import SwiftUI

import ClubmateKit
import ClubmateShared

struct GraphFoot: View {
    let lines: [String]

    @Environment(\.theme) private var theme

    static func line(_ theme: Theme) -> CGFloat {
        PathText.size("0", theme: theme, size: theme.typeSize - 1).height + theme.spacing.s
    }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            ForEach(lines, id: \.self) { line in
                Text(line)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.vertical, theme.spacing.l)
        .overlay(alignment: .top) { theme.border.frame(height: 1) }
        .padding(.horizontal, theme.gutter)
    }
}

@MainActor struct StepDetails {
    let graph: SDUIGraph
    let picked: SDUIGraph.Node?
    let move: Int?
    let names: Bool
    let node: SDUINode
    let select: (String) -> Void
    let open: () -> Void
    let close: () -> Void

    var column: some View {
        ScrollViewReader { proxy in
            ScrollView {
                if let picked {
                    StepColumn(graph: graph, card: picked, move: move, select: select, open: open, close: close)
                } else {
                    PathOverview(graph: graph, names: names, node: node, select: select)
                }
            }
            .scrollBounceBehavior(.basedOnSize)
            .modifier(MoreBelow())
            .id(picked?.id)
            .onChange(of: move) { _, move in
                if let move { proxy.scrollTo(move) }
            }
        }
        .frame(maxHeight: .infinity, alignment: .top)
        .testNode("graph.details", role: "column", label: picked?.label ?? "overview")
    }

    @ViewBuilder var strip: some View {
        if let picked {
            StepStrip(graph: graph, card: picked, move: move, select: select, open: open, close: close)
                .testNode("graph.details", role: "strip", label: picked.label)
        } else {
            ScrollView { GraphChildren(node: node) }
                .scrollBounceBehavior(.basedOnSize)
                .testNode("graph.details", role: "strip", label: "change")
        }
    }
}

private struct GraphChildren: View {
    let node: SDUINode

    @Environment(\.theme) private var theme

    var body: some View {
        SDUIChildren(node: node)
            .environment(\.sduiGutter, false)
            .environment(\.sheetInset, true)
            .padding(.horizontal, theme.spacing.xl - theme.gutter)
            .padding(.vertical, theme.spacing.xl)
            .frame(maxWidth: .infinity, alignment: .topLeading)
    }
}

private struct PathOverview: View {
    let graph: SDUIGraph
    let names: Bool
    let node: SDUINode
    let select: (String) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        let waits = !node.children.isEmpty
        let groups = graph.overview.filter { (names || !$0.vacant) && !(waits && $0.steps.isEmpty) }
        VStack(alignment: .leading, spacing: 0) {
            if waits { GraphChildren(node: node) }
            VStack(alignment: .leading, spacing: theme.spacing.xxl) {
                ForEach(Array(groups.enumerated()), id: \.offset) { _, group in
                    VStack(alignment: .leading, spacing: 0) {
                        Text(group.title).font(theme.strong).foregroundStyle(theme.foreground)
                        if let note = group.note {
                            Text(note).font(theme.ui).foregroundStyle(theme.text2)
                        }
                        ForEach(Array(group.steps.enumerated()), id: \.offset) { _, step in
                            StepRow(graph: graph, step: step, marked: false, current: false, select: select)
                        }
                    }
                }
            }
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, theme.spacing.xl)
            .padding(.top, waits ? 0 : theme.spacing.xl)
            .padding(.bottom, theme.spacing.xl)
        }
        .frame(maxWidth: .infinity, alignment: .topLeading)
    }
}

private struct StepColumn: View {
    let graph: SDUIGraph
    let card: SDUIGraph.Node
    let move: Int?
    let select: (String) -> Void
    let open: () -> Void
    let close: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        let groups = card.marks.pick?.groups ?? []
        VStack(alignment: .leading, spacing: theme.spacing.xxl) {
            VStack(alignment: .leading, spacing: theme.spacing.m) {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                    StepTitle(card: card)
                    Spacer(minLength: 0)
                    StepClose(action: close)
                }
                Text(card.marks.pick?.who ?? "").font(theme.ui).foregroundStyle(card.marks.vacant ? theme.warningInk : theme.text2)
            }
            StepLines(card: card)
            if let label = card.marks.pick?.open {
                CardButton(label: label, shortcut: "↩", action: open)
                    .testNode("graph.openStep", role: "button", label: label)
            }
            ForEach(Array(groups.enumerated()), id: \.offset) { index, group in
                let before = groups[..<index].reduce(0) { $0 + $1.steps.count }
                VStack(alignment: .leading, spacing: 0) {
                    HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                        MoveSample(kind: group.kind)
                        VStack(alignment: .leading, spacing: 0) {
                            Text(group.title).font(theme.strong).foregroundStyle(theme.foreground)
                            if let note = group.note {
                                Text(note).font(theme.uiSmall).foregroundStyle(theme.muted)
                            }
                        }
                    }
                    ForEach(Array(group.steps.enumerated()), id: \.offset) { n, step in
                        StepRow(graph: graph, step: step, marked: true, current: move == before + n, select: select)
                            .id(before + n)
                    }
                }
            }
        }
        .fixedSize(horizontal: false, vertical: true)
        .padding(theme.spacing.xl)
        .frame(maxWidth: .infinity, alignment: .topLeading)
    }
}

private struct StepStrip: View {
    let graph: SDUIGraph
    let card: SDUIGraph.Node
    let move: Int?
    let select: (String) -> Void
    let open: () -> Void
    let close: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        let groups = card.marks.pick?.groups ?? []
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.xl) {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.xl) {
                    StepTitle(card: card)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .layoutPriority(1)
                    Text(card.marks.pick?.who ?? "")
                        .font(theme.ui)
                        .foregroundStyle(card.marks.vacant ? theme.warningInk : theme.muted)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                .help([card.label, card.marks.pick?.who].compactMap(\.self).joined(separator: "\n"))
                Spacer(minLength: 0)
                if let label = card.marks.pick?.open {
                    CardButton(label: label, shortcut: "↩", action: open)
                        .fixedSize()
                        .testNode("graph.openStep", role: "button", label: label)
                }
                StepClose(action: close)
            }
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: theme.spacing.s) {
                        StepLines(card: card)
                        Grid(alignment: .topLeading, horizontalSpacing: theme.spacing.xl, verticalSpacing: theme.spacing.s) {
                            ForEach(Array(groups.enumerated()), id: \.offset) { index, group in
                                GridRow {
                                    HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                                        MoveSample(kind: group.kind)
                                        Text(group.title).font(theme.strong).foregroundStyle(theme.foreground).fixedSize()
                                    }
                                    .frame(minHeight: theme.rowHeight)
                                    names(group, from: groups[..<index].reduce(0) { $0 + $1.steps.count })
                                }
                            }
                        }
                    }
                    .padding(.bottom, theme.spacing.m)
                    .frame(maxWidth: .infinity, alignment: .topLeading)
                }
                .scrollBounceBehavior(.basedOnSize)
                .modifier(MoreBelow())
                .id(card.id)
                .onChange(of: move) { _, move in
                    if let move { proxy.scrollTo(move) }
                }
            }
        }
        .padding(.horizontal, theme.spacing.xl)
        .padding(.top, theme.spacing.xl)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    private func names(_ group: SDUIStepGroup, from start: Int) -> some View {
        FlowLayout(spacing: theme.spacing.xs) {
            ForEach(Array(group.steps.enumerated()), id: \.offset) { n, step in
                StepChip(graph: graph, step: step, comma: n < group.steps.count - 1, current: move == start + n, select: select)
                    .id(start + n)
            }
            if let note = group.note {
                Text("· " + note)
                    .font(theme.ui)
                    .foregroundStyle(theme.muted)
                    .fixedSize()
                    .frame(minHeight: theme.rowHeight)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

private struct MoreBelow: ViewModifier {
    @State private var more = false
    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        content
            .onScrollGeometryChange(for: Bool.self) { $0.contentSize.height - $0.visibleRect.maxY > theme.spacing.l } action: { more = $1 }
            .overlay(alignment: .bottom) {
                if more {
                    LinearGradient(colors: [theme.background.opacity(0), theme.background], startPoint: .top, endPoint: .bottom)
                        .frame(height: theme.rowHeight)
                        .allowsHitTesting(false)
                }
            }
    }
}

@MainActor struct StripMeasure {
    let graph: SDUIGraph
    let width: CGFloat
    let theme: Theme

    var tallest: CGFloat {
        var widths: [String: CGFloat] = [:]
        let text = { (text: String) -> CGFloat in
            if let known = widths[text] { return known }
            let width = PathText.size(text, theme: theme, size: theme.typeSize).width
            widths[text] = width
            return width
        }
        return graph.nodes.map { height($0, text: text) }.max() ?? 0
    }

    private func height(_ card: SDUIGraph.Node, text: (String) -> CGFloat) -> CGFloat {
        guard let pick = card.marks.pick else { return 0 }
        let space = theme.spacing, line = PathText.size("0", theme: theme, size: theme.typeSize).height
        let gate = theme.uiSize * 0.5 + space.s
        let inner = max(1, width - 2 * space.xl)
        let lines = { (wide: CGFloat, room: CGFloat) in (wide / max(room, 1)).rounded(.up) * line }
        let head = max(theme.rowHeight, line + space.chip.top + space.chip.bottom, PathText.size("0", theme: theme, size: theme.uiSize + 4, bold: true).height)
        let said = pick.lines.enumerated().reduce(0) { $0 + lines(text($1.element) + ($1.offset == 0 && card.kindLabel != nil ? gate : 0), inner) + space.m }
        let titles = pick.groups.map { PathText.size($0.title, theme: theme, size: theme.typeSize, bold: true).width }.max() ?? 0
        let room = inner - titles - MoveSample.width(theme) - space.l - space.xl
        let rows = pick.groups.map { group in
            var chips = group.steps.map { step -> CGFloat in
                let card = step.id.flatMap(graph.node)
                let number = card?.marks.no.map { text(String($0)) + space.s } ?? 0
                let note = step.note.map { text($0 + ",") + space.s } ?? 0
                return 2 * space.xs + number + (card?.kindLabel == nil ? 0 : gate) + text((card?.label ?? step.label ?? "") + ",") + note
            }
            if let note = group.note { chips.append(text("· " + note)) }
            var x: CGFloat = 0, y: CGFloat = 0, row: CGFloat = 0
            for chip in chips {
                if x > 0, x + chip > room { (x, y, row) = (0, y + row + space.xs, 0) }
                x += chip + space.xs
                row = max(row, theme.rowHeight, chip > room ? lines(chip, room) : 0)
            }
            return max(theme.rowHeight, y + row)
        }
        return space.xl + head + space.m + said + rows.reduce(0) { $0 + $1 + space.s } + space.m
    }
}

private struct StepTitle: View {
    let card: SDUIGraph.Node

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
            if let no = card.marks.no {
                Text(String(no)).font(theme.heading.weight(.regular)).foregroundStyle(theme.muted).fixedSize()
            }
            Text(card.label).font(theme.heading).foregroundStyle(theme.foreground)
            if let tag = card.tag { StepTag(text: tag, k: theme.uiSize / 12) }
        }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

private struct StepLines: View {
    let card: SDUIGraph.Node

    @Environment(\.theme) private var theme

    var body: some View {
        let lines = card.marks.pick?.lines ?? []
        let gate = card.kindLabel != nil
        if !lines.isEmpty {
            VStack(alignment: .leading, spacing: theme.spacing.m) {
                ForEach(Array(lines.enumerated()), id: \.offset) { index, line in
                    if index == 0, gate {
                        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.s) {
                            GateMark(size: theme.uiSize * 0.5, ink: theme.foreground)
                            Text(line).foregroundStyle(theme.foreground)
                        }
                    } else {
                        Text(line).foregroundStyle(theme.muted)
                    }
                }
            }
            .font(theme.ui)
            .fixedSize(horizontal: false, vertical: true)
        }
    }
}

private struct StepClose: View {
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            Image(systemName: "xmark")
                .font(theme.glyph)
                .foregroundStyle(hovering ? theme.foreground : theme.muted)
                .frame(width: theme.rowHeight, height: theme.rowHeight)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help("Clear  Esc")
        .accessibilityLabel("Clear the step")
        .testNode("graph.clearStep", role: "button")
    }
}

struct MoveSample: View {
    let kind: SDUIStepGroup.Kind?

    static func width(_ theme: Theme) -> CGFloat { 26 * theme.uiSize / 12 }

    @Environment(\.theme) private var theme

    var body: some View {
        let k = theme.uiSize / 12
        Canvas { context, size in
            guard let kind else { return }
            let color = kind.out ? theme.accent : theme.foreground
            let y = size.height / 2, end = CGPoint(x: size.width - 2 * k, y: y)
            var path = Path()
            path.move(to: CGPoint(x: k, y: y))
            path.addLine(to: end)
            context.stroke(path, with: .color(color), style: StrokeStyle(lineWidth: 1.5 * k, lineCap: .round, dash: kind.dashed ? [3 * k, 4 * k] : []))
            FlowArrow.draw(&context, tip: end, from: CGPoint(x: k, y: y), size: 3.5 * k, color: color, width: 1.5 * k)
        }
        .frame(width: Self.width(theme), height: 9 * k)
        .alignmentGuide(.firstTextBaseline) { $0.height }
        .accessibilityHidden(true)
    }
}

private struct StepRow: View {
    let graph: SDUIGraph
    let step: SDUIStepRef
    let marked: Bool
    let current: Bool
    let select: (String) -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let card = step.id.flatMap(graph.node)
        let numbered = graph.path != nil
        let shape = RoundedRectangle(cornerRadius: theme.radius.m)
        Button { if let card { select(card.id) } } label: {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                if numbered {
                    Text(card?.marks.no.map(String.init) ?? "")
                        .foregroundStyle(theme.muted)
                        .frame(width: theme.uiSize * 1.5, alignment: .trailing)
                }
                VStack(alignment: .leading, spacing: 0) {
                    HStack(alignment: .firstTextBaseline, spacing: theme.spacing.s) {
                        if marked, card?.kindLabel != nil { GateMark(size: theme.uiSize * 0.5, ink: theme.foreground) }
                        Text(card?.label ?? step.label ?? "")
                            .foregroundStyle(theme.foreground)
                            .multilineTextAlignment(.leading)
                    }
                    if let detail = step.detail {
                        Text(detail)
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.muted)
                            .multilineTextAlignment(.leading)
                    }
                }
                Spacer(minLength: 0)
                if let note = step.note {
                    Text(note)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .multilineTextAlignment(.trailing)
                }
            }
            .font(theme.ui)
            .padding(.vertical, theme.spacing.xs)
            .padding(.leading, numbered ? 0 : theme.spacing.l)
            .padding(.trailing, theme.spacing.s)
            .background(shape.fill(current ? theme.selected : hovering && card != nil ? theme.hover : .clear))
            .overlay { if current { shape.strokeBorder(theme.accent, lineWidth: theme.focusRing) } }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .disabled(card == nil)
        .onHover { hovering = $0 }
        .accessibilityLabel([card?.marks.no.map { "step \($0)" }, card?.label ?? step.label, step.detail, step.note].compactMap(\.self).joined(separator: ", "))
        .accessibilityAddTraits(current ? .isSelected : [])
    }
}

private struct StepChip: View {
    let graph: SDUIGraph
    let step: SDUIStepRef
    let comma: Bool
    let current: Bool
    let select: (String) -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let card = step.id.flatMap(graph.node)
        let shape = RoundedRectangle(cornerRadius: theme.radius.m)
        Button { if let card { select(card.id) } } label: {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.s) {
                if let no = card?.marks.no { Text(String(no)).foregroundStyle(theme.muted) }
                if card?.kindLabel != nil { GateMark(size: theme.uiSize * 0.5, ink: theme.foreground) }
                Text((card?.label ?? step.label ?? "") + (comma && step.note == nil ? "," : "")).foregroundStyle(theme.foreground)
                if let note = step.note { Text(note + (comma ? "," : "")).foregroundStyle(theme.muted) }
            }
            .font(theme.ui)
            .padding(.horizontal, theme.spacing.xs)
            .frame(minHeight: theme.rowHeight)
            .background(shape.fill(current ? theme.selected : hovering && card != nil ? theme.hover : .clear))
            .overlay { if current { shape.strokeBorder(theme.accent, lineWidth: theme.focusRing) } }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .disabled(card == nil)
        .onHover { hovering = $0 }
        .accessibilityLabel([card?.marks.no.map { "step \($0)" }, card?.label ?? step.label, step.note].compactMap(\.self).joined(separator: ", "))
        .accessibilityAddTraits(current ? .isSelected : [])
    }
}
