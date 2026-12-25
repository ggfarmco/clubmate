import SwiftUI

import CompanionKit

struct InboxPlugin: CompanionPluginUI {
    let id = InboxPluginInfo.id
    let title = "Inbox"
    let systemImage = "tray"
    let requiredCommands: [String] = []

    @MainActor
    func makeRoot(context: PluginContext) -> AnyView {
        AnyView(InboxListView(context: context))
    }

    @MainActor
    func makeEmptyDetail(context: PluginContext) -> AnyView {
        AnyView(ContentUnavailableView("Nothing Open", systemImage: "tray", description: Text("Pick a row of the Inbox.")))
    }

    @MainActor
    func makeDestination(_ destination: Destination, context: PluginContext) -> AnyView? {
        switch destination {
        case .inbox:
            return makeRoot(context: context)
        case .section(InboxPluginInfo.id, let selection?):
            guard let item = context.model.inbox.items.first(where: { $0.id == selection }) else { return makeEmptyDetail(context: context) }
            return AnyView(InboxDetailView(item: item, workspace: context.connection.workspaces.first { $0.id == item.workspace }?.name))
        default:
            return nil
        }
    }

    static func isEntry(_ destination: Destination) -> Bool {
        if case .section(InboxPluginInfo.id, _) = destination { return true }
        return false
    }

    static func entry(_ item: InboxItem) -> Destination {
        .section(id: InboxPluginInfo.id, item: item.id)
    }

    @MainActor
    func badge(context: PluginContext) -> Int {
        context.model.inboxSplit().count
    }
}

struct InboxListView: View {
    let context: PluginContext

    @State private var unfolded: Set<String> = []

    var body: some View {
        let model = context.model
        let all = model.needsYou()
        let needs = all.filter { !$0.offline }
        let away = model.awayPages()
        let trail = context.navigation.trail
        let rows = needs.isEmpty ? [] : trail.rows(needs)
        let split = model.inboxSplit(answered: trail.gone)
        let days = InboxDay.list(split.past, now: Date())
        let stores = Set(model.inbox.items.map { WorkspaceKey(computer: $0.computerID, workspace: $0.workspace) })
        List {
            if !rows.isEmpty || !split.asks.isEmpty {
                Section {
                    ForEach(rows) { row in
                        NeedsYouRow(item: row.item, current: context.navigation.workspaceKey, word: row.word) { open(row.item) }
                            .columnRow(selected: picked(row.item.destination, in: row.item.place))
                    }
                    noteRows(split.asks, tone: .waiting)
                } header: {
                    CountHeader(title: "Needs you", count: String(needs.count + split.asks.count))
                }
            } else if let last = trail.last {
                Section {
                    NothingElse(last: last)
                        .bareRow()
                        .listRowSeparator(.hidden)
                        .listRowInsets(EdgeInsets(top: 8, leading: 16, bottom: 0, trailing: 16))
                }
            }
            ForEach(offline(all)) { mac in
                Section {
                    ForEach(mac.items) { item in
                        NeedsYouRow(item: item, current: context.navigation.workspaceKey) { open(item) }
                            .columnRow(selected: picked(item.destination, in: item.place))
                    }
                } header: {
                    HStack(spacing: 8) {
                        Circle()
                            .fill(mac.computer.tag.color)
                            .frame(width: 9, height: 9)
                        Text("\(mac.computer.name) is offline")
                    }
                } footer: {
                    Text("Answer when it's back.")
                }
            }
            if !split.stuck.isEmpty {
                Section {
                    noteRows(split.stuck, tone: .stuck)
                } header: {
                    HStack(spacing: 6) {
                        Text("Stuck")
                        Text(String(split.stuck.count)).monospacedDigit()
                        Spacer()
                        Button("Mark read") { model.inbox.markStuckRead() }
                            .font(.subheadline)
                            .accessibilityIdentifier("inbox.stuck.read")
                    }
                }
            }
            if !away.isEmpty {
                Section("While you were away") {
                    ForEach(away) { item in
                        AwayRow(item: item) { context.navigation.pushFromInbox(PhoneSections.away, in: item.key) }
                    }
                }
            }
            ForEach(days) { day in
                Section(day.title) {
                    fold(day.finished, symbol: "checkmark")
                    fold(day.closed, symbol: "questionmark.bubble")
                    lineRows(day.rest, tone: .past)
                }
            }
        }
        .columnList()
        .overlay {
            if all.isEmpty && model.inbox.items.isEmpty && away.isEmpty && trail.last == nil {
                ContentUnavailableView("Nothing Needs You", systemImage: "tray", description: Text("Questions, permission requests and finished runs from your Macs land here while the app is open."))
            }
        }
        .task(id: stores) {
            for key in stores {
                guard let store = model.agents(computer: key.computer, workspace: key.workspace, settled: false), !store.fetched else { continue }
                await store.refresh()
            }
        }
        .navigationTitle("Inbox")
        .navigationBarTitleDisplayMode(.inline)
        .navigationSubtitle(model.computers.count > 1 ? "All Macs" : "")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Menu("More", systemImage: "ellipsis") {
                    Button("Clear", systemImage: "trash", role: .destructive) {
                        model.inbox.clear()
                        context.navigation.setPath(context.navigation.path.filter { !InboxPlugin.isEntry($0.destination) }, tab: context.navigation.tab)
                    }
                }
                .disabled(model.inbox.items.isEmpty)
            }
        }
    }

    @ViewBuilder
    private func fold(_ fold: InboxDay.Fold, symbol: String) -> some View {
        if fold.count > 0 {
            let shown = unfolded.contains(fold.id)
            Button {
                withAnimation { _ = unfolded.formSymmetricDifference([fold.id]) }
            } label: {
                HStack(spacing: 12) {
                    RowIcon(systemImage: symbol)
                        .accessibilityHidden(true)
                    Text(fold.title)
                        .font(.body)
                        .foregroundStyle(Color.text)
                    Spacer(minLength: 8)
                    Image(systemName: shown ? "chevron.down" : "chevron.right")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(Color.captionInk)
                        .accessibilityHidden(true)
                }
                .frame(minHeight: 44)
                .contentShape(.rect)
                .listRowDensity()
            }
            .buttonStyle(.plain)
            .accessibilityValue(shown ? "Expanded" : "Collapsed")
            .accessibilityIdentifier("inbox.fold." + fold.kind.rawValue)
            if shown { lineRows(fold.lines, tone: .folded) }
        }
    }

    private func noteRows(_ notes: [InboxNote], tone: InboxRow.Tone) -> some View {
        ForEach(notes) { note in noteRow(note, point: note.point, times: 1, tone: tone) }
    }

    private func lineRows(_ lines: [InboxDay.Line], tone: InboxRow.Tone) -> some View {
        ForEach(lines) { line in noteRow(line.note, point: line.point, times: line.times, tone: tone) }
    }

    @ViewBuilder
    private func noteRow(_ note: InboxNote, point: String, times: Int, tone: InboxRow.Tone) -> some View {
        if let item = context.model.inbox.items.first(where: { $0.id == note.id }) {
            Button {
                open(item)
            } label: {
                InboxRow(note: note, point: point, times: times, tone: tone, place: place(item) == context.navigation.workspaceKey ? "" : words(item))
            }
            .buttonStyle(.plain)
            .columnRow(selected: picked(destination(item), in: place(item)))
            .swipeActions(edge: .leading) {
                if tone == .stuck {
                    Button("Mark as Read", systemImage: "envelope.open") { context.model.inbox.markRead(item) }
                        .tint(Color.accent)
                }
            }
        }
    }

    private struct OfflineMac: Identifiable {
        let computer: Computer
        let items: [NeedsYouItem]

        var id: String { computer.id }
    }

    private func offline(_ items: [NeedsYouItem]) -> [OfflineMac] {
        context.model.computers.compactMap { computer in
            let own = items.filter { $0.offline && $0.computer == computer.id }
            return own.isEmpty ? nil : OfflineMac(computer: computer, items: own)
        }
    }

    private func picked(_ destination: Destination, in place: WorkspaceKey) -> Bool {
        let navigation = context.navigation
        guard navigation.deck(navigation.listTab) != nil, let first = navigation.detail(navigation.listTab).first else { return false }
        return first.destination == destination && first.workspace ?? navigation.workspaceKey == place
    }

    private func place(_ item: InboxItem) -> WorkspaceKey {
        WorkspaceKey(computer: item.computerID, workspace: item.workspace)
    }

    private func destination(_ item: InboxItem) -> Destination {
        item.destination ?? InboxPlugin.entry(item)
    }

    private func words(_ item: InboxItem) -> String {
        context.model.connection(item.computerID)?.workspaces.first { $0.id == item.workspace }?.name ?? ""
    }

    private func open(_ item: NeedsYouItem) {
        context.model.read(item)
        context.navigation.pushFromInbox(item.destination, in: item.place)
    }

    private func open(_ item: InboxItem) {
        context.model.inbox.markRead(item)
        context.navigation.pushFromInbox(destination(item), in: place(item))
    }
}

private struct NothingElse: View {
    let last: String

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Nothing else needs you")
                .font(.title3.weight(.semibold))
                .foregroundStyle(Color.text)
            HStack(spacing: 8) {
                Image(systemName: "checkmark")
                    .foregroundStyle(Color.successInk)
                    .accessibilityHidden(true)
                Text(last)
                    .foregroundStyle(Color.captionInk)
            }
            .font(.footnote)
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("inbox.last")
    }
}

struct InboxRow: View {
    enum Tone {
        case waiting
        case stuck
        case past
        case folded
    }

    let note: InboxNote
    let point: String
    let times: Int
    let tone: Tone
    let place: String

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            if tone == .folded {
                Color.clear.frame(width: 28, height: 1)
            } else {
                InboxGlyph(kind: note.kind, tone: tone)
            }
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(note.name)
                        .font(.body.weight(tone == .waiting ? .semibold : .regular))
                        .foregroundStyle(Color.text)
                        .lineLimit(1)
                    if times > 1 {
                        Text("×\(times)")
                            .font(.footnote.monospacedDigit())
                            .foregroundStyle(Color.captionInk)
                            .fixedSize()
                    }
                    Spacer(minLength: 8)
                    TimelineView(.periodic(from: .now, by: 30)) { timeline in
                        Text(InboxDay.age(note.date, now: timeline.date))
                            .font(.footnote.monospacedDigit())
                            .foregroundStyle(Color.captionInk)
                            .fixedSize()
                    }
                }
                let words = [point, place].filter { !$0.isEmpty }.joined(separator: " · ")
                if !words.isEmpty {
                    Text(words)
                        .font(.subheadline)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(tone == .waiting || tone == .stuck ? 2 : 1)
                }
            }
        }
        .frame(minHeight: tone == .folded ? 32 : 44)
        .contentShape(.rect)
        .listRowDensity(tone == .folded ? 6 : 11)
    }
}

struct AwayRow: View {
    let item: AwayItem
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 12) {
                Image(systemName: "sun.horizon")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(item.away.broken ? Color.dangerInk : Color.captionInk)
                    .frame(width: 28, height: 28)
                    .background(item.away.broken ? Color.danger.opacity(0.18) : .surface2, in: .circle)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(item.workspace.name)
                        .font(.body)
                        .lineLimit(1)
                    item.mac.lead(item.away.words)
                        .font(.subheadline)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                RowChevron()
            }
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .listRowDensity()
        .opacity(item.offline ? 0.5 : 1)
        .accessibilityIdentifier("inbox.away.\(item.workspace.id)")
    }
}

struct InboxGlyph: View {
    let kind: NotificationKind
    let tone: InboxRow.Tone

    var body: some View {
        RowIcon(systemImage: symbol, tint: ink, fill: fill)
            .accessibilityHidden(true)
    }

    private var symbol: String {
        switch kind {
        case .needsInput, .question: "questionmark.bubble"
        case .permission: "hand.raised"
        case .stuck: "exclamationmark.triangle"
        case .done: "checkmark"
        case .info: "info"
        }
    }

    private var ink: Color? {
        switch tone {
        case .waiting: .onWarning
        case .stuck: .dangerInk
        case .past, .folded: nil
        }
    }

    private var fill: Color? {
        switch tone {
        case .waiting: .warning
        case .stuck: .danger.opacity(0.18)
        case .past, .folded: nil
        }
    }
}

struct InboxDetailView: View {
    let item: InboxItem
    let workspace: String?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                Label(item.kind.label, systemImage: item.kind.symbol)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Color.captionInk)
                Text(item.displayTitle)
                    .font(.title2.bold())
                Text(item.message)
                    .textSelection(.enabled)
                Text([workspace, item.date.formatted(date: .abbreviated, time: .shortened)].compactMap { $0 }.joined(separator: " · "))
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            .padding()
            .frame(maxWidth: 720, alignment: .leading)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .navigationTitle("Notification")
        .navigationBarTitleDisplayMode(.inline)
    }
}
