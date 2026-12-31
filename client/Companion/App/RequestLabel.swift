import SwiftUI

import ClubmateProtocol
import CompanionKit

/// One request of Needs you: the question, what it is about, and then the facts. An unknown fact is nil and has no place.
struct RequestFacts {
    enum Mark {
        case waits
        case broken
        case answered
        case muted
    }

    var symbol: String
    var mark = Mark.waits
    var question: Text
    var title: String?
    var deadline: String?
    var who: String?
    var place: String?
    var since: Date?
    var word: String?
    var mac: MacTag?
    var arrow = true

    static func question(_ words: String, command: String?) -> Text {
        guard let command else { return Text(words) }
        return Text("Run \(Text(command).font(.mono(.body).weight(.semibold)))?")
    }

    static func words(_ deadline: Date, by: String) -> String {
        "\(by.isEmpty ? "A model" : by) decides at \(deadline.formatted(date: .omitted, time: .shortened))"
    }
}

extension RequestFacts {
    init(_ card: WaitingRow.Card, title: String, place: String?, arrow: Bool) {
        let question = card.question ?? title
        self.init(symbol: card.icon, question: Self.question(question, command: card.command), title: title == question ? nil : title,
                  deadline: card.deadline.map { Self.words($0.at, by: $0.by) }, who: card.who, place: place, since: card.since, word: card.word, arrow: arrow)
    }
}

struct RequestLabel: View {
    let facts: RequestFacts
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        Group {
            if typeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 8) {
                    HStack {
                        icon
                        Spacer()
                        arrow
                    }
                    words
                }
            } else {
                HStack(alignment: .top, spacing: 12) {
                    icon
                    words
                    arrow.frame(height: 22)
                }
            }
        }
        .contentShape(.rect)
    }

    @ViewBuilder private var arrow: some View {
        if facts.arrow { RowChevron() }
    }

    private var icon: some View {
        let (ink, fill): (Color?, Color?) = switch facts.mark {
        case .waits: (.onWarning, .warning)
        case .broken: (.dangerInk, .danger.opacity(0.18))
        case .answered, .muted: (nil, nil)
        }
        return RowIcon(systemImage: facts.symbol, tint: ink, fill: fill)
            .accessibilityHidden(true)
    }

    private var words: some View {
        VStack(alignment: .leading, spacing: 3) {
            facts.question
                .font(.body.weight(.semibold))
                .foregroundStyle(facts.mark == .answered ? Color.captionInk : Color.text)
            if let title = facts.title {
                Text(title)
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
            }
            line
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
            if let mac = facts.mac {
                HStack(spacing: 6) {
                    Circle()
                        .fill(mac.color)
                        .frame(width: 8, height: 8)
                        .accessibilityHidden(true)
                    Text([mac.name, facts.place].compactMap(\.self).joined(separator: SDUIItem.separator))
                }
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
            }
        }
        .multilineTextAlignment(.leading)
        .fixedSize(horizontal: false, vertical: true)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private enum Fact: Hashable {
        case deadline(String)
        case plain(String)
        case age(Date)
        case word(String)
    }

    private var list: [Fact] {
        let people = [facts.who, facts.mac == nil ? facts.place : nil].compactMap(\.self)
            .flatMap { $0.components(separatedBy: SDUIItem.separator) }
        return [facts.deadline.map(Fact.deadline)].compactMap(\.self) + people.map(Fact.plain)
            + [facts.since.map(Fact.age), facts.word.map(Fact.word)].compactMap(\.self)
    }

    @ViewBuilder private var line: some View {
        if !list.isEmpty {
            FactFlow {
                ForEach(Array(list.enumerated()), id: \.offset) { index, fact in
                    if index > 0 {
                        Text(SDUIItem.separator)
                            .accessibilityHidden(true)
                            .layoutValue(key: FactFlow.Dot.self, value: true)
                    }
                    text(fact)
                }
            }
        }
    }

    @ViewBuilder
    private func text(_ fact: Fact) -> some View {
        switch fact {
        case .deadline(let words): Text(words).foregroundStyle(Color.warningInk)
        case .plain(let words): Text(words)
        case .age(let since):
            TimelineView(.periodic(from: .now, by: 30)) { timeline in
                Text(ShortAge.since(since, now: timeline.date).replacing(" ", with: "\u{A0}"))
            }
        case .word(let word):
            Text(word)
                .fontWeight(.semibold)
                .foregroundStyle(facts.mark == .broken ? Color.dangerInk : Color.warningInk)
        }
    }
}

/// Puts the facts in lines. A fact goes to the next line as a whole, and the dot before it is then not shown.
struct FactFlow: Layout {
    struct Dot: LayoutValueKey {
        static let defaultValue = false
    }

    private func places(_ width: CGFloat, _ subviews: Subviews) -> (spots: [CGRect?], size: CGSize) {
        var spots: [CGRect?] = Array(repeating: nil, count: subviews.count)
        var (x, y, row, widest) = (CGFloat.zero, CGFloat.zero, CGFloat.zero, CGFloat.zero)
        var dot: Int?
        for (index, view) in subviews.enumerated() {
            guard !view[Dot.self] else {
                dot = index
                continue
            }
            let whole = view.sizeThatFits(.unspecified)
            let size = whole.width > width ? view.sizeThatFits(ProposedViewSize(width: width, height: nil)) : whole
            if let dot {
                let gap = subviews[dot].sizeThatFits(.unspecified)
                if x + gap.width + size.width <= width {
                    spots[dot] = CGRect(origin: CGPoint(x: x, y: y), size: gap)
                    x += gap.width
                } else {
                    (x, y, row) = (0, y + row, 0)
                }
            }
            dot = nil
            spots[index] = CGRect(origin: CGPoint(x: x, y: y), size: size)
            x += size.width
            row = max(row, size.height)
            widest = max(widest, x)
        }
        return (spots, CGSize(width: widest, height: y + row))
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout Void) -> CGSize {
        places(proposal.width ?? .infinity, subviews).size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout Void) {
        for (view, spot) in zip(subviews, places(bounds.width, subviews).spots) {
            guard let spot else {
                view.place(at: CGPoint(x: bounds.minX - 10_000, y: bounds.minY), proposal: .unspecified)
                continue
            }
            view.place(at: CGPoint(x: bounds.minX + spot.minX, y: bounds.minY + spot.minY), proposal: ProposedViewSize(spot.size))
        }
    }
}

enum RequestCards {
    static let gap: CGFloat = 8
    static let insets = EdgeInsets(top: 12, leading: 14, bottom: 12, trailing: 14)
}

extension View {
    /// The space under a request card in a list. The last card keeps the space of its list.
    @ViewBuilder
    func requestCard(last: Bool) -> some View {
        if last { self } else { listSectionSpacing(RequestCards.gap) }
    }
}
