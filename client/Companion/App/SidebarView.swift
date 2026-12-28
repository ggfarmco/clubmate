import SwiftUI

import CompanionKit

struct NeedsYouRow: View {
    let item: NeedsYouItem
    let current: WorkspaceKey?
    var word: String?
    var open: () -> Void = {}

    var body: some View {
        if let word {
            NeedLabel(symbol: "checkmark", first: first, second: word, at: nil, answered: true)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("need.answered." + item.session.id)
        } else {
            Button(action: open) {
                NeedLabel(symbol: lines.glyph.symbol, first: first, second: lines.second, at: lines.talk == nil ? item.at : lines.talk?.since, talk: lines.talk != nil, deadline: lines.deadline.map { NeedLabel.words($0.at, by: $0.by) },
                          mac: item.offline ? nil : item.mac, workspace: lines.workspace, muted: item.offline)
            }
            .buttonStyle(.plain)
            .opacity(item.offline ? 0.6 : 1)
            .accessibilityIdentifier("need." + item.session.id)
            .accessibilityHint(item.offline ? "Read-only until the Mac is back" : "")
        }
    }

    private var lines: NeedLines { NeedLines(item, current: current) }

    private var first: Text {
        guard let command = lines.command else { return Text(lines.first) }
        return Text("Run \(Text(command).font(.mono(.body).weight(.semibold)))?")
    }
}

struct NeedLabel: View {
    let symbol: String
    let first: Text
    let second: String
    let at: Date?
    var talk = false
    var deadline: String?
    var mac: MacTag?
    var workspace: String?
    var muted = false
    var answered = false

    static func words(_ at: Date, by: String) -> String {
        "\(by.isEmpty ? "A model" : by) decides at \(at.formatted(date: .omitted, time: .shortened))"
    }

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            RowIcon(systemImage: symbol, tint: muted || answered ? nil : .onWarning, fill: muted || answered ? nil : .warning)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                first
                    .font(.body.weight(.semibold))
                    .foregroundStyle(answered ? Color.captionInk : Color.text)
                    .lineLimit(2)
                HStack(alignment: .firstTextBaseline, spacing: 0) {
                    Text(second)
                        .lineLimit(1)
                    if let workspace, mac == nil {
                        Text(" · " + workspace)
                            .lineLimit(1)
                            .layoutPriority(1)
                    }
                    if let at, talk {
                        Text(" · ")
                        age(at)
                    }
                    Spacer(minLength: 12)
                    if let at, !talk {
                        age(at)
                    }
                }
                .font(.subheadline)
                .foregroundStyle(Color.captionInk)
                if let deadline {
                    Text(deadline)
                        .font(.subheadline)
                        .foregroundStyle(Color.warningInk)
                }
                if let mac {
                    HStack(spacing: 6) {
                        Circle()
                            .fill(mac.color)
                            .frame(width: 8, height: 8)
                        Text([mac.name, workspace].compactMap { $0 }.joined(separator: " · "))
                            .lineLimit(1)
                    }
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if talk {
                TalkWord()
            } else if !answered {
                RowChevron()
                    .frame(height: 22)
            }
        }
        .contentShape(.rect)
        .listRowInsets(EdgeInsets(top: 12, leading: 16, bottom: 12, trailing: 14))
    }

    private func age(_ at: Date) -> some View {
        TimelineView(.periodic(from: .now, by: 30)) { timeline in
            Text(ShortAge.since(at, now: timeline.date))
        }
        .fixedSize()
    }
}

struct TalkWord: View {
    var body: some View {
        Text("Chat")
            .foregroundStyle(Color.warningInk)
            .fixedSize()
            .frame(maxHeight: .infinity)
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
