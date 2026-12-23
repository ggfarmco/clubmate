import SwiftUI

import CompanionKit

struct BoardNode: View {
    let node: SDUINode
    let context: SDUIContext
    @State private var opened: String?
    @Environment(\.sduiInset) private var inset
    @Environment(\.sduiPageSource) private var page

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
            BoardColumnScreen(opened: node, columnID: id, context: context, page: page)
        }
    }
}

private struct BoardColumnScreen: View {
    let opened: SDUINode
    let columnID: String
    let context: SDUIContext
    let page: SDUIPageSource?
    @State private var last: SDUINode?

    private var live: SDUINode? {
        guard let tree = page?.ui.view(context.slot)?.tree else { return nil }
        return Self.board(opened.id, in: tree)
    }

    private var node: SDUINode { live ?? last ?? opened }

    private static func board(_ id: String?, in node: SDUINode) -> SDUINode? {
        if node.type == SDUIKind.board.rawValue, node.id == id { return node }
        return node.children.lazy.compactMap { board(id, in: $0) }.first
    }

    private struct BoardSection: Identifiable {
        let id: String
        let group: SDUIBoardGroup?
        let cards: [SDUIBoardCard]
    }

    @ViewBuilder
    var body: some View {
        if let page {
            list.modifier(PageFollow(page: page))
        } else {
            list
        }
    }

    private var list: some View {
        let column = node.board()?.columns.first { $0.id == columnID }
        return List {
            if let column {
                if let note = column.note {
                    let tone = Color.tone(column.noteTone == .neutral ? nil : column.noteTone.rawValue)
                    Label {
                        Text(note)
                    } icon: {
                        if tone != nil { Image(systemName: "exclamationmark.circle") }
                    }
                    .font(.subheadline)
                    .foregroundStyle(tone ?? Color.captionInk)
                    .bareRow()
                    .listRowSeparator(.hidden)
                    .accessibilityIdentifier("sdui.board.note")
                }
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
                        if let group = section.group { BoardGroupHeader(group: group) }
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
        .onChange(of: live, initial: true) { _, live in
            if let live { last = live }
        }
    }

    private func sections(_ column: SDUIBoardColumn) -> [BoardSection] {
        guard !column.groups.isEmpty else { return [BoardSection(id: "all", group: nil, cards: column.cards)] }
        let known = Set(column.groups.map(\.id))
        let loose = column.cards.filter { $0.group.map(known.contains) != true }
        let grouped = column.groups.map { group in
            BoardSection(id: group.id, group: group, cards: column.cards.filter { $0.group == group.id })
        }
        return (loose.isEmpty ? [] : [BoardSection(id: "loose", group: nil, cards: loose)]) + grouped
    }

    private func open(_ card: SDUIBoardCard) {
        context.openPage(card.activity)
        context.run { await $0.fire(node, .named(node.string("action") ?? "open", .string(card.id))) }
    }
}

private extension DynamicTypeSize {
    func sideBySideOrStacked(_ spacing: CGFloat) -> AnyLayout {
        isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: spacing))
    }
}

private struct BoardGroupHeader: View {
    let group: SDUIBoardGroup

    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let layout = typeSize.sideBySideOrStacked(10)
        layout {
            Text(group.title)
                .lineLimit(typeSize.isAccessibilitySize ? nil : 2)
                .truncationMode(.middle)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(group.counts)
                .monospacedDigit()
                .fixedSize()
        }
        .accessibilityElement(children: .combine)
    }
}

private struct BoardCardRow: View {
    let card: SDUIBoardCard

    @Environment(\.dynamicTypeSize) private var typeSize

    private var tone: Color? { Color.tone(card.tone == .neutral ? nil : card.tone.rawValue) }
    private var large: Bool { typeSize.isAccessibilitySize }

    var body: some View {
        let heading = typeSize.sideBySideOrStacked(6)
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Image(systemName: tone == nil ? "circle" : "exclamationmark.circle")
                .font(.footnote)
                .foregroundStyle(tone ?? Color.captionInk)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 3) {
                heading {
                    Text(card.title)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(.primary)
                        .lineLimit(large ? nil : 2)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if let number = card.number {
                        Text("#" + String(number))
                            .font(.footnote)
                            .monospacedDigit()
                            .foregroundStyle(Color.captionInk)
                            .fixedSize()
                    }
                }
                Group {
                    if let fallback = card.fallback {
                        TimelineView(.everyMinute) { timeline in
                            Text(fallback.chip(now: timeline.date))
                                .fontWeight(.semibold)
                                .monospacedDigit()
                        }
                    }
                    state.foregroundStyle(tone ?? Color.captionInk)
                    if !card.marks.isEmpty {
                        Text(card.marks.joined(separator: " · "))
                    }
                    if let note = card.note {
                        if card.live {
                            live(note)
                        } else {
                            Text(note).lineLimit(large ? nil : 2)
                        }
                    }
                }
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(.rect)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(card.spoken())
    }

    @ViewBuilder
    private func live(_ phrase: String) -> some View {
        Group {
            if large {
                Text(phrase)
            } else {
                ViewThatFits(in: .horizontal) {
                    ZStack(alignment: .leading) {
                        Text(verbatim: String(repeating: "n", count: 80)).lineLimit(1).hidden()
                        Text(phrase).lineLimit(2)
                    }
                    Text(phrase).lineLimit(2, reservesSpace: true)
                }
            }
        }
        .foregroundStyle(Color.primary)
    }

    @ViewBuilder
    private var state: some View {
        if let parts = card.parts, !large {
            ViewThatFits(in: .horizontal) {
                Text(card.state).lineLimit(1)
                VStack(alignment: .leading, spacing: 0) {
                    Text(parts.who).lineLimit(1).truncationMode(.middle)
                    Text(parts.doing).lineLimit(1).minimumScaleFactor(0.9)
                }
            }
        } else {
            Text(card.state).lineLimit(large ? nil : 2)
        }
    }
}
