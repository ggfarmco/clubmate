import SwiftUI
import UIKit

import ClubmateShared
import CompanionKit

struct ColumnTable: View {
    let node: SDUINode
    let context: SDUIContext
    @State private var width = 0.0
    @Environment(\.sduiInset) private var inset
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.horizontalSizeClass) private var sizeClass

    private static let chevron = 16.0
    static let gap = 12.0
    private static let side = 16.0

    var body: some View {
        let columns = node.columns(), rows = node.tableRows(), sort = node.tableSort()
        let byID = Dictionary(rows.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        let plan = plan(columns, rows: rows.filter { !$0.group }, sort: sort)
        VStack(alignment: .leading, spacing: 8) {
            if columns.count > 1 { heads(columns, sort: sort, plan: plan) }
            RowGroup(sections: TableNode.sections(rows), selected: nil) { id in
                if let row = byID[id] { TableGroupRow(node: node, row: row, context: context) }
            } row: { id in
                if let row = byID[id] {
                    MeasureRow(node: node, row: row, columns: columns, plan: plan, context: context)
                }
            }
        }
        .onGeometryChange(for: Double.self) { $0.size.width } action: { width = $0 }
    }

    struct Plan {
        let shown: [Int]
        let widths: [Int: CGFloat]
        let strong: String?
        let under: [Int: [Int]]
        let stacked: Bool
        let wide: Bool
    }

    private func plan(_ columns: [SDUIColumn], rows: [SDUITableRow], sort: SDUISort?) -> Plan {
        let wide = sizeClass == .regular, first = columns.first?.id
        var under: [Int: [Int]] = [:]
        for (index, column) in columns.enumerated() {
            guard let name = column.under, let target = columns.firstIndex(where: { $0.id == name }), !wide || name == first else { continue }
            under[target, default: []].append(index)
        }
        let nested = Set(under.values.joined())
        let open = columns.indices.filter { !nested.contains($0) && (wide || columns[$0].priority == 0) }
        var widths: [Int: CGFloat] = [:]
        for index in open.dropFirst() {
            let cells = rows.map { $0.cell(index).text }, below = (under[index] ?? []).flatMap { child in rows.map { columns[child].underText($0.cell(child).text, first: false) } }
            widths[index] = max(Self.measure([columns[index].title + "  ↓"], .footnote, .semibold), Self.measure(cells, .subheadline, .semibold), Self.measure(below, .footnote, .regular))
        }
        let sized = open.map { index in SDUIColumn(id: columns[index].id, title: "", align: .right, width: widths[index].map(Double.init), priority: columns[index].priority) }
        let shown = SDUIColumn.visible(sized, width: width == 0 ? 0 : width - 2 * (inset + Self.side) - Self.chevron - Self.gap, gutter: Self.gap)
        return Plan(shown: shown.map { open[$0] }, widths: widths, strong: sort?.column, under: under, stacked: typeSize.isAccessibilitySize, wide: wide)
    }

    @ViewBuilder
    private func heads(_ columns: [SDUIColumn], sort: SDUISort?, plan: Plan) -> some View {
        Group {
            if plan.stacked || !plan.shown.contains(where: { columns[$0].id == sort?.column }) {
                FlowLayout(spacing: 6) {
                    Text("Sorted by").foregroundStyle(Color.captionInk)
                    menu(columns, sort: sort, title: columns.first { $0.id == sort?.column }?.title ?? "—")
                }
            } else {
                HStack(alignment: .firstTextBaseline, spacing: Self.gap) {
                    Color.clear.frame(width: Self.chevron, height: 1)
                    ForEach(plan.shown, id: \.self) { index in
                        let column = columns[index]
                        Group {
                            if column.id == sort?.column { menu(columns, sort: sort, title: column.title) } else { Text(column.title).foregroundStyle(Color.captionInk) }
                        }
                        .lineLimit(1)
                        .modifier(MeasureFrame(width: plan.widths[index]))
                    }
                }
            }
        }
        .font(.footnote)
        .padding(.horizontal, inset + Self.side)
        .frame(minHeight: 44)
    }

    private func menu(_ columns: [SDUIColumn], sort: SDUISort?, title: String) -> some View {
        Menu {
            ForEach(columns) { TableSortButton(node: node, column: $0, sort: sort, context: context) }
        } label: {
            HStack(spacing: 4) {
                Text(title)
                Image(systemName: sort?.desc == true ? "arrow.down" : "arrow.up").imageScale(.small)
            }
            .fontWeight(.semibold)
            .foregroundStyle(Color.text)
            .padding(.vertical, 13)
            .contentShape(.rect)
            .padding(.vertical, -13)
        }
        .accessibilityLabel("Sorted by \(title)")
        .accessibilityIdentifier("sdui.table.sort")
    }

    private static func measure(_ texts: [String], _ style: UIFont.TextStyle, _ weight: UIFont.Weight) -> CGFloat {
        let size = UIFont.preferredFont(forTextStyle: style).pointSize
        let font = UIFont.monospacedDigitSystemFont(ofSize: size, weight: weight)
        return (texts.map { ($0 as NSString).size(withAttributes: [.font: font]).width }.max() ?? 0).rounded(.up) + 1
    }
}

private struct MeasureFrame: ViewModifier {
    let width: CGFloat?

    func body(content: Content) -> some View {
        if let width {
            content.frame(width: width, alignment: .trailing)
        } else {
            content.frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

private struct MeasureRow: View {
    let node: SDUINode
    let row: SDUITableRow
    let columns: [SDUIColumn]
    let plan: ColumnTable.Plan
    let context: SDUIContext

    private var views: SDUITimeViews { .shared }
    private var key: String { "\(node.id ?? "")/details/\(row.id)" }
    private var open: Bool { views.isOpen(key) }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.captionInk)
                    .rotationEffect(.degrees(open ? 90 : 0))
                    .frame(width: 16)
                    .accessibilityHidden(true)
                if plan.stacked {
                    stacked
                } else if plan.wide || open {
                    HStack(alignment: .firstTextBaseline, spacing: ColumnTable.gap) { cells() }
                } else {
                    ViewThatFits(in: .horizontal) {
                        HStack(alignment: .firstTextBaseline, spacing: ColumnTable.gap) { cells(whole: true) }
                        VStack(alignment: .leading, spacing: 2) {
                            name(under: false)
                            HStack(alignment: .firstTextBaseline, spacing: ColumnTable.gap) { cells(titled: false) }
                        }
                    }
                }
            }
            .frame(minHeight: 32)
            if open {
                details
                    .padding(.leading, 28)
                    .padding(.bottom, 8)
            }
        }
        .padding(.vertical, 6)
        .padding(.leading, CGFloat(row.depth) * 12)
        .contentShape(.rect)
        .onTapGesture(perform: toggle)
        .accessibilityElement(children: .contain)
    }

    private func cells(whole: Bool = false, titled: Bool = true) -> some View {
        ForEach(plan.shown, id: \.self) { index in
            if index == plan.shown.first {
                Group {
                    if titled { name(whole: whole) } else { VStack(alignment: .leading, spacing: 2) { below(0) } }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            } else if open, !plan.wide, !row.cell(index).textLink {
                EmptyView()
            } else {
                VStack(alignment: .trailing, spacing: 2) {
                    value(index)
                    if !open { below(index) }
                }
                .frame(width: plan.widths[index], alignment: .trailing)
            }
        }
    }

    private var stacked: some View {
        VStack(alignment: .leading, spacing: 6) {
            name()
            if !open {
                ForEach(plan.shown.dropFirst(), id: \.self) { index in
                    FlowLayout(spacing: 10) {
                        Text(columns[index].title).font(.subheadline).foregroundStyle(Color.captionInk)
                        value(index)
                    }
                }
                ForEach(plan.shown, id: \.self) { below($0) }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func name(whole: Bool = false, under: Bool = true) -> some View {
        let layout = plan.wide && !plan.stacked ? AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 6)) : AnyLayout(VStackLayout(alignment: .leading, spacing: 2))
        return Button(action: toggle) {
            layout {
                Text(row.cells.first?.text ?? "")
                    .foregroundStyle(Color.text)
                    .lineLimit(plan.wide || whole ? 1 : 2)
                    .fixedSize(horizontal: whole, vertical: false)
                    .truncationMode(columns.first?.truncate.mode ?? .tail)
                if under, !plan.stacked, !open || plan.wide { below(0) }
            }
            .multilineTextAlignment(.leading)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(words)
        .accessibilityValue(open ? "open" : "folded")
        .accessibilityIdentifier("sdui.table.row.\(row.id)")
    }

    @ViewBuilder
    private func value(_ index: Int) -> some View {
        let cell = row.cell(index)
        Group {
            if cell.textLink, let link = cell.link {
                LinkText(text: cell.text) { context.run { await $0.fire(node, .named(link.action, .string(row.id))) } }
                    .foregroundStyle(Color.text)
                    .accessibilityLabel("\(link.label), \(columns[index].title) \(cell.text)")
                    .accessibilityIdentifier("sdui.table.link.\(row.id)")
            } else {
                Text(cell.text)
                    .fontWeight(columns[index].id == plan.strong ? .semibold : .regular)
                    .foregroundStyle(Color.tone(cell.tone) ?? (cell.quiet ? Color.captionInk : .text))
                    .accessibilityHidden(true)
            }
        }
        .font(.subheadline)
        .monospacedDigit()
        .lineLimit(1)
    }

    private func below(_ index: Int) -> some View {
        ForEach(plan.under[index] ?? [], id: \.self) { child in
            let text = columns[child].underText(row.cell(child).text, first: index == 0)
            if !text.isEmpty {
                Text(text)
                    .font(.footnote.monospacedDigit())
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
                    .accessibilityHidden(true)
            }
        }
    }

    @ViewBuilder
    private var details: some View {
        let before = row.before, heads = node.timeHeads().prefix(before == nil ? 0 : 2)
        let lines = columns.indices.dropFirst().compactMap { index -> (label: String, values: [String])? in
            let now = row.cell(index).text
            guard let before else { return now.isEmpty ? nil : (columns[index].title, [now]) }
            let was = before.cell(index).text
            return was.isEmpty ? nil : (columns[index].title, [now, was])
        }
        if plan.stacked {
            VStack(alignment: .leading, spacing: 10) {
                ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                    ValueLines(label: line.label, values: line.values.enumerated().map { (heads.indices.contains($0) ? heads[$0] : "", $1) })
                }
            }
        } else {
            ValueGrid(heads: Array(heads), rows: lines)
        }
    }

    private var words: String {
        zip(columns, row.cells).filter { !$1.text.isEmpty }.enumerated().map { index, pair in index == 0 ? pair.1.text : "\(pair.0.title) \(pair.1.text)" }.joined(separator: ", ")
    }

    private func toggle() {
        withAnimation(.easeInOut(duration: 0.2)) { views.toggle(key) }
    }
}
