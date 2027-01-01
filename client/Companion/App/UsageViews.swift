import SwiftUI

import ClubmateShared
import CompanionKit

struct UsageSheet: Identifiable, Hashable {
    let computer: String

    var id: String { computer }
}

extension UsageLevel {
    var ink: Color {
        switch self {
        case .warning: .warningInk
        case .exhausted: .dangerInk
        }
    }
}

/// The nearest limit of the computer over a list. With nothing current to say it is a quiet door to the sheet.
struct UsageHeaderLine: View {
    let computer: String
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        TimelineView(.periodic(from: .now, by: 60)) { timeline in
            let line = model.limits(first: computer).line(now: timeline.date)
            Button {
                navigation.usageSheet = UsageSheet(computer: computer)
            } label: {
                Text(line?.sentence(now: timeline.date) ?? UsageWords.title)
                    .font(.subheadline.monospacedDigit())
                    .foregroundStyle(line?.level?.ink ?? .captionInk)
                    .multilineTextAlignment(.trailing)
                    .padding(.vertical, 12)
                    .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .padding(.vertical, -12)
            .accessibilityLabel([UsageWords.title, line?.detail(now: timeline.date)].compactMap(\.self).joined(separator: ". "))
            .accessibilityHint("Shows the limits of each account")
            .accessibilityIdentifier("usage.header")
        }
    }
}

struct UsageLimitsView: View {
    let computerID: String
    @State private var refreshing = false
    @State private var failed: [String] = []
    @Environment(CompanionModel.self) private var model
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            TimelineView(.periodic(from: .now, by: 30)) { timeline in
                let board = model.limits(first: computerID)
                let mine = board.groups.first, others = board.groups.dropFirst().flatMap(\.entries)
                List {
                    if let source = mine?.source, !source.online {
                        Section {
                        } header: {
                            title(source.name + " · Offline")
                        }
                    }
                    ForEach(mine?.entries ?? []) { section($0, now: timeline.date) }
                    ForEach(others) { entry in
                        section(entry, title: entry.id == others.first?.id ? "Your other computers" : nil, now: timeline.date)
                    }
                    Section {
                    } footer: {
                        Text(note(board))
                            .accessibilityIdentifier("usage.note")
                    }
                }
                .formList()
                .accessibilityIdentifier("usage.sheet")
            }
            .navigationTitle(UsageWords.title)
            .toolbarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(role: .close) { dismiss() }
                }
                if !model.limitReaders.isEmpty {
                    ToolbarItem(placement: .primaryAction) {
                        Button(refreshing ? "Refreshing" : "Refresh") { Task { await refresh() } }
                            .disabled(refreshing)
                            .accessibilityIdentifier("usage.refresh")
                    }
                }
            }
        }
        .presentationDetents([.medium, .large])
        .task { await refresh() }
    }

    private func refresh() async {
        guard !refreshing else { return }
        refreshing = true
        failed = await model.refreshLimits()
        refreshing = false
    }

    private func note(_ board: UsageBoard) -> String {
        if let source = board.groups.first?.source, !source.online { return "Reconnect to \(source.name) to refresh." }
        if !failed.isEmpty { return "Couldn't refresh \(failed.joined(separator: ", ")). Try again." }
        return ["Each limit is separate.", UsageWords.byTurn(board.byTurn)].compactMap(\.self).joined(separator: " ")
    }

    private func title(_ text: String) -> some View {
        Text(text)
            .font(.subheadline.weight(.semibold))
            .foregroundStyle(.primary)
            .textCase(nil)
    }

    private func section(_ entry: UsageEntry, title lead: String? = nil, now: Date) -> some View {
        let source = [entry.computers.joined(separator: ", "), entry.status(now: now)].filter { !$0.isEmpty }.joined(separator: " · ")
        return Section {
            ForEach(entry.rows(now: now)) { UsageRowView(row: $0) }
            if let message = entry.message {
                Text(message)
                    .listRowDensity()
            }
        } header: {
            VStack(alignment: .leading, spacing: 12) {
                if let lead { title(lead) }
                VStack(alignment: .leading, spacing: 2) {
                    Text([entry.title, entry.account].filter { !$0.isEmpty }.joined(separator: " · "))
                        .font(.footnote.weight(.semibold))
                    Text(source)
                        .font(.footnote)
                }
                .foregroundStyle(Color.captionInk)
                .fixedSize(horizontal: false, vertical: true)
            }
            .textCase(nil)
            .accessibilityElement(children: .combine)
        }
    }
}

private struct UsageRowView: View {
    let row: UsageRow

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 12) {
                Text(row.label)
                Spacer(minLength: 0)
                value.lineLimit(1)
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(row.label)
                value.fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .listRowDensity()
        .accessibilityElement(children: .combine)
    }

    private var value: some View {
        Text(row.sentence)
            .monospacedDigit()
            .foregroundStyle(row.level?.ink ?? .primary)
    }
}
