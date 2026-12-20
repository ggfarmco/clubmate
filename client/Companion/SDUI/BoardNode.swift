import SwiftUI

import CompanionKit

struct BoardNode: View {
    let node: SDUINode
    let context: SDUIContext
    @State private var opened: String?
    @Environment(\.sduiInset) private var inset

    var body: some View {
        let board = node.board() ?? SDUIBoard(columns: [])
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(board.columns.enumerated()), id: \.element.id) { index, column in
                if index > 0 { Divider().padding(.leading, 16) }
                Button {
                    opened = column.id
                } label: {
                    HStack(spacing: 10) {
                        Text(column.title)
                            .font(.body)
                            .foregroundStyle(.primary)
                            .lineLimit(1)
                        Spacer(minLength: 0)
                        Text("\(column.count)")
                            .font(.body)
                            .monospacedDigit()
                            .foregroundStyle(column.kind == "needsYou" && column.count > 0 ? Color.warningInk : Color.captionInk)
                        RowChevron(always: true).environment(\.rowFaintInk, .faint)
                    }
                    .padding(.horizontal, 16)
                    .frame(minHeight: 50)
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("sdui.board.column.\(column.id)")
            }
        }
        .background(Color.surface1, in: .rect(cornerRadius: 20))
        .padding(.horizontal, inset)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.board.columns")
        .navigationDestination(item: $opened) { id in
            BoardColumnScreen(node: node, columnID: id, context: context)
        }
    }
}

private struct BoardColumnScreen: View {
    let node: SDUINode
    let columnID: String
    let context: SDUIContext

    private struct BoardSection: Identifiable {
        let id: String
        let title: String?
        let cards: [SDUIBoardCard]
    }

    var body: some View {
        let column = node.board()?.columns.first { $0.id == columnID }
        List {
            if let column {
                ForEach(sections(column)) { section in
                    SwiftUI.Section {
                        ForEach(section.cards) { card in
                            Button {
                                open(card)
                            } label: {
                                BoardCardRow(card: card)
                            }
                            .buttonStyle(.plain)
                            .accessibilityIdentifier("sdui.board.card.\(card.id)")
                        }
                    } header: {
                        if let title = section.title { Text(title) }
                    }
                }
                if column.more > 0 {
                    Text("\(column.more) more")
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
                if column.cards.isEmpty {
                    Text("No cards")
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
        }
        .columnList()
        .navigationTitle(column?.title ?? "")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func sections(_ column: SDUIBoardColumn) -> [BoardSection] {
        guard !column.groups.isEmpty else { return [BoardSection(id: "all", title: nil, cards: column.cards)] }
        let known = Set(column.groups.map(\.id))
        let loose = column.cards.filter { $0.group.map(known.contains) != true }
        let grouped = column.groups.map { group in
            let title = group.queued > 0 ? "\(group.title) \(group.count) · \(group.queued) queued" : "\(group.title) \(group.count)"
            return BoardSection(id: group.id, title: title, cards: column.cards.filter { $0.group == group.id })
        }
        return (loose.isEmpty ? [] : [BoardSection(id: "loose", title: nil, cards: loose)]) + grouped
    }

    private func open(_ card: SDUIBoardCard) {
        context.openPage(card.activity)
        context.run { await $0.fire(node, .named(node.string("action") ?? "open", .string(card.id))) }
    }
}

private struct BoardCardRow: View {
    let card: SDUIBoardCard

    private var tone: Color? { Color.tone(card.tone == .neutral ? nil : card.tone.rawValue) }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Image(systemName: tone == nil ? "circle" : "exclamationmark.circle")
                .font(.footnote)
                .foregroundStyle(tone ?? Color.captionInk)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(card.title)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(.primary)
                        .lineLimit(2)
                    if let number = card.number {
                        Text("#" + String(number))
                            .font(.footnote)
                            .monospacedDigit()
                            .foregroundStyle(Color.captionInk)
                    }
                }
                if let fallback = card.fallback {
                    TimelineView(.everyMinute) { timeline in
                        line(chip: fallback.chip(now: timeline.date))
                    }
                } else {
                    line(chip: nil)
                }
                if let note = card.note {
                    Text(note)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(.rect)
    }

    private func line(chip: String?) -> some View {
        let state = Text(card.state).foregroundStyle(tone ?? Color.captionInk)
        let marks = card.marks.isEmpty ? Text("") : Text(" · " + card.marks.joined(separator: " · "))
        let lead = chip.map { Text($0).fontWeight(.semibold).monospacedDigit().foregroundStyle(Color.captionInk) }
        return Text("\(lead ?? Text(""))\(chip == nil ? Text("") : Text(" · "))\(state)\(marks)")
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
    }
}
