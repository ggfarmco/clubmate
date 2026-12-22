import SwiftUI

import CompanionKit

struct PathPeriodMenu: View {
    let period: SDUIPathPeriod
    let send: (String) -> Void

    var body: some View {
        Menu {
            Picker("Period", selection: Binding(get: { period.value }, set: send)) {
                ForEach(period.options) { Text($0.label).tag($0.id) }
            }
        } label: {
            HStack(spacing: 4) {
                Text(period.label)
                Image(systemName: "chevron.down").imageScale(.small)
            }
            .font(.subheadline)
            .foregroundStyle(Color.accent)
            .fixedSize()
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .accessibilityLabel("Period")
        .accessibilityValue(period.label)
        .accessibilityIdentifier("sdui.paths.period")
    }
}

struct PathNotes: View {
    let notes: [String]

    var body: some View {
        if !notes.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                ForEach(Array(notes.enumerated()), id: \.offset) { _, note in SmallLine(text: note) }
            }
        }
    }
}

struct PathSummaryBlock: View {
    let summary: SDUIPathSummary
    let open: (String) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let activity = summary.activity {
                Button { open(activity) } label: {
                    HStack(spacing: 8) {
                        head.frame(maxWidth: .infinity, alignment: .leading)
                        RowChevron(always: true)
                    }
                    .frame(minHeight: 44)
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("sdui.paths.open")
            } else {
                head
            }
            if let note = summary.note { SmallLine(text: note) }
            if !summary.rows.isEmpty { TimeBars(rows: summary.rows) }
            if let foot = summary.foot { SmallLine(text: foot.words) }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.paths.summary")
    }

    private var head: some View {
        HeadPair {
            Text(summary.title).font(.headline.monospacedDigit()).foregroundStyle(Color.text)
        } trailing: {
            Text(summary.span ?? "").font(.footnote.monospacedDigit()).foregroundStyle(Color.captionInk)
        }
    }
}

struct PathAgentsFold: View {
    let id: String
    let agents: SDUIPathAgents

    private var views: SDUITimeViews { .shared }
    private var key: String { id + "/agents" }

    var body: some View {
        let open = views.isOpen(key)
        VStack(alignment: .leading, spacing: 4) {
            FoldTitle(title: agents.title, note: agents.note(open: open), link: true, open: open) { views.toggle(key) }
                .accessibilityIdentifier("sdui.paths.agents")
            if open { rows }
        }
    }

    private var rows: some View {
        let counts = Array(Set(agents.rows.compactMap(\.count))), values = Array(Set(agents.rows.map(\.value)))
        return VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(agents.rows.enumerated()), id: \.offset) { _, row in
                HStack(spacing: 10) {
                    Text(row.label).lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
                    Widest(texts: counts, text: row.count ?? "").font(.footnote.monospacedDigit()).foregroundStyle(Color.captionInk)
                    ShareBar(share: row.bar).frame(maxWidth: 160)
                    Widest(texts: values, text: row.value)
                }
                .font(.subheadline.monospacedDigit())
                .foregroundStyle(Color.text)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel([row.label, row.count, row.value].compactMap(\.self).joined(separator: ", "))
            }
        }
        .frame(maxWidth: 560)
    }
}

private struct EarlyFold: View {
    let id: String
    let label: String

    private var views: SDUITimeViews { .shared }

    var body: some View {
        FoldLink(text: label, open: views.isOpen(id + "/early")) { views.toggle(id + "/early") }
            .padding(.vertical, 8)
            .accessibilityIdentifier("sdui.paths.early")
    }
}

struct PathLineRows: View {
    let id: String
    let table: SDUIPathTable
    let open: (String) -> Void

    private var lines: [SDUIPathLine] {
        table.shown(early: SDUITimeViews.shared.isOpen(id + "/early")).filter { $0.kind != .total }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let early = table.early { EarlyFold(id: id, label: early) }
            ForEach(Array(lines.enumerated()), id: \.element.id) { index, line in
                if index > 0, line.isCard, lines[index - 1].isCard { Color.border.frame(height: 1) }
                if line.isCard {
                    Button { if let activity = line.activity { open(activity) } } label: { card(line) }
                        .buttonStyle(.plain)
                        .accessibilityLabel(line.spoken)
                        .accessibilityIdentifier("sdui.paths.open.\(line.id)")
                } else {
                    SmallLine(text: line.title).padding(.vertical, 10)
                }
            }
        }
    }

    private func card(_ line: SDUIPathLine) -> some View {
        HStack(alignment: .top, spacing: 8) {
            VStack(alignment: .leading, spacing: 4) {
                Text(line.name).font(.subheadline.weight(.semibold)).foregroundStyle(Color.text).lineLimit(1)
                HStack(spacing: 12) {
                    if let share = line.bar { ShareBar(share: share) } else { Spacer(minLength: 0) }
                    Widest(texts: Array(Set(table.lines.filter(\.isCard).compactMap(\.amount))), text: line.amount ?? "")
                        .font(.subheadline.monospacedDigit())
                        .foregroundStyle(Color.text)
                }
                ForEach([line.detail, line.split].compactMap(\.self), id: \.self) { SmallLine(text: $0) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            RowChevron(always: true)
        }
        .padding(.vertical, 10)
        .contentShape(.rect)
    }
}

struct PathLineTable: View {
    let id: String
    let table: SDUIPathTable
    let picked: String?
    let open: (String) -> Void

    private static let middle = 3

    private var last: Int { table.columns.count - 1 }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            cells(name: Text(table.columns.first ?? ""), strong: false, line: nil)
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .padding(.bottom, 4)
                .accessibilityHidden(true)
            if let early = table.early { EarlyFold(id: id, label: early) }
            ForEach(table.shown(early: SDUITimeViews.shared.isOpen(id + "/early"))) { line in
                switch line.kind {
                case .note:
                    SmallLine(text: line.title).padding(.vertical, 10)
                case .total:
                    cells(name: Text(line.title), strong: true, line: line)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Color.text)
                        .frame(minHeight: 36)
                        .overlay(alignment: .top) { Color.border.frame(height: 1) }
                        .accessibilityElement(children: .ignore)
                        .accessibilityLabel(line.spoken)
                case .card, .open:
                    Button { if let activity = line.activity { open(activity) } } label: {
                        cells(name: Text(line.name), strong: false, line: line)
                            .font(.subheadline)
                            .foregroundStyle(Color.text)
                            .frame(minHeight: 44)
                            .background { if picked == line.id { Color.accentWashSteady.overlay(alignment: .leading) { Color.accent.frame(width: 2) }.padding(.horizontal, -8) } }
                            .contentShape(.rect)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(line.spoken)
                    .accessibilityIdentifier("sdui.paths.open.\(line.id)")
                }
            }
        }
    }

    private func text(_ line: SDUIPathLine, _ column: Int) -> String? {
        switch column {
        case 1: line.time
        case 2: line.waited
        case last: line.amount
        default: line.shares.indices.contains(column - Self.middle) ? line.shares[column - Self.middle] : nil
        }
    }

    private func column(_ column: Int, _ line: SDUIPathLine?) -> some View {
        ZStack(alignment: .trailing) {
            Text(table.columns[column]).font(.footnote).hidden()
            ForEach(Array(Set(table.lines.compactMap { text($0, column) })), id: \.self) { Text($0).font(.subheadline.weight(.semibold)).hidden() }
            Text(line.map { text($0, column) ?? "" } ?? table.columns[column])
        }
        .lineLimit(1)
        .fixedSize()
    }

    private func cells(name: Text, strong: Bool, line: SDUIPathLine?) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 14) {
            name
                .lineLimit(1)
                .frame(minWidth: 150, idealWidth: 150, maxWidth: .infinity, alignment: .leading)
            if last > Self.middle {
                column(1, line)
                column(2, line).foregroundStyle(Color.captionInk)
                HStack(alignment: .firstTextBaseline, spacing: 14) {
                    ForEach(Self.middle..<last, id: \.self) { column($0, line).opacity(line?.note == nil ? 1 : 0) }
                }
                .overlay(alignment: .trailing) {
                    if let note = line?.note {
                        Text(note).font(.footnote).foregroundStyle(Color.captionInk).lineLimit(1).frame(maxWidth: .infinity, alignment: .trailing)
                    }
                }
                Group { if let share = line?.bar, !strong { ShareBar(share: share) } else { Color.clear.frame(height: 6) } }
                    .frame(minWidth: 40, idealWidth: 40, maxWidth: 130)
                    .layoutPriority(1)
                    .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 5 }
                column(last, line)
            }
        }
        .monospacedDigit()
    }
}
