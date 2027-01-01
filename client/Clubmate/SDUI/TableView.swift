import AppKit
import SwiftUI

import ClubmateKit

struct TableNodeView: View {
    @Environment(FactoryViews.self) private var windowViews: FactoryViews?
    let node: SDUINode

    @State private var selected: String?
    @State private var sort: SDUISort?
    @State private var width: CGFloat = 0
    @FocusState private var focused: Bool
    @Environment(\.isFocused) private var paneFocused
    @Environment(\.paneFocusOwner) private var focusOwner
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.scrollProxy) private var scroll
    @Environment(\.theme) private var theme

    var body: some View {
        let all = node.columns().map { $0.scaled(Double(theme.uiSize / 12)) }
        let columns = SDUIColumn.visible(all, width: Double(width - 2 * theme.gutter), gutter: Double(theme.gutter)).map { (index: $0, column: all[$0]) }
        let rows = node.tableRows()
        let tree = rows.contains { $0.hasChildren || $0.depth > 0 || !$0.was.isEmpty }
        LazyVStack(alignment: .leading, spacing: 0, pinnedViews: [.sectionHeaders]) {
            Section {
                ForEach(rows) { row in
                    if row.group {
                        TableGroupRow(row: row) { expanded in
                            dispatch(node, expanded ? .collapse(row.id) : .expand(row.id))
                        }
                        .id(row.id)
                    } else {
                        tableRow(row, columns: columns, tree: tree)
                        if let before = row.before, opened(row) {
                            TableRowView(row: before, columns: columns, tree: tree, selected: false, active: false, still: true) {} toggle: { _ in } follow: { _ in }
                                .id(before.id)
                        }
                    }
                }
            } header: {
                TableHeader(columns: columns.map(\.column), tree: tree && node.tableColumnLayout, sort: sort) { column in
                    let next = SDUISort.next(clicking: column, current: sort)
                    sort = next
                    dispatch(node, .sort(column: next.column, desc: next.desc))
                }
            }
        }
        .disclosureAnimation(Set(rows.filter { $0.expanded || opened($0) }.map(\.id)))
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .keyMonitor(active: focused, handle: handle)
        .reportsFocus(.table, focused)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .onChange(of: paneFocused) { _, value in
            if value, focusOwner == nil || focusOwner == node.id { focused = true }
        }
        .onChange(of: node.tableSort(), initial: true) { _, value in
            sort = value
        }
        .onChange(of: node.string("selected"), initial: true) { _, value in
            guard value != selected else { return }
            selected = value
            if let value { scroll?.scrollTo(value, anchor: .center) }
        }
    }

    private func tableRow(_ row: SDUITableRow, columns: [(index: Int, column: SDUIColumn)], tree: Bool) -> some View {
        TableRowView(row: row, columns: columns, tree: tree, selected: row.id == selected, active: focused, opened: opened(row)) {
            focused = true
            select(row.id)
        } toggle: { expanded in
            fold(row.id, expand: !expanded)
        } follow: { link in
            dispatch(node, .named(link.action, .string(row.id)))
        }
        .id(row.id)
    }

    private func beforeKey(_ id: String) -> String { "\(node.id ?? "")/was/\(id)" }

    private func opened(_ row: SDUITableRow) -> Bool {
        !row.was.isEmpty && (windowViews?.times ?? .shared).isOpen(beforeKey(row.id))
    }

    private func fold(_ id: String, expand: Bool) {
        guard let row = node.tableRows().first(where: { $0.id == id }), !row.was.isEmpty else {
            dispatch(node, expand ? .expand(id) : .collapse(id))
            return
        }
        if opened(row) != expand { (windowViews?.times ?? .shared).toggle(beforeKey(id)) }
    }

    private func select(_ id: String) {
        selected = id
        dispatch(node, .select(id))
    }

    private func handle(_ event: NSEvent) -> Bool {
        let plain = event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty
        if plain, event.keyCode == 36 || event.keyCode == 76 {
            guard let row = node.tableRows().first(where: { $0.id == selected }), let link = row.cells.lazy.compactMap(\.link).first else { return false }
            dispatch(node, .named(link.action, .string(row.id)))
            return true
        }
        guard let action = TableKeys.action(keyCode: event.keyCode, plain: plain) else { return false }
        let all = node.tableRows()
        let rows = TableKeys.rows(all, opened: opened)
        switch TreeCursor.resolve(action, cursor: selected, in: rows) {
        case .cursor(let id):
            let up = (rows.firstIndex { $0.id == id } ?? 0) < (rows.firstIndex { $0.id == selected } ?? 0)
            let index = all.firstIndex { $0.id == id } ?? 0
            scroll?.scrollTo(up ? all[max(index - 1, 0)].id : id)
            select(id)
        case .expand(let id): fold(id, expand: true)
        case .collapse(let id): fold(id, expand: false)
        case .select, .openPage, .remove, .focusMain, .cycleTabs, nil: break
        }
        return true
    }
}

private struct TableGroupRow: View {
    let row: SDUITableRow
    let toggle: (Bool) -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let label = row.cells.first?.text ?? ""
        HStack(spacing: 0) {
            Disclosure(hasChildren: row.hasChildren, expanded: row.expanded, reserve: row.depth > 0, toggle: toggle)
                .padding(.leading, CGFloat(row.depth) * theme.indent)
            Text(label)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .wholeText()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, theme.gutter)
        .frame(minHeight: theme.rowHeight)
        .rowHighlight(hovering ? theme.hover : .clear, text: theme.gutter)
        .contentShape(Rectangle())
        .onTapGesture { if row.hasChildren { toggle(row.expanded) } }
        .onHover { hovering = $0 }
    }
}

private struct TableHeader: View {
    let columns: [SDUIColumn]
    let tree: Bool
    let sort: SDUISort?
    let tap: (SDUIColumn) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.gutter) {
            ForEach(columns) { column in
                let active = sort?.column == column.id
                Button { tap(column) } label: {
                    HStack(spacing: theme.spacing.xs) {
                        Text(column.title)
                            .lineLimit(1)
                        if active, let sort {
                            Image(systemName: sort.desc ? "chevron.down" : "chevron.up")
                                .font(.system(size: 8, weight: .semibold))
                        }
                    }
                    .foregroundStyle(active ? theme.foreground : theme.muted)
                    .padding(.leading, tree && column.id == columns.first?.id ? theme.indent : 0)
                    .tableColumn(column)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .font(theme.uiSmall.monospacedDigit())
        .padding(.horizontal, theme.gutter)
        .frame(height: theme.rowHeight)
        .background(theme.background, ignoresSafeAreaEdges: [])
        .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
    }
}

private struct TableRowView: View {
    let row: SDUITableRow
    let columns: [(index: Int, column: SDUIColumn)]
    let tree: Bool
    let selected: Bool
    let active: Bool
    var opened = false
    var still = false
    let select: () -> Void
    let toggle: (Bool) -> Void
    let follow: (SDUICell.Link) -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.gutter) {
            ForEach(Array(columns.enumerated()), id: \.element.column.id) { position, entry in
                let cell = row.cell(entry.index)
                HStack(spacing: 0) {
                    if position == 0 && tree {
                        Disclosure(hasChildren: row.hasChildren || !row.was.isEmpty, expanded: row.expanded || opened, toggle: toggle)
                            .padding(.leading, CGFloat(row.depth) * theme.indent)
                    }
                    if cell.textLink, let link = cell.link {
                        TextLink(text: cell.text, action: { follow(link) })
                        if let detail = cell.detail { CellDetail(text: detail) }
                    } else {
                        TableCellView(cell: cell, truncate: entry.column.truncate, muted: row.muted || cell.quiet)
                    }
                    if let link = cell.link, !cell.textLink {
                        Spacer(minLength: theme.spacing.m)
                        CellLink(label: link.label) { follow(link) }
                    }
                }
                .tableColumn(entry.column)
                .background(alignment: .leading) {
                    if let bar = cell.bar {
                        BarShape(fraction: bar)
                            .fill(theme.tone(cell.tone) ?? theme.accent)
                            .opacity(0.3)
                            .padding(.vertical, theme.spacing.xs)
                    }
                }
            }
        }
        .font(theme.ui.monospacedDigit())
        .padding(.horizontal, theme.gutter)
        .frame(minHeight: theme.rowHeight)
        .rowHighlight(background, bar: selected && active ? theme.accent : nil, text: theme.gutter)
        .contentShape(Rectangle())
        .onTapGesture(perform: select)
        .onHover { hovering = $0 && !still }
    }

    private var background: Color {
        if selected { return active ? theme.selected : theme.selectedIdle }
        return hovering ? theme.hover : .clear
    }
}

struct TextLink: View {
    let text: String
    var ink: Color?
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            Text(text)
                .underline(color: hovering ? theme.accentInk : theme.muted)
                .foregroundStyle(hovering ? theme.accentInk : ink ?? theme.foreground)
                .lineLimit(1)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
    }
}

private struct CellLink: View {
    let label: String
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            Text(label)
                .lineLimit(1)
                .fixedSize()
                .foregroundStyle(hovering ? theme.foreground : theme.text2)
                .underline(hovering)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
    }
}

private struct CellDetail: View {
    let text: String

    @Environment(\.theme) private var theme

    var body: some View {
        Text(SDUIItem.separator + text)
            .lineLimit(1)
            .foregroundStyle(theme.muted)
            .help(text)
            .layoutPriority(-1)
    }
}

private struct TableCellView: View {
    let cell: SDUICell
    let truncate: SDUITruncate
    let muted: Bool

    @Environment(\.theme) private var theme

    var body: some View {
        let tone = theme.tone(cell.tone)
        HStack(spacing: theme.spacing.s) {
            if let spark = cell.spark {
                SparklineView(spark: spark, color: tone)
            }
            if !cell.text.isEmpty, cell.wraps {
                let text = Text(cell.text).foregroundStyle(textColor(tone))
                if let detail = cell.detail {
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 0) {
                            text.fixedSize()
                            CellDetail(text: detail).fixedSize()
                        }
                        VStack(alignment: .leading, spacing: 0) {
                            text.wholeText()
                            Text(detail).foregroundStyle(theme.muted).wholeText()
                        }
                    }
                } else {
                    text.wholeText()
                }
            } else if !cell.text.isEmpty {
                HStack(spacing: 0) {
                    Text(cell.text)
                        .lineLimit(1)
                        .truncationMode(Text.TruncationMode(truncate))
                        .foregroundStyle(textColor(tone))
                        .help(cell.text)
                    if let detail = cell.detail { CellDetail(text: detail) }
                }
            }
            if let since = cell.since {
                TimelineView(.periodic(from: .distantPast, by: 1)) { context in
                    Text(SDUICell.elapsed(since: since, now: context.date))
                        .lineLimit(1)
                        .foregroundStyle(textColor(tone))
                }
            }
        }
    }

    private func textColor(_ tone: Color?) -> Color {
        if let tone, cell.bar == nil { return tone }
        return muted ? theme.muted : theme.foreground
    }
}

private struct BarShape: Shape {
    let fraction: Double

    func path(in rect: CGRect) -> Path {
        let width = rect.width * fraction
        guard width >= 3 else { return Path() }
        return Capsule().path(in: CGRect(x: rect.minX, y: rect.minY, width: width, height: rect.height))
    }
}

struct SparklineNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme

    var body: some View {
        if let spark = node.spark() {
            SparklineView(spark: spark, height: node.sparklineHeight().map { CGFloat($0) })
        }
    }
}

struct SparklineView: View {
    let spark: SDUISpark
    var color: Color?
    var height: CGFloat?

    @Environment(\.theme) private var theme

    var body: some View {
        let line = SparkShape(values: spark.values, max: spark.max)
            .stroke(color ?? theme.accent, style: StrokeStyle(lineWidth: 1, lineCap: .round, lineJoin: .round))
        if let height {
            line.frame(maxWidth: .infinity).frame(height: height)
        } else {
            line.frame(width: 60, height: 16)
        }
    }
}

private struct SparkShape: Shape {
    let values: [Double]
    let max: Double

    func path(in rect: CGRect) -> Path {
        var path = Path()
        guard values.count > 1, max > 0 else { return path }
        let area = rect.insetBy(dx: 0, dy: 0.5)
        let step = area.width / CGFloat(values.count - 1)
        for (index, value) in values.enumerated() {
            let level = Swift.min(Swift.max(value, 0), max) / max
            let point = CGPoint(x: area.minX + CGFloat(index) * step, y: area.maxY - CGFloat(level) * area.height)
            if index == 0 {
                path.move(to: point)
            } else {
                path.addLine(to: point)
            }
        }
        return path
    }
}

private extension View {
    func tableColumn(_ column: SDUIColumn) -> some View {
        let width = column.width.map { CGFloat($0) }
        return multilineTextAlignment(column.align == .right ? .trailing : .leading)
            .frame(minWidth: width, maxWidth: width ?? .infinity, alignment: column.align == .right ? .trailing : .leading)
    }
}
