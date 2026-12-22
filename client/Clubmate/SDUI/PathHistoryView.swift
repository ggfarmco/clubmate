import SwiftUI

import ClubmateKit
import ClubmateShared

struct PathPeriodMenu: View {
    let id: String
    let period: SDUIPathPeriod

    @State private var hovering = false
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    var body: some View {
        Menu {
            Picker("Period", selection: Binding(get: { period.value }, set: { send($0) })) {
                ForEach(period.options) { Text($0.label).tag($0.id) }
            }
            .pickerStyle(.inline)
            .labelsHidden()
        } label: {
            HStack(spacing: theme.spacing.s) {
                Text(period.label).font(theme.ui).foregroundStyle(hovering ? theme.foreground : theme.text2)
                Image(systemName: SymbolName.resolve("chevron.down")).font(theme.glyph).foregroundStyle(theme.muted)
            }
            .contentShape(Rectangle())
        }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .fixedSize()
        .focusable(false)
        .onHover { hovering = $0 }
        .accessibilityLabel("Period, \(period.label)")
        .testMenu(id + "/period", period.options.map { LayoutMenuItem(title: $0.label) })
    }

    private func send(_ value: String) {
        dispatch(SDUINode(type: "cardpaths", id: id, props: ["action": .string(period.action)]), .named(period.action, .string(value)))
    }
}

struct PathSummaryView: View {
    let id: String
    let summary: SDUIPathSummary
    let open: (String) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            HeadLine {
                if let activity = summary.activity {
                    Button { open(activity) } label: {
                        Text(summary.title).font(theme.strong).foregroundStyle(theme.foreground).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .focusable(false)
                    .help("Open " + summary.title)
                } else {
                    Text(summary.title).font(theme.strong).foregroundStyle(theme.foreground)
                }
            } trailing: {
                Text(summary.span ?? "").font(theme.uiSmall).foregroundStyle(theme.muted)
            }
            if let note = summary.note { SmallLine(text: note) }
            if !summary.rows.isEmpty { TimeBars(id: id + "/summary", rows: summary.rows) }
            if let foot = summary.foot { SmallLine(text: foot.words) }
        }
    }
}

struct PathAgentsView: View {
    let id: String
    let agents: SDUIPathAgents
    var lead: String?

    @Environment(\.theme) private var theme

    private var views: SDUITimeViews { .shared }
    private var key: String { id + "/agents" }

    var body: some View {
        let open = views.isOpen(key)
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            FlowLayout(spacing: theme.spacing.section) {
                if let lead { Text(lead).font(theme.ui).foregroundStyle(theme.text2) }
                FoldHeading(title: agents.title, note: agents.note(open: open), open: open) { views.toggle(key) }
                    .testRow(key, label: agents.title, selected: open)
            }
            if open { rows }
        }
    }

    private var rows: some View {
        let labels = min(PathText.width(agents.rows.map(\.label), theme: theme), 180 * theme.uiSize / 12)
        let counts = PathText.width(agents.rows.compactMap(\.count), theme: theme, small: true)
        let values = PathText.width(agents.rows.map(\.value), theme: theme)
        return VStack(alignment: .leading, spacing: theme.spacing.xs) {
            ForEach(Array(agents.rows.enumerated()), id: \.offset) { index, row in
                HStack(spacing: theme.spacing.xl) {
                    Text(row.label).truncationMode(.label).help(row.label).frame(width: labels, alignment: .leading)
                    Text(row.count ?? "").font(theme.uiSmall).foregroundStyle(theme.muted).frame(width: counts, alignment: .trailing)
                    ShareBar(share: row.bar)
                    Text(row.value).frame(width: values, alignment: .trailing)
                }
                .font(theme.ui)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .frame(minHeight: theme.pill)
                .accessibilityElement(children: .combine)
                .testRow("\(key)/\(index)", label: [row.label, row.count, row.value].compactMap(\.self).joined(separator: SDUIItem.separator), selected: false)
            }
        }
        .frame(maxWidth: 480 * theme.uiSize / 12)
    }
}

struct PathLines: View {
    let id: String
    let table: SDUIPathTable
    let wide: Bool
    let picked: String?
    @Binding var hovered: String?
    let open: (String) -> Void

    @Environment(\.theme) private var theme

    private static let middle = 3

    private var k: CGFloat { theme.uiSize / 12 }
    private var views: SDUITimeViews { .shared }
    private var early: String { id + "/early" }
    private var gap: CGFloat { theme.spacing.xl }

    var body: some View {
        let widths = wide ? self.widths : []
        VStack(alignment: .leading, spacing: wide ? 0 : theme.spacing.l) {
            if wide { heads(widths) }
            if let label = table.early { fold(label) }
            ForEach(table.shown(early: views.isOpen(early))) { line in
                row(line, widths)
            }
        }
    }

    private var widths: [CGFloat] {
        table.columns.indices.dropFirst().map { column in
            let texts = table.lines.compactMap { text($0, column) }
            return max(PathText.width([table.columns[column]], theme: theme, small: true), PathText.width(texts, theme: theme, bold: true))
        }
    }

    private func text(_ line: SDUIPathLine, _ column: Int) -> String? {
        switch column {
        case 1: line.time
        case 2: line.waited
        case table.columns.count - 1: line.amount
        default: line.shares.indices.contains(column - Self.middle) ? line.shares[column - Self.middle] : nil
        }
    }

    private func fold(_ label: String) -> some View {
        let parts = label.split(separator: SDUIItem.separator, maxSplits: 1).map(String.init)
        return FoldHeading(title: parts.first ?? label, note: parts.count > 1 ? parts[1] : nil, quiet: true, open: views.isOpen(early)) { views.toggle(early) }
            .padding(.vertical, theme.spacing.s)
            .testRow(early, label: label, selected: views.isOpen(early))
    }

    private func heads(_ widths: [CGFloat]) -> some View {
        cells(widths, name: Text(table.columns.first ?? "")) { table.columns[$0] } middle: { nil } bar: { Color.clear.frame(height: 1) }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .padding(.bottom, theme.spacing.s)
    }

    private func cells(_ widths: [CGFloat], name: Text, text: @escaping (Int) -> String?, middle: () -> String?, @ViewBuilder bar: () -> some View) -> some View {
        let last = widths.count
        let shares = last > Self.middle ? Array(widths[(Self.middle - 1)..<(last - 1)]) : []
        return HStack(alignment: .firstTextBaseline, spacing: gap) {
            name
                .truncationMode(.label)
                .frame(minWidth: 180 * k, idealWidth: 180 * k, maxWidth: .infinity, alignment: .leading)
            ForEach(1..<min(Self.middle, last + 1), id: \.self) { column in
                Text(text(column) ?? "")
                    .foregroundStyle(column == 2 ? AnyShapeStyle(theme.muted) : AnyShapeStyle(.foreground))
                    .frame(width: widths[column - 1], alignment: .trailing)
            }
            if let note = middle() {
                Text(note)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .truncationMode(.label)
                    .help(note)
                    .frame(width: shares.reduce(0, +) + gap * CGFloat(max(shares.count - 1, 0)), alignment: .trailing)
            } else {
                ForEach(Array(shares.enumerated()), id: \.offset) { index, width in
                    Text(text(index + Self.middle) ?? "").frame(width: width, alignment: .trailing)
                }
            }
            bar()
                .frame(minWidth: 60 * k, idealWidth: 60 * k, maxWidth: 140 * k)
                .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 * k }
            Text(text(last) ?? "").frame(width: widths.last ?? 0, alignment: .trailing)
        }
        .lineLimit(1)
    }

    @ViewBuilder
    private func row(_ line: SDUIPathLine, _ widths: [CGFloat]) -> some View {
        switch line.kind {
        case .note:
            SmallLine(text: line.title)
                .padding(.vertical, theme.spacing.m)
                .testRow("\(id)/\(line.id)", label: line.title, selected: false)
        case .total:
            if wide {
                cells(widths, name: Text(line.title)) { text(line, $0) } middle: { line.note } bar: { Color.clear.frame(height: 1) }
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                    .padding(.vertical, theme.spacing.m)
                    .overlay(alignment: .top) { theme.borderStrong.frame(height: 1) }
                    .testRow("\(id)/\(line.id)", label: line.spoken, selected: false)
            }
        case .card, .open:
            Button { if let activity = line.activity { open(activity) } } label: {
                Group {
                    if wide {
                        cells(widths, name: name(line)) { text(line, $0) } middle: { line.note } bar: { bar(line) }
                            .foregroundStyle(theme.foreground)
                            .padding(.vertical, theme.spacing.s + 1)
                    } else {
                        narrow(line).padding(.vertical, theme.spacing.xs)
                    }
                }
                .font(theme.ui)
                .background(alignment: .leading) { wash(line) }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .focusable(false)
            .onHover { inside in
                if inside { hovered = line.id } else if hovered == line.id { hovered = nil }
            }
            .help("Open " + line.name)
            .accessibilityLabel(line.spoken)
            .testRow("\(id)/\(line.id)", label: line.spoken, selected: picked == line.id)
        }
    }

    private func name(_ line: SDUIPathLine) -> Text {
        Text("\(Text(line.tag ?? "").font(theme.strong)) \(line.title)")
    }

    @ViewBuilder
    private func bar(_ line: SDUIPathLine) -> some View {
        if let share = line.bar { ShareBar(share: share) } else { Color.clear.frame(height: 1) }
    }

    @ViewBuilder
    private func wash(_ line: SDUIPathLine) -> some View {
        if picked == line.id {
            theme.selected
                .overlay(alignment: .leading) { theme.accent.frame(width: 2) }
                .padding(.horizontal, -theme.spacing.m)
        } else if hovered == line.id {
            theme.hover.padding(.horizontal, -theme.spacing.m)
        }
    }

    private func narrow(_ line: SDUIPathLine) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            HStack(alignment: .firstTextBaseline, spacing: gap) {
                name(line).foregroundStyle(theme.foreground).lineLimit(1).truncationMode(.label)
                Spacer(minLength: 0)
                Text(line.amount ?? "").foregroundStyle(theme.foreground).lineLimit(1).fixedSize()
            }
            if let share = line.bar { ShareBar(share: share) }
            ForEach([line.detail, line.split].compactMap(\.self), id: \.self) { SmallLine(text: $0) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
