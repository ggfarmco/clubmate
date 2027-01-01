import SwiftUI

import CompanionKit

struct NeedsYouRow: View {
    let item: NeedsYouItem
    let current: WorkspaceKey?
    var word: String?
    var open: () -> Void = {}

    var body: some View {
        if let word {
            RequestLabel(facts: RequestFacts(symbol: "checkmark", mark: .answered, question: question, title: lines.second, who: word, arrow: false))
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("need.answered." + item.session.id)
        } else {
            Button(action: open) {
                RequestLabel(facts: facts)
            }
            .buttonStyle(.plain)
            .opacity(item.offline ? 0.6 : 1)
            .accessibilityIdentifier("need." + item.session.id)
            .accessibilityHint(item.offline ? "Read-only until \(item.mac?.name ?? "the computer") is back" : "")
        }
    }

    private var lines: NeedLines { NeedLines(item, current: current) }

    private var question: Text { RequestFacts.question(lines.first, command: lines.command) }

    private var facts: RequestFacts {
        RequestFacts(symbol: lines.symbol ?? lines.glyph.symbol, mark: item.offline ? .muted : .waits, question: question, title: lines.second,
                     deadline: lines.deadline.map { RequestFacts.words($0.at, by: $0.by) }, who: lines.who, place: lines.workspace, since: lines.since, word: lines.word, mac: item.offline ? nil : item.mac)
    }
}

extension NeedLines.Glyph {
    var symbol: String {
        switch self {
        case .gate: "checkmark.seal"
        case .question: "questionmark.bubble"
        case .permission: "hand.raised"
        case .step: "dollarsign"
        case .attention: "exclamationmark"
        case .connect: "folder.badge.plus"
        case .talk: "text.bubble"
        }
    }
}

struct TrailFeed: View {
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation

    private struct Look: Equatable {
        let shown: Bool
        let needs: [NeedsYouItem]
    }

    var body: some View {
        let shown = navigation.path.contains { $0.destination == .inbox }
        Color.clear
            .onChange(of: Look(shown: shown, needs: shown ? model.needsYou() : []), initial: true) { _, look in
                guard look.shown else {
                    if navigation.trail != WaitingTrail<NeedsYouItem>() { navigation.trail = WaitingTrail<NeedsYouItem>() }
                    return
                }
                navigation.trail.update(look.needs, listed: listed, word: word)
            }
    }

    private func listed(_ item: NeedsYouItem) -> Bool {
        guard let connection = model.connection(item.computer), connection.link.state == .online else { return false }
        return connection.workspaces.contains { $0.id == item.workspace.id }
    }

    private func word(_ item: NeedsYouItem) -> String {
        item.row.flatMap { row in model.connection(item.computer)?.word(for: row, workspace: item.workspace.id) } ?? WaitingAnswer.here
    }
}

struct RowIcon: View {
    let image: Image
    var tint: Color?
    var fill: Color?

    init(systemImage: String, tint: Color? = nil, fill: Color? = nil) {
        self.init(image: Image(systemName: systemImage), tint: tint, fill: fill)
    }

    init(image: Image, tint: Color? = nil, fill: Color? = nil) {
        self.image = image
        self.tint = tint
        self.fill = fill
    }

    var body: some View {
        image
            .font(.system(size: 14, weight: .medium))
            .foregroundStyle(tint ?? Color.captionInk)
            .frame(width: 28, height: 28)
            .background(fill ?? Color.chipFill, in: .circle)
    }
}

struct RowChevron: View {
    var always = false
    @Environment(AppNavigation.self) private var navigation: AppNavigation?
    @Environment(\.rowFaintInk) private var ink

    var body: some View {
        if always || navigation?.layout == .compact {
            Image(systemName: "chevron.right")
                .font(.footnote.weight(.semibold))
                .foregroundStyle(ink)
                .accessibilityHidden(true)
        }
    }
}

extension CompanionModel {
    var inboxHasNews: Bool {
        inboxSplit().count > 0
    }
}

extension View {
    func listRowDensity(_ vertical: CGFloat = 11) -> some View {
        listRowInsets(.vertical, vertical)
    }
}
