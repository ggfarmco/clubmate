import SwiftUI

import CompanionKit

struct BoardNode: View {
    let node: SDUINode
    let context: SDUIContext

    private static let gap = 8.0
    private static let railWidth = 44.0

    @Environment(\.factoryPosition) private var saved
    @State private var fallback = FactoryPosition()
    private var page: FactoryPosition { saved ?? fallback }
    @State private var width = 0.0
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.horizontalSizeClass) private var sizeClass

    private var pad: Bool { PadLayout.on(sizeClass) }

    private func columnWidth(_ board: SDUIBoard) -> Double {
        let rails = board.columns.count { $0.rail && !page.opened.contains($0.id) }
        let count = board.columns.count
        let available = width - Double(count + 1) * Self.gap - Double(rails) * Self.railWidth
        let share = available / Double(max(1, count - rails))
        let target = share >= 260 && !typeSize.isAccessibilitySize ? share : 320
        return min(target, max(0, width - 2 * Self.gap))
    }

    var body: some View {
        let position = page.anchor("horizontal")
        let board = node.board() ?? SDUIBoard(columns: [])
        let columnWidth = columnWidth(board)
        ScrollView(.horizontal) {
            HStack(alignment: .top, spacing: Self.gap) {
                ForEach(width > 0 ? board.columns : []) { column in
                    if column.rail, !page.opened.contains(column.id) {
                        BoardRail(column: column, width: Self.railWidth) { page.opened.insert(column.id) }
                    } else {
                        BoardColumn(column: column, position: page.anchor("column/" + column.id), selected: pad ? board.selected : nil, fold: column.rail ? { page.opened.remove(column.id) } : nil, press: press)
                            .frame(width: max(columnWidth, 0))
                    }
                }
            }
            .scrollTargetLayout()
        }
        .contentMargins(.horizontal, Self.gap, for: .scrollContent)
        .scrollTargetBehavior(.viewAligned)
        .scrollIndicators(.hidden)
        .modifier(FactoryScroll(saved: position, edge: .leading, ready: width > 0, focus: board.focusColumn))
        .onGeometryChange(for: Double.self) { $0.size.width } action: { width = $0 }
        .animation(.easeOut(duration: 0.2), value: page.opened)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.board.columns")
    }

    private var press: BoardPress {
        BoardPress(card: open) { card, agent in
            guard let action = node.string("agentAction") else { return open(card) }
            context.run { await $0.fire(node, .named(action, .object(["card": .string(card.id), "run": .string(agent.run ?? "")]))) }
        }
    }

    private func open(_ card: SDUIBoardCard) {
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
    @Binding var position: String?
    let selected: String?
    let fold: (() -> Void)?
    let press: BoardPress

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
                            BoardTile(card: card, selected: card.id == selected, press: press)
                                .id(card.id)
                                .accessibilityIdentifier("sdui.board.card.\(card.id)")
                        }
                    }
                    if column.more > 0 { caption("\(column.more) more") }
                    if column.cards.isEmpty { caption("No cards") }
                }
                .scrollTargetLayout()
                .padding(.horizontal, 8)
                .padding(.bottom, 12)
            }
            .modifier(FactoryScroll(saved: $position))
            .scrollIndicators(.hidden)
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
                .wholeText()
            Text("\(column.count)")
                .font(.footnote)
                .monospacedDigit()
                .fixedSize()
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

/// What a press on each part of a tile opens.
struct BoardPress {
    let card: (SDUIBoardCard) -> Void
    let agent: (SDUIBoardCard, SDUIBoardCard.Agent) -> Void
}

private struct BoardTile: View {
    let card: SDUIBoardCard
    let selected: Bool
    let press: BoardPress

    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(AppNavigation.self) private var navigation: AppNavigation?

    private var large: Bool { typeSize.isAccessibilitySize }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(card.ask ?? card.title)
                .font(.headline)
                .foregroundStyle(card.ask == nil ? Color.primary : Color.warningInk)
                .lineLimit(large || card.ask != nil ? nil : 3)
            if card.number != nil || card.epic != nil || card.stage != nil || card.agent != nil { meta }
            if card.ask != nil {
                Text(card.title)
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(large ? nil : 2)
            }
            if let stuck = card.stuck {
                Text(stuck)
                    .font(.footnote)
                    .foregroundStyle(Color.dangerInk)
                    .wholeText()
            }
            if let below = card.below {
                Text(below)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(large ? nil : 2)
            }
        }
        .multilineTextAlignment(.leading)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(14)
        .background(selected ? Color.selectedRow : Color.surface1, in: .rect(cornerRadius: 12))
        .contentShape(.rect(cornerRadius: 12))
        .onTapGesture { press.card(card) }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(card.spoken())
        .accessibilityAddTraits(.isButton)
        .accessibilityAction { press.card(card) }
        .accessibilityActions {
            if let agent = card.agent, agent.run != nil {
                Button("Open the session of \(agent.name)") { press.agent(card, agent) }
            }
            if let epic = card.epic {
                Button("Open \(epic.label)") { navigation?.open(epic) }
            }
        }
    }

    private var meta: some View {
        let layout = typeSize.sideBySideOrStacked(10)
        return layout {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                if let number = card.number {
                    Text("#" + String(number))
                        .monospacedDigit()
                        .foregroundStyle(Color.captionInk)
                        .fixedSize()
                }
                if let epic = card.epic { EpicLink(epic: epic) }
            }
            if !large { Spacer(minLength: 0) }
            if let stage = card.stage {
                Text(stage).lineLimit(1)
            } else if let agent = card.agent {
                name(agent)
            }
        }
        .font(.subheadline)
    }

    @ViewBuilder private func name(_ agent: SDUIBoardCard.Agent) -> some View {
        if agent.run == nil {
            Text(agent.name)
                .foregroundStyle(Color.captionInk)
                .lineLimit(1)
        } else {
            Button { press.agent(card, agent) } label: {
                HStack(spacing: 5) {
                    Image(systemName: "text.bubble").font(.footnote)
                    Text(agent.name).lineLimit(1)
                }
                .foregroundStyle(Color.accent)
                .padding(.vertical, 12)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .padding(.vertical, -12)
        }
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
