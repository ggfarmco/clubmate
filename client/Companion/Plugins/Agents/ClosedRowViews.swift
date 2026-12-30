import SwiftUI

import ClubmateProtocol
import ClubmateClient
import CompanionKit

struct PhoneAgentList: View {
    let node: SDUINode
    let context: SDUIContext
    let connection: ComputerConnection
    let usage: PluginContext?
    let refresh: @Sendable () async -> Void
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.objectQueue) private var queue
    @AppStorage private var saved: Data?
    @State private var histories: [String: ScreenModel] = [:]
    @State private var query = ""
    private struct Folds: Codable, Equatable {
        var expanded: Set<String>
        var limits: [String: Int]
    }

    init(node: SDUINode, context: SDUIContext, connection: ComputerConnection, workspace: String, usage: PluginContext?,
         refresh: @escaping @Sendable () async -> Void) {
        self.node = node
        self.context = context
        self.connection = connection
        self.usage = usage
        self.refresh = refresh
        _saved = AppStorage("agents.folds.\(connection.computer.id).\(workspace)")
    }
    @State private var expanded: Set<String> = ["needsYou", "mine", "runs"]
    @State private var limits: [String: Int] = [:]
    @State private var choice: MenuChoice?
    @Environment(\.embeds) private var embeds
    @State private var current: PhoneSessions?
    @State private var pending: PhoneSessions?
    @State private var scrolling = false
    @State private var held: String?
    @Environment(\.tabShown) private var visible

    var body: some View {
        let data = current ?? PhoneSessions(node)
        List {
            TabListRows {
                if let usage { ListHeader(context: usage) }
                OfflineRow(connection: connection)
                if !queue.isEmpty {
                    Section(OutboxWords.title) {
                        ForEach(queue) { QueueEntryRow(entry: $0).columnRow() }
                    }
                }
                if query.isEmpty {
                    if data.sections.isEmpty {
                        ContentUnavailableView("No Sessions", systemImage: "sparkles")
                    }
                    if let away = data.items["away"] { row(away, data) }
                    ForEach(data.sections) { section in
                        switch section {
                        case .openItems(let entry):
                            Section { link(entry) }
                        case .sessions(let group):
                            sessionGroup(group, data)
                        }
                    }
                    Section {
                        ForEach(data.dock) { entry in
                            link(entry)
                        }
                    }
                } else {
                    history("search") { full in
                        let found = full.items.values.filter {
                            PhoneSessions.destination($0.target) != nil && SDUIListFilter.matches($0.item, query)
                        }.sorted { $0.id < $1.id }
                        if found.isEmpty { ContentUnavailableView.search(text: query) }
                        ForEach(found) { row($0, full) }
                    }
                }
            }
        }
        .columnList()
        .tabSearch(.agents, text: $query, prompt: "Search sessions")
        .refreshable(action: refresh)
        .onAppear {
            if let saved, let folds = try? JSONDecoder().decode(Folds.self, from: saved) {
                expanded = folds.expanded
                limits = folds.limits
            }
            syncHistory(requests(data))
        }
        .onChange(of: requests(data)) { _, keys in syncHistory(keys) }
        .onDisappear { syncHistory([]) }
        .onChange(of: Folds(expanded: expanded, limits: limits)) { _, folds in
            saved = try? JSONEncoder().encode(folds)
        }
        .onScrollPhaseChange { _, phase in scrolling = phase.isScrolling }
        .onChange(of: node, initial: true) { _, value in
            let latest = PhoneSessions(value)
            if let current, visible, scrolling || pending != nil, current.order != latest.order {
                let added = Set(latest.order).subtracting(current.order).count
                held = added > 0 ? "\(added) new" : "List changed"
                pending = latest
            } else {
                current = latest
                pending = nil
                held = nil
            }
        }
        .onChange(of: visible) { _, shown in if !shown { land() } }
        .overlay(alignment: .top) {
            if let held { HoldPill(text: held, land: land).padding(.horizontal, 12).glassEffect() }
        }
        .menuConfirm($choice, node: node, context: context)
    }

    private func sessionGroup(_ group: PhoneSessions.Group, _ data: PhoneSessions) -> some View {
        Section {
            if expanded.contains(group.key) {
                if group.key == "older" {
                    history(group.key) { page in
                        if let older = page.groups.first(where: { $0.key == group.key }) {
                            roots(older, page)
                        }
                    }
                } else {
                    roots(group, data)
                }
                ForEach(group.sources ?? []) { source in
                    sourceRows(source)
                }
            }
        } header: {
            fold(group.key, group.label, group.words ?? String(group.count))
        }
    }

    private func link(_ entry: AgentDockRow) -> some View {
        Button { open(entry.id) } label: {
            HStack {
                RowIcon(systemImage: entry.icon)
                Text(entry.label)
                Spacer()
                Text(entry.phoneDetail).foregroundStyle(Color.captionInk)
                RowChevron()
            }
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
    }

    private func land() {
        if let pending { current = pending }
        pending = nil
        held = nil
    }

    private func fold(_ key: String, _ label: String, _ words: String) -> some View {
        Button { expanded.formSymmetricDifference([key]) } label: {
            HStack {
                Image(systemName: expanded.contains(key) ? "chevron.down" : "chevron.right")
                Text(label)
                Spacer()
                Text(words).monospacedDigit().foregroundStyle(key == "needsYou" ? Color.warningInk : Color.accent)
            }
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder private func more(_ key: String, _ count: Int, _ limit: Int) -> some View {
        if count > limit {
            let next = min(10, count - limit)
            Button("Show \(next) more") { limits[key] = limit + next }
        }
    }

    @ViewBuilder private func sourceRows(_ source: PhoneSessions.Source) -> some View {
        fold(source.id, source.label, source.words + " · " + source.time)
        if expanded.contains(source.id) {
            history(source.id) { page in
                let runs = page.groups.lazy.compactMap { $0.sources?.first { $0.id == source.id } }.first?.runs ?? []
                let limit = limits[source.id, default: 10]
                ForEach(runs.prefix(limit)) { run in
                    if let item = page.items[run.id] {
                        row(item, page, detail: run.time, failed: run.failed == true, report: true)
                    } else {
                        Button(run.time) { open(run.id) }
                    }
                }
                more(source.id, runs.count, limit)
            }
        }
    }

    @ViewBuilder private func roots(_ group: PhoneSessions.Group, _ data: PhoneSessions) -> some View {
        let roots = data.roots(group)
        let limit = ["closed", "older", "service"].contains(group.key) ? limits[group.key, default: 10] : roots.count
        ForEach(roots.prefix(limit)) { row($0, data) }
        more(group.key, roots.count, limit)
    }

    private func requests(_ data: PhoneSessions) -> Set<String> {
        if !query.isEmpty { return ["search"] }
        var keys = Set<String>()
        for group in data.groups where expanded.contains(group.key) {
            if group.key == "older" { keys.insert(group.key) }
            for source in group.sources ?? [] where expanded.contains(source.id) {
                keys.insert(source.id)
            }
        }
        return keys
    }

    // The list owns subscriptions. SwiftUI can recycle individual rows while a fold stays open.
    private func syncHistory(_ keys: Set<String>) {
        guard let screens = embeds?.screens else { return }
        for key in Set(histories.keys).subtracting(keys) {
            if let model = histories.removeValue(forKey: key) { screens.client.close(model.ref) }
        }
        for key in keys where histories[key] == nil {
            let ref = ScreenRef(workspace: screens.ref, route: CompanionKit.ScreenRoute.agentsList,
                                params: key == "search" ? [:] : ["history": key])
            histories[key] = screens.client.open(ref)
        }
    }

    @ViewBuilder private func history<Content: View>(_ key: String, @ViewBuilder content: (PhoneSessions) -> Content) -> some View {
        if let model = histories[key], let tree = model.tree?.node("sessions") {
            content(PhoneSessions(tree))
        } else if let model = histories[key], model.status != .loading || model.refusal != nil || connection.state != .online {
            Button("Retry") { embeds?.screens.client.retry(model.ref) }
        } else {
            ProgressView()
        }
    }

    private func row(_ item: SDUITreeItem, _ data: PhoneSessions, detail: String? = nil, failed: Bool = false, report: Bool = false) -> some View {
        let key = item.target
        let waiting = data.waiting.contains(item.id)
        let children = item.children.filter { !$0.id.hasPrefix("wt:mac:past:") }
        let child = !children.isEmpty
        let menu = data.menus[item.id] ?? item.item.menu
        return Group {
            HStack(spacing: 8) {
                if child {
                    Button { expanded.formSymmetricDifference([item.id]) } label: {
                        Image(systemName: expanded.contains(item.id) ? "chevron.down" : "chevron.right")
                            .frame(width: 32, height: 44)
                    }
                    .buttonStyle(.plain)
                }
                Button {
                    if PhoneSessions.destination(key) != nil { open(key) }
                    else if child { expanded.formSymmetricDifference([item.id]) }
                } label: {
                    HStack(spacing: 12) {
                        if waiting, item.item.icon == nil {
                            SessionGlyphView(glyph: item.touchIcon == "hand.raised" ? .permission : .question)
                        } else if item.item.icon == nil, let icon = item.touchIcon, let glyph = SessionGlyph(statusIcon: icon, needsYou: false) {
                            SessionGlyphView(glyph: glyph)
                        }
                        VStack(alignment: .leading, spacing: 2) {
                            ItemLabel(item: item.item, detailTone: item.detailTone, muted: item.muted, faint: item.faint)
                            if let line = detail ?? item.second {
                                Text(line).font(.subheadline).foregroundStyle(failed ? Color.dangerInk : waiting ? Color.warningInk : Color.captionInk)
                            }
                        }
                    }
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
            }
            .itemMenu(menu) { context.choose($0, item: key, in: node, confirm: &choice) }
            .columnRow(selected: navigation.layout != .compact && navigation.path(.agents).first?.destination == PhoneSessions.destination(key) && PhoneSessions.destination(key) != nil)
            .accessibilityIdentifier("agents.row." + item.id)
            if let source = node.props["continues"]?[key], let id = source["id"]?.stringValue {
                Button("Report · " + (source["title"]?.stringValue ?? id)) { open(id) }
            }
            if let next = node.props["continuedIn"]?[key]?.stringValue {
                Button("Continued in…") { open(next) }
                if let embeds {
                    ReportDraftLink(embeds: embeds, source: key)
                }
            }
            if report, key.hasPrefix("agt_"), node.props["continuedIn"]?[key] == nil, let embeds {
                Button("New Session from Report") {
                    embeds.present(ScreenRef(workspace: embeds.screens.ref, route: CompanionKit.ScreenRoute.newSession, params: ["from": key]))
                }
                .disabled(!connection.canWrite)
            }
            if child && expanded.contains(item.id) {
                ForEach(children) { child in
                    AnyView(row(child, data, report: report)).padding(.leading, 16)
                }
            }
        }
    }

    private func open(_ id: String) {
        guard let destination = PhoneSessions.destination(id) else { return }
        if destination.tab == .factory {
            navigation.push(destination, from: navigation.origin())
            return
        }
        navigation.setPath([StackEntry(destination)], tab: .agents)
    }
}

private struct ReportDraftLink: View {
    let embeds: ScreenEmbeds
    let source: String
    @Environment(ClientHost.self) private var host
    @State private var saved = false

    private struct DraftCheck: Equatable {
        let ref: ScreenRef
        let pending: Bool
    }

    var body: some View {
        let ref = ScreenRef(workspace: embeds.screens.ref, route: CompanionKit.ScreenRoute.newSession, params: ["from": source])
        // The list can receive the continuation before the outbox restores the unsent draft.
        let pending = host.outbox?.entries(in: ref.workspace).contains {
            $0.act.route == ref.route && $0.act.params == ref.params
        } == true
        Group {
            if saved { Button("Report draft") { embeds.present(ref) } }
            else { Color.clear.frame(height: 0) }
        }
        .task(id: DraftCheck(ref: ref, pending: pending)) {
            let present = await embeds.screens.hasDraft(ref)
            if !Task.isCancelled { saved = present }
        }
    }
}
