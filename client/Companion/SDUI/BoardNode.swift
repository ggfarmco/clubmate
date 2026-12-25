import SwiftUI

import CompanionKit

struct BoardNode: View {
    let node: SDUINode
    let context: SDUIContext

    private static let gap = 8.0
    private static let railWidth = 44.0
    private static let widest = 340.0

    @State private var opened: Set<String> = []
    @State private var position = ScrollPosition(idType: String.self)
    @State private var width = 0.0
    @Environment(\.pageScroll) private var scroll
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.horizontalSizeClass) private var sizeClass

    private var pad: Bool { PadLayout.on(sizeClass) }

    private var columnWidth: Double {
        guard !pad else { return Self.widest }
        let whole = max(width - 2 * Self.gap, 0)
        return typeSize > .xLarge ? whole : min(whole - Self.railWidth - Self.gap, Self.widest)
    }

    var body: some View {
        let board = node.board() ?? SDUIBoard(columns: [])
        ScrollView(.horizontal) {
            HStack(alignment: .top, spacing: Self.gap) {
                ForEach(board.columns) { column in
                    if column.rail, !opened.contains(column.id) {
                        BoardRail(column: column, width: Self.railWidth) { opened.insert(column.id) }
                    } else {
                        BoardColumn(column: column, selected: pad ? board.selected : nil, fold: column.rail ? { opened.remove(column.id) } : nil, open: open)
                            .frame(width: max(columnWidth, 0))
                    }
                }
            }
            .scrollTargetLayout()
        }
        .contentMargins(.horizontal, Self.gap, for: .scrollContent)
        .scrollTargetBehavior(.viewAligned)
        .scrollIndicators(.hidden)
        .scrollPosition($position, anchor: .leading)
        .onScrollGeometryChange(for: Double.self) { $0.contentOffset.x + $0.contentInsets.leading } action: { _, now in
            if !pad { scroll?.roams(now, room: .infinity) }
        }
        .onGeometryChange(for: Double.self) { $0.size.width } action: { width = $0 }
        .onChange(of: board.focusColumn, initial: true) { _, column in
            if let column { position.scrollTo(id: column, anchor: .leading) }
        }
        .animation(.easeOut(duration: 0.2), value: opened)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.board.columns")
    }

    private func open(_ card: SDUIBoardCard) {
        context.openPage(card.activity)
        context.run { await $0.fire(node, .named(node.string("action") ?? "open", .string(card.id))) }
    }
}

private extension SDUIBoardColumn {
    var ink: Color {
        guard count > 0 else { return .captionInk }
        return switch kind {
        case "needsYou": .warningInk
        case "blocked": .dangerInk
        default: .primary
        }
    }

    var spoken: String { "\(title), \(count)" }
}

private struct BoardRail: View {
    let column: SDUIBoardColumn
    let width: Double
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            VStack(spacing: 14) {
                Text("\(column.count)")
                    .font(.footnote)
                    .monospacedDigit()
                Text(column.title)
                    .font(.footnote.weight(.medium))
                    .fixedSize()
                    .rotationEffect(.degrees(-90))
                    .modifier(Upright())
            }
            .foregroundStyle(Color.captionInk)
            .padding(.vertical, 14)
            .frame(width: width)
            .frame(maxHeight: .infinity, alignment: .top)
            .background { RoundedRectangle(cornerRadius: 14).fill(Color.surface1).ignoresSafeArea(edges: .bottom) }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
        .accessibilityLabel(column.spoken)
        .accessibilityHint("Opens the column")
        .accessibilityIdentifier("sdui.board.column.\(column.id)")
    }
}

private struct Upright: ViewModifier {
    @State private var size = CGSize.zero

    func body(content: Content) -> some View {
        content
            .onGeometryChange(for: CGSize.self) { $0.size } action: { size = $0 }
            .frame(width: size.height, height: size.width)
    }
}

private struct BoardColumn: View {
    let column: SDUIBoardColumn
    let selected: String?
    let fold: (() -> Void)?
    let open: (SDUIBoardCard) -> Void

    @Environment(\.pageScroll) private var scroll
    @Environment(\.horizontalSizeClass) private var sizeClass

    private struct Reach: Equatable {
        let offset: Double
        let room: Double
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let fold {
                Button(action: fold) { heading }
                    .buttonStyle(.plain)
                    .accessibilityHint("Folds the column")
            } else {
                heading
            }
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 8) {
                    if let note = column.note { noteLine(note) }
                    ForEach(column.sections) { section in
                        if let group = section.group { BoardGroupHeader(group: group) }
                        ForEach(section.cards) { card in
                            Button { open(card) } label: { BoardTile(card: card, selected: card.id == selected) }
                                .buttonStyle(.plain)
                                .accessibilityIdentifier("sdui.board.card.\(card.id)")
                        }
                    }
                    if column.more > 0 { caption("\(column.more) more") }
                    if column.cards.isEmpty { caption("No cards") }
                }
                .padding(.horizontal, 8)
                .padding(.bottom, 12)
            }
            .scrollIndicators(.hidden)
            .onScrollGeometryChange(for: Reach.self) { Reach(offset: $0.contentOffset.y + $0.contentInsets.top, room: $0.contentSize.height + $0.contentInsets.top + $0.contentInsets.bottom - $0.containerSize.height) } action: { _, now in
                if !PadLayout.on(sizeClass) { scroll?.roams(now.offset, room: now.room) }
            }
        }
        .frame(maxHeight: .infinity, alignment: .top)
        .background {
            RoundedRectangle(cornerRadius: 14).strokeBorder(Color.border, lineWidth: 1).ignoresSafeArea(edges: .bottom)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.board.column.\(column.id)")
    }

    private var heading: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(column.title)
                .font(.headline)
                .lineLimit(1)
            Text("\(column.count)")
                .font(.footnote)
                .monospacedDigit()
            Spacer(minLength: 0)
        }
        .foregroundStyle(column.ink)
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .contentShape(.rect)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(column.spoken)
        .accessibilityAddTraits(.isHeader)
    }

    private func noteLine(_ note: String) -> some View {
        let tone = Color.tone(column.noteTone == .neutral ? nil : column.noteTone.rawValue)
        return Label {
            Text(note)
        } icon: {
            if tone != nil { Image(systemName: "exclamationmark.circle") }
        }
        .font(.footnote)
        .foregroundStyle(tone ?? Color.captionInk)
        .padding(.horizontal, 6)
        .accessibilityIdentifier("sdui.board.note")
    }

    private func caption(_ text: String) -> some View {
        Text(text)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .padding(.horizontal, 6)
    }
}

private struct BoardSection: Identifiable {
    let id: String
    let group: SDUIBoardGroup?
    let cards: [SDUIBoardCard]
}

private extension SDUIBoardColumn {
    var sections: [BoardSection] {
        guard !groups.isEmpty else { return [BoardSection(id: "all", group: nil, cards: cards)] }
        let known = Set(groups.map(\.id))
        let loose = cards.filter { $0.group.map(known.contains) != true }
        let grouped = groups.map { group in BoardSection(id: group.id, group: group, cards: cards.filter { $0.group == group.id }) }
        return (loose.isEmpty ? [] : [BoardSection(id: "loose", group: nil, cards: loose)]) + grouped
    }
}

private struct BoardTile: View {
    let card: SDUIBoardCard
    let selected: Bool

    @Environment(\.dynamicTypeSize) private var typeSize

    private var large: Bool { typeSize.isAccessibilitySize }
    private var ink: Color { Color.tone(card.tone == .neutral ? nil : card.tone.rawValue) ?? .captionInk }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(card.lead ?? card.title)
                .font(.headline)
                .foregroundStyle(card.lead == nil ? Color.primary : ink)
                .lineLimit(large ? nil : card.lead == nil ? 2 : 3)
            if card.lead != nil {
                numbered(Text(card.title))
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(large ? nil : 2)
            } else {
                numbered(Text(card.state).foregroundStyle(ink))
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(large ? nil : 2)
                if let fallback = card.fallback {
                    TimelineView(.everyMinute) { timeline in
                        Text(fallback.chip(now: timeline.date))
                            .fontWeight(.semibold)
                            .monospacedDigit()
                    }
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                }
            }
            if !card.marks.isEmpty { quiet(card.marks.joined(separator: " · ")) }
            if let note = card.note {
                if card.live { live(note) } else { quiet(note) }
            }
            if who != nil || card.act != nil { foot }
        }
        .multilineTextAlignment(.leading)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(14)
        .background(selected ? Color.selectedRow : Color.surface1, in: .rect(cornerRadius: 12))
        .contentShape(.rect(cornerRadius: 12))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(card.spoken())
        .accessibilityAddTraits(.isButton)
    }

    private func numbered(_ text: Text) -> Text {
        card.number.map { Text("#\(String($0)) · \(text)") } ?? text
    }

    private func quiet(_ text: String) -> some View {
        Text(text)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .lineLimit(large ? nil : 2)
    }

    private func live(_ phrase: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 7) {
            Circle().fill(Color.success).frame(width: 7, height: 7)
                .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 }
            Text(phrase).lineLimit(large ? 20 : 2, reservesSpace: !large)
        }
        .font(.footnote)
        .foregroundStyle(Color.primary)
    }

    private var who: String? {
        let words = [card.by, card.rule].compactMap(\.self)
        return words.isEmpty ? nil : words.joined(separator: " · ")
    }

    private var foot: some View {
        let layout = typeSize.sideBySideOrStacked(8)
        return layout {
            if let who {
                Text(who)
                    .foregroundStyle(ink)
                    .lineLimit(large ? nil : 2)
            }
            if !large { Spacer(minLength: 0) }
            if let act = card.act {
                HStack(spacing: 6) {
                    Text(act)
                    Image(systemName: "chevron.right").font(.caption.weight(.semibold))
                }
                .fixedSize()
            }
        }
        .font(.subheadline)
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
                .font(.footnote.weight(.semibold))
                .lineLimit(typeSize.isAccessibilitySize ? nil : 2)
                .truncationMode(.middle)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(group.counts)
                .font(.footnote)
                .monospacedDigit()
                .fixedSize()
        }
        .foregroundStyle(Color.captionInk)
        .padding(.horizontal, 6)
        .padding(.top, 6)
        .accessibilityElement(children: .combine)
    }
}
