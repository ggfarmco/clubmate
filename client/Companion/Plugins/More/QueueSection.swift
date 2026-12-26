import SwiftUI

import ClubmateClient
import CompanionKit

struct QueueSection: View {
    let now: Date
    @Environment(CompanionModel.self) private var model
    @Environment(ClientHost.self) private var host
    @Environment(AppNavigation.self) private var navigation
    @Binding var failure: String?

    var body: some View {
        let queue = model.queue
        let entries = entries
        if !queue.items.isEmpty || !entries.isEmpty {
            Section(OutboxWords.title) {
                ForEach(entries) { entry in
                    QueueEntryRow(entry: entry, reports: true)
                        .columnRow()
                }
                ForEach(queue.items) { item in
                    QueuedLine(item: item, queuedLine: model.connection(item.computer)?.queuedLine ?? OutboxWords.title, sendAgain: sendAgain(item), report: report(item)) {
                        attempt($failure) { try queue.cancel(item) }
                    }
                    .columnRow()
                }
            }
            .selectionDisabled()
        }
        ForEach(queue.notes) { note in
            Section {
                QueueNoteRow(note: note) { queue.dismiss(note) }
                    .listRowInsets(EdgeInsets())
                    .columnRow()
            }
        }
    }

    /// An entry that goes out as usual shows only when it stays for more than a second.
    private var entries: [ClubmateClient.QueuedAction] {
        (host.outbox?.actions ?? []).filter { entry in
            now.timeIntervalSince(entry.at) > 1 || !OutboxWords.onTheWay([entry], online: host.computers[entry.computer]?.status.state == .online)
        }.sorted { $0.at < $1.at }
    }

    private func report(_ item: CompanionKit.QueuedAction) -> (() -> Void)? {
        guard item.kind != .report, item.failure != nil || item.mayHaveRun else { return nil }
        let name = model.connection(item.computer)?.computer.name ?? "the Mac"
        return { navigation.reportSheet = ReportSheet(computer: item.computer, about: item.line(queued: item.title) + " · " + item.detail(on: name)) }
    }

    private func sendAgain(_ item: CompanionKit.QueuedAction) -> (() -> Void)? {
        guard item.canResend else { return nil }
        if item.kind == .report {
            return { attempt($failure) { try model.resendReport(item) } }
        }
        guard let store = model.backlog(computer: item.computer, workspace: item.workspace) else { return nil }
        return { attempt($failure) { try await store.sendAgain(item) } }
    }
}

struct BeforeUpdateRow: View {
    @Environment(ClientHost.self) private var host
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        if let entries = host.before?.entries, !entries.isEmpty {
            Section {
                Button { navigation.showsBeforeUpdate = true } label: {
                    HStack(spacing: 12) {
                        RowIcon(systemImage: "clock.arrow.circlepath")
                        Text(LegacyWords.title(entries))
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Text(entries.count, format: .number)
                            .foregroundStyle(Color.captionInk)
                        RowChevron()
                    }
                    .frame(minHeight: 44)
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("more.beforeUpdate")
                .columnRow()
            }
        }
    }
}
