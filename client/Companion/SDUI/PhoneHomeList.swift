import SwiftUI

import ClubmateProtocol
import CompanionKit

struct PhoneHomeList: View {
    let node: SDUINode
    let items: [SDUIPhoneItem]
    let context: SDUIContext
    let connection: ComputerConnection
    @Environment(AppNavigation.self) private var navigation
    @State private var query = ""

    private struct Group: Identifiable {
        let head: SDUIPhoneItem?
        var rows: [SDUIPhoneItem] = []

        var id: String { head?.id ?? "" }
    }

    private var groups: [Group] {
        guard query.trimmingCharacters(in: .whitespaces).isEmpty else {
            let known = Dictionary(items.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
            let found = node.items().filter { !$0.section && SDUIListFilter.matches($0, query) }
            return found.isEmpty ? [] : [Group(head: nil, rows: found.map { known[$0.id] ?? SDUIPhoneItem($0) })]
        }
        var groups = [Group(head: nil)]
        for item in items {
            if item.section {
                groups.append(Group(head: item))
            } else {
                groups[groups.count - 1].rows.append(item)
            }
        }
        return groups.filter { !$0.rows.isEmpty }
    }

    var body: some View {
        let picked = navigation.layout == .compact ? nil : page
        List {
            TabListRows {
                OfflineRow(connection: connection)
                ForEach(groups) { group in
                    Section {
                        ForEach(group.rows) { row in
                            Button { context.run { await $0.select(node, row.id) } } label: { label(row) }
                                .buttonStyle(.plain)
                                .accessibilityIdentifier("factory.row." + row.id)
                                .listRowInsets(.vertical, row.since == nil ? 4 : 12)
                                .columnRow(selected: row.id == picked)
                        }
                    } header: {
                        if let head = group.head, !head.label.isEmpty {
                            CountHeader(title: head.label, count: head.detail)
                        }
                    }
                }
            }
        }
        .columnList()
        .tabSearch(.factory, text: $query, prompt: node.listFilter()?.placeholder ?? "Search")
    }

    private var page: String? {
        guard case .section(FactoryPluginInfo.id, let item) = navigation.path(.factory).first?.destination else { return nil }
        return item
    }

    @ViewBuilder
    private func label(_ row: SDUIPhoneItem) -> some View {
        if let since = row.since {
            NeedLabel(symbol: row.icon ?? "exclamationmark.circle", first: Text(row.label), second: row.detail ?? "", at: since, deadline: row.deadline.map { NeedLabel.words($0.at, by: $0.by) })
        } else {
            HStack(spacing: 12) {
                RowIcon(systemImage: row.icon ?? "circle")
                    .accessibilityHidden(true)
                Text(row.label)
                    .foregroundStyle(row.faint ? Color.captionInk : Color.text)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if let detail = row.detail {
                    Text(detail)
                        .font(.subheadline)
                        .monospacedDigit()
                        .foregroundStyle(Color.captionInk)
                }
                RowChevron()
            }
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
    }
}

struct CountHeader: View {
    let title: String
    let count: String?

    var body: some View {
        HStack {
            Text(title)
            Spacer()
            if let count { Text(count).monospacedDigit() }
        }
    }
}
