import SwiftUI

import ClubmateProtocol
import ClubmateClient
import CompanionKit

struct PhoneAgentList: View {
    let node: SDUINode
    let seat: ScreenSeat
    let context: SDUIContext
    let connection: ComputerConnection
    let usage: PluginContext?
    let refresh: @Sendable () async -> Void
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.objectQueue) private var queue
    @AppStorage private var saved: Data?
    @State private var asked: Set<String> = []
    @State private var query = ""
    private struct Folds: Codable, Equatable {
        var expanded: Set<String>
        var limits: [String: Int]
    }

    init(node: SDUINode, seat: ScreenSeat, context: SDUIContext, connection: ComputerConnection, workspace: String, usage: PluginContext?,
         refresh: @escaping @Sendable () async -> Void) {
        self.node = node
        self.seat = seat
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
                    let answer = seat.search.query == query ? seat.search.results : nil
                    let found = answer == nil ? loaded(data) : seat.search.resultsTree()?.treeItems() ?? []
                    if found.isEmpty {
                        if answer == nil, connection.state == .online { ProgressView() } else { ContentUnavailableView.search(text: query) }
                    }
                    ForEach(found) { row($0, data) }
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
            syncParts(wishes(data))
        }
        .onChange(of: wishes(data)) { _, wishes in syncParts(wishes) }
        .onDisappear { syncParts([]) }
        .task(id: query) {
            if !query.isEmpty { try? await Task.sleep(for: .milliseconds(250)) }
            if !Task.isCancelled { seat.find(query) }
        }
        .onChange(of: Folds(expanded: expanded, limits: limits)) { _, folds in
            saved = try? JSONEncoder().encode(folds)
        }
        .onScrollPhaseChange { _, phase in scrolling = phase.isScrolling }
        .onChange(of: node, initial: true) { _, value in
            let latest = PhoneSessions(value)
            if let current, visible, scrolling || pending != nil, !latest.continues(current), current.loading.isSubset(of: latest.loading) {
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
                let rows = data.roots(group), sources = group.sources ?? []
                let limit = PhoneSessions.page(group.key, limits).limit
                ForEach(rows.prefix(limit)) { row($0, data) }
                ForEach(sources.prefix(limit)) { sourceRows($0, data) }
                more(group.key, group.part, group.state, of: group.key == "cards" ? rows.count : group.count, loaded: rows.count + sources.count)
            }
        } header: {
            fold(group.key, group.label, group.words ?? String(group.count))
        }
    }

    private func wishes(_ data: PhoneSessions) -> [PartWish] {
        data.wishes(expanded: expanded, limits: limits, open: asked)
    }

    private func loaded(_ data: PhoneSessions) -> [SDUITreeItem] {
        data.items.values.filter { PhoneSessions.destination($0.target) != nil && SDUIListFilter.matches($0.item, query) }.sorted { $0.id < $1.id }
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

    /// Takes the changes that waited. A press on a fold or on Show more does it too: the rows that it asks for come with them.
    private func land() {
        if let pending { current = pending }
        pending = nil
        held = nil
    }

    private func toggle(_ key: String) {
        land()
        expanded.formSymmetricDifference([key])
    }

    private func fold(_ key: String, _ label: String, _ words: String) -> some View {
        Button { toggle(key) } label: {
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

    @ViewBuilder private func more(_ key: String, _ part: String?, _ state: String?, of count: Int, loaded: Int) -> some View {
        let (limit, step) = PhoneSessions.page(key, limits)
        let shown = min(limit, loaded), left = count - shown
        if state == "loading", shown == loaded {
            ProgressView()
        } else if let part, state == "missing" {
            Button("Not loaded. Try again") { grow(part) }
        } else if left > 0 {
            if shown == loaded, PhoneSessions.asked(limit) == SDUITreeMore.most {
                Text(SDUITreeMore.searchLabel(left: left)).foregroundStyle(Color.captionInk)
            } else {
                let next = min(step, left)
                Button("Show \(next) more") {
                    land()
                    // A long part can come with fewer rows than it was asked for.
                    limits[key] = (loaded >= shown + next ? shown : PhoneSessions.asked(limit)) + next
                }
            }
        }
    }

    @ViewBuilder private func sourceRows(_ source: PhoneSessions.Source, _ data: PhoneSessions) -> some View {
        fold(source.id, source.label, source.words + " · " + source.time)
        if expanded.contains(source.id) {
            let runs = source.runs ?? []
            ForEach(runs.prefix(PhoneSessions.page(source.key, limits).limit)) { run in
                if let item = data.items[run.id] {
                    row(item, data, detail: run.time, failed: run.failed == true, report: true)
                } else {
                    Button(run.time) { open(run.id) }
                }
            }
            more(source.key, source.part, source.state, of: source.count ?? runs.count, loaded: runs.count)
        }
    }

    private func syncParts(_ wishes: [PartWish]) {
        guard let model = seat.drawn else { return }
        asked = Set(wishes.map(\.key))
        seat.screens.client.want(wishes, on: model.ref, by: "phone") { expanded.subtract($0) }
    }

    /// The next rows below a row, or one more try for a part that did not load.
    private func grow(_ part: String) {
        land()
        seat.drawn?.send(node: node.id ?? "sessions", action: "select", value: .string(SDUITreeMore.id(part)))
        asked.insert(part)
    }

    @ViewBuilder private func row(_ item: SDUITreeItem, _ data: PhoneSessions, detail: String? = nil, failed: Bool = false, report: Bool = false) -> some View {
        if let part = SDUITreeMore.key(item.id) {
            if item.action {
                Button(item.item.label) { grow(part) }
            } else {
                Text(item.item.label).foregroundStyle(Color.captionInk)
            }
        } else {
            sessionRow(item, data, detail: detail, failed: failed, report: report)
        }
    }

    private func sessionRow(_ item: SDUITreeItem, _ data: PhoneSessions, detail: String?, failed: Bool, report: Bool) -> some View {
        let key = item.target
        let waiting = data.waiting.contains(item.id)
        let children = item.children.filter { !$0.id.hasPrefix("wt:mac:past:") }
        let child = !children.isEmpty || item.children.isEmpty && item.hasChildren
        let menu = data.menus[item.id] ?? item.item.menu
        return Group {
            HStack(spacing: 8) {
                if child {
                    Button { toggle(item.id) } label: {
                        Image(systemName: expanded.contains(item.id) ? "chevron.down" : "chevron.right")
                            .frame(width: 32, height: 44)
                    }
                    .buttonStyle(.plain)
                }
                Button {
                    if PhoneSessions.destination(key) != nil { open(key) }
                    else if child { toggle(item.id) }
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
                Button("Continued in a new session") { open(next) }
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
