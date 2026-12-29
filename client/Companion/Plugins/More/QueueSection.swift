import SwiftUI

import ClubmateClient
import CompanionKit

struct QueueSection: View {
    let now: Date
    @Environment(ClientHost.self) private var host

    var body: some View {
        let entries = entries
        if !entries.isEmpty {
            Section(OutboxWords.title) {
                ForEach(entries) { entry in
                    QueueEntryRow(entry: entry, reports: true)
                        .columnRow()
                }
            }
            .selectionDisabled()
        }
    }

    /// An entry that goes out as usual shows only when it stays for more than a second.
    private var entries: [ClubmateClient.QueuedAction] {
        (host.outbox?.actions ?? []).filter { entry in
            now.timeIntervalSince(entry.at) > 1 || !OutboxWords.onTheWay([entry], online: host.computers[entry.computer]?.status.state == .online)
        }.sorted { $0.at < $1.at }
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
