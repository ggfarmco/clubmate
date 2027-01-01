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
    @Environment(\.dynamicTypeSize) private var typeSize
    @AppStorage private var saved: Data?
    @State private var asked: Set<String> = []
    @State private var query = ""
    private struct Folds: Codable, Equatable {
        var expanded: Set<String>
        var limits: [String: Int]
        var jumped: String?
        var reached: Set<String>?
    }

    private var folds: Folds { Folds(expanded: expanded, limits: limits, jumped: jumped, reached: reached) }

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
    /// The session that the last jump went to. The list holds the path to it also when its group is long.
    @State private var jumped: String?
    /// The rows on that path that page by page would come later.
    @State private var reached: Set<String> = []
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
                Group {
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
                                if group.cards != nil {
                                    requests(group, data)
                                } else if group.icon == nil {
                                    headedGroup(group, data)
                                }
                            }
                        }
                        Section {
                            ForEach(data.groups(in: nil)) { group in
                                groupRow(group)
                                if expanded.contains(group.key) {
                                    groupRows(group, data, depth: 1)
                                    ForEach(data.groups(in: group.key)) { inner in
                                        groupRow(inner, depth: 1)
                                        if expanded.contains(inner.key) { groupRows(inner, data, depth: 2) }
                                    }
                                }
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
                .dimmed(connection)
            }
        }
        .columnList()
        .tabSearch(.agents, text: $query, prompt: "Search sessions")
        .refreshable(action: refresh)
        .onAppear {
            if let saved, let folds = try? JSONDecoder().decode(Folds.self, from: saved) {
                expanded = folds.expanded
                limits = folds.limits
                jumped = folds.jumped
                reached = folds.reached ?? []
            }
            syncParts(wishes(data))
            unfold()
        }
        .onChange(of: wishes(data)) { _, wishes in syncParts(wishes) }
        .onDisappear {
            syncParts([])
            pick(nil)
        }
        .task(id: query) {
            if !query.isEmpty { try? await Task.sleep(for: .milliseconds(250)) }
            if !Task.isCancelled { seat.find(query) }
        }
        .onChange(of: folds) { keep() }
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
                unfold()
            }
        }
        .onChange(of: visible) { _, shown in if !shown { land() } }
        .onChange(of: navigation.unfolding) { unfold() }
        .overlay(alignment: .top) {
            if let held { HoldPill(text: held, land: land).padding(.horizontal, 12).glassEffect() }
        }
        .menuConfirm($choice, node: node, context: context)
    }

    private func headedGroup(_ group: PhoneSessions.Group, _ data: PhoneSessions) -> some View {
        let unfolded = expanded.contains(group.key)
        return Section {
            if unfolded { groupRows(group, data, depth: 0) }
        } header: {
            header(group)
        }
        .listSectionSpacing(unfolded ? .default : .custom(0))
    }

    /// Needs you: the header stands alone, and each request is its own card with its lines and its children.
    @ViewBuilder private func requests(_ group: PhoneSessions.Group, _ data: PhoneSessions) -> some View {
        Section {} header: { header(group) }
            .listSectionSpacing(0)
        if expanded.contains(group.key) {
            let rows = Array(data.roots(group).prefix(PhoneSessions.page(group.key, limits).limit))
            let whole = rows.count == group.count
            ForEach(rows) { item in
                Section { row(item, data, request: group.request(item.id)) }
                    .requestCard(last: whole && item.id == rows.last?.id)
            }
            if !whole {
                Section { more(group.key, group.part, group.state, of: group.count, loaded: data.roots(group).count, depth: 0) }
            }
        }
    }

    private func header(_ group: PhoneSessions.Group) -> some View {
        let unfolded = expanded.contains(group.key)
        return Button { toggle(group.key) } label: {
            HStack(spacing: 4) {
                let count = Text(words(group)).monospacedDigit()
                let tint = group.key == "needsYou" ? Color.warningInk : ink(group)
                Text("\(group.label) · \(tint.map { count.foregroundStyle($0) } ?? count)")
                Spacer()
                // The header ink would make the arrow fainter than the arrow of a row.
                FoldChevron(expanded: unfolded).foregroundStyle(Color.text)
            }
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .listRowDensity(0)
        .accessibilityValue(unfolded ? "Expanded" : "Collapsed")
        .accessibilityIdentifier("agents.group." + group.key)
    }

    /// A group that is mostly folded: a row like Time and tokens. It opens in place.
    private func groupRow(_ group: PhoneSessions.Group, depth: Int = 0) -> some View {
        let unfolded = expanded.contains(group.key)
        return Button { toggle(group.key) } label: {
            let count = Text(words(group)).monospacedDigit().foregroundStyle(ink(group) ?? Color.captionInk)
            Group {
                if typeSize.isAccessibilitySize {
                    // Side by side, the name and the count would break inside a word.
                    PhoneListRow(title: group.label, line: words(group).isEmpty ? nil : count, depth: depth) {
                        RowIcon(systemImage: group.icon ?? "")
                    } trailing: {
                        FoldChevron(expanded: unfolded)
                    }
                } else {
                    HStack(spacing: 12) {
                        RowIcon(systemImage: group.icon ?? "")
                        Text(group.label).fontWeight(unfolded ? .semibold : .regular)
                        Spacer()
                        count
                        FoldChevron(expanded: unfolded)
                    }
                    .padding(.leading, CGFloat(depth) * PhoneListInset.step)
                }
            }
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .phoneListRow(3, unfolded: unfolded)
        .accessibilityValue(unfolded ? "Expanded" : "Collapsed")
        .accessibilityIdentifier("agents.group." + group.key)
    }

    /// A group with only other groups in it has no count of its own.
    private func words(_ group: PhoneSessions.Group) -> String { group.words ?? (group.count > 0 ? String(group.count) : "") }
    private func ink(_ group: PhoneSessions.Group) -> Color? { group.tone == "danger" ? Color.dangerInk : nil }

    @ViewBuilder private func groupRows(_ group: PhoneSessions.Group, _ data: PhoneSessions, depth: Int) -> some View {
        let rows = data.roots(group), sources = group.sources ?? []
        let limit = PhoneSessions.page(group.key, limits).limit
        ForEach(PhoneSessions.shown(rows, limit, reached)) { row($0, data, depth: depth) }
        ForEach(PhoneSessions.shown(sources, limit, reached)) { sourceRows($0, data, icon: group.icon ?? "clock", depth: depth) }
        more(group.key, group.part, group.state, of: group.key == "cards" ? rows.count : group.count, loaded: rows.count + sources.count, depth: depth)
    }

    private func wishes(_ data: PhoneSessions) -> [PartWish] {
        data.wishes(expanded: expanded, limits: limits, open: asked, reached: reached)
    }

    private func loaded(_ data: PhoneSessions) -> [SDUITreeItem] {
        data.items.values.filter { PhoneSessions.destination($0.target) != nil && SDUIListFilter.matches($0.item, query) }.sorted { $0.id < $1.id }
    }

    private func link(_ entry: AgentDockRow) -> some View {
        Button { open(entry.id) } label: {
            HStack(spacing: 12) {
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
        .phoneListRow(3)
    }

    /// Takes the changes that waited. A press on a fold or on Show more does it too: the rows that it asks for come with them.
    private func land() {
        if let pending { current = pending }
        pending = nil
        held = nil
        unfold()
    }

    /// Opens the group and the rows over a session that the person came to by another way than its row.
    /// A session of a folded group is not in the list yet: the list asks for the path to it.
    private func unfold() {
        if let goal = navigation.unfolding { jumped = goal }
        pick(jumped)
        let data = current ?? PhoneSessions(node)
        navigation.takeUnfold { session in
            guard let path = data.path(to: session) else { return false }
            expanded.formUnion(path.above)
            reached = path.reached
            // A page over the list delays its changes, and the list reads the stored folds when it shows again.
            keep()
            return true
        }
    }

    private func pick(_ session: String?) {
        guard let model = seat.drawn else { return }
        seat.screens.client.pick(session, on: model.ref, by: "phone")
    }

    private func keep() {
        saved = try? JSONEncoder().encode(folds)
    }

    private func toggle(_ key: String) {
        // The rows that waited take their places at once: only the fold moves.
        land()
        Motion.disclose { expanded.formSymmetricDifference([key]) }
    }

    @ViewBuilder private func more(_ key: String, _ part: String?, _ state: String?, of count: Int, loaded: Int, depth: Int) -> some View {
        let (limit, step) = PhoneSessions.page(key, limits)
        let shown = min(limit, loaded), left = count - shown
        if state == "loading", shown == loaded {
            ProgressView().plainRow(depth)
        } else if let part, state == "missing" {
            Button("Not loaded. Try again") { grow(part) }.plainRow(depth)
        } else if left > 0 {
            if shown == loaded, PhoneSessions.asked(limit) == SDUITreeMore.most {
                Text(SDUITreeMore.searchLabel(left: left)).foregroundStyle(Color.captionInk).plainRow(depth)
            } else {
                let next = min(step, left)
                Button("Show \(next) more") {
                    land()
                    // A long part can come with fewer rows than it was asked for.
                    limits[key] = (loaded >= shown + next ? shown : PhoneSessions.asked(limit)) + next
                }
                .plainRow(depth)
            }
        }
    }

    @ViewBuilder private func sourceRows(_ source: PhoneSessions.Source, _ data: PhoneSessions, icon: String, depth: Int) -> some View {
        let unfolded = expanded.contains(source.id)
        Button { toggle(source.id) } label: {
            PhoneListRow(title: source.label, line: Text(source.words + " · " + source.time).foregroundStyle(source.tone == "danger" ? Color.dangerInk : Color.captionInk), depth: depth) {
                RowIcon(systemImage: icon)
            } trailing: {
                FoldChevron(expanded: unfolded).frame(height: 28)
            }
        }
        .buttonStyle(.plain)
        .phoneListRow(unfolded: unfolded)
        .accessibilityValue(unfolded ? "Expanded" : "Collapsed")
        if unfolded {
            let runs = source.runs ?? []
            ForEach(PhoneSessions.shown(runs, PhoneSessions.page(source.key, limits).limit, reached)) { run in
                if let item = data.items[run.id] {
                    row(item, data, depth: depth + 1, detail: run.time, failed: run.failed == true, report: true)
                } else {
                    Button(run.time) { open(run.id) }.plainRow(depth + 1)
                }
            }
            more(source.key, source.part, source.state, of: source.count ?? runs.count, loaded: runs.count, depth: depth + 1)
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

    @ViewBuilder private func row(_ item: SDUITreeItem, _ data: PhoneSessions, depth: Int = 0, detail: String? = nil, failed: Bool = false, report: Bool = false, request: WaitingRow.Card? = nil) -> some View {
        if let part = SDUITreeMore.key(item.id) {
            if item.action {
                Button(item.item.label) { grow(part) }.plainRow(depth)
            } else {
                Text(item.item.label).foregroundStyle(Color.captionInk).plainRow(depth)
            }
        } else {
            sessionRow(item, data, depth: depth, detail: detail, failed: failed, report: report, request: request)
        }
    }

    private func sessionRow(_ item: SDUITreeItem, _ data: PhoneSessions, depth: Int, detail: String?, failed: Bool, report: Bool, request: WaitingRow.Card?) -> some View {
        let key = item.target
        let waiting = data.waiting.contains(item.id)
        let children = item.children.filter { !$0.id.hasPrefix(PhoneSessions.pastRuns) }
        let child = !children.isEmpty || item.children.isEmpty && item.hasChildren
        let unfolded = expanded.contains(item.id)
        let menu = data.menus[item.id] ?? item.item.menu
        return Group {
            HStack(alignment: .top, spacing: 0) {
                Button {
                    if PhoneSessions.destination(key) != nil { open(key) }
                    else if child { toggle(item.id) }
                } label: {
                    if let request {
                        RequestLabel(facts: RequestFacts(request, title: item.item.label, place: item.item.detail, arrow: !child))
                    } else {
                        PhoneListRow(title: item.item.label, spoken: item.spoken, cut: item.item.truncate.mode, muted: item.muted, faint: item.faint,
                                     line: line(item, detail: detail, failed: failed, waiting: waiting), depth: depth) {
                            icon(item, waiting: waiting)
                        } trailing: {
                            if let badge = item.item.badge, !badge.isEmpty { BadgeView(text: badge, tone: nil) }
                            if !child { RowChevron().frame(height: 28) }
                        }
                    }
                }
                .buttonStyle(.plain)
                if child {
                    Button { toggle(item.id) } label: {
                        FoldChevron(expanded: unfolded)
                            .frame(width: 44, height: 44, alignment: .trailing)
                            .contentShape(.rect)
                    }
                    .buttonStyle(.plain)
                    // The target is taller than the line of the title that it stands on.
                    .padding(.vertical, -8)
                    .accessibilityLabel(unfolded ? "Collapse \(item.item.label)" : "Expand \(item.item.label)")
                }
            }
            .itemMenu(menu, namedSwipes: true) { context.choose($0, item: key, in: node, confirm: &choice) }
            .phoneListRow(unfolded: child && unfolded, selected: navigation.layout != .compact && navigation.path(.agents).first?.destination == PhoneSessions.destination(key) && PhoneSessions.destination(key) != nil, edge: item.edge)
            .accessibilityIdentifier("agents.row." + item.id)
            if let source = node.props["continues"]?[key], let id = source["id"]?.stringValue {
                Button("Report · " + (source["title"]?.stringValue ?? id)) { open(id) }.plainRow(depth)
            }
            if let next = node.props["continuedIn"]?[key]?.stringValue {
                ContinuedRows(embeds: embeds, source: key, depth: depth) { open(next) }
            }
            if report, key.hasPrefix("agt_"), node.props["continuedIn"]?[key] == nil, let embeds {
                Button("New Session from Report") {
                    embeds.present(ScreenRef(workspace: embeds.screens.ref, route: CompanionKit.ScreenRoute.newSession, params: ["from": key]))
                }
                .plainRow(depth)
                .disabled(!connection.canWrite)
            }
            if child, unfolded {
                ForEach(children) { child in
                    AnyView(row(child, data, depth: depth + 1, report: report))
                }
            }
        }
    }

    @ViewBuilder private func icon(_ item: SDUITreeItem, waiting: Bool) -> some View {
        if let icon = item.item.icon, !icon.isEmpty {
            RowIcon(systemImage: icon, tint: Color.tone(item.item.tone), fill: Color.toneFill(item.item.tone)?.opacity(0.18))
        } else if waiting {
            SessionGlyphView(glyph: item.touchIcon == "hand.raised" ? .permission : .question)
        } else if let icon = item.touchIcon, let glyph = SessionGlyph(statusIcon: icon, needsYou: false) {
            SessionGlyphView(glyph: glyph)
        }
    }

    private func line(_ item: SDUITreeItem, detail: String?, failed: Bool, waiting: Bool) -> Text? {
        var parts: [Text] = []
        if let word = item.item.detail, !word.isEmpty {
            parts.append(Text(word).foregroundStyle(Color.tone(item.detailTone) ?? Color.captionInk))
        }
        if let caption = item.item.caption, !caption.isEmpty { parts.append(Text(caption).foregroundStyle(Color.captionInk)) }
        if let line = detail ?? item.second {
            parts.append(Text(line).foregroundStyle(failed ? Color.dangerInk : waiting ? Color.warningInk : Color.captionInk))
        }
        guard let first = parts.first else { return nil }
        return parts.dropFirst().reduce(first) { $0 + Text(" · ").foregroundStyle(Color.captionInk) + $1 }
    }

    private func open(_ id: String) {
        guard let destination = PhoneSessions.destination(id) else { return }
        if destination.tab == .factory {
            navigation.push(destination, from: navigation.origin())
            return
        }
        navigation.setPath([StackEntry(destination)], tab: .agents)
        if !query.isEmpty { navigation.asksUnfold(destination) }
    }
}

/// One row of the Agents list: the icon, the title and its state line start at the same edge in every row, and what folds or opens stands at the end.
private struct PhoneListRow<Icon: View, Trailing: View>: View {
    let title: String
    var spoken: String?
    var cut = Text.TruncationMode.tail
    var muted = false
    var faint = false
    let line: Text?
    var depth = 0
    @ViewBuilder let icon: () -> Icon
    @ViewBuilder let trailing: () -> Trailing
    @Environment(\.rowFaintInk) private var faintInk

    var body: some View {
        HStack(alignment: .top, spacing: PhoneListInset.gap) {
            // A row with no icon keeps the place: the titles of one level start on one line.
            ZStack { icon() }.frame(width: PhoneListInset.icon, height: PhoneListInset.icon).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .lineLimit(2)
                    .truncationMode(cut)
                    .accessibilityLabel(spoken ?? title)
                    .foregroundStyle(faint ? AnyShapeStyle(faintInk) : AnyShapeStyle(muted ? Color.captionInk : Color.text))
                if let line { line.font(.subheadline).lineLimit(2) }
            }
            .frame(maxWidth: .infinity, minHeight: 28, alignment: .leading)
            trailing()
        }
        .padding(.leading, CGFloat(depth) * PhoneListInset.step)
        .contentShape(.rect)
    }
}

private enum PhoneListInset {
    static let icon: CGFloat = 28
    static let gap: CGFloat = 12
    static let step: CGFloat = 24
}

private extension View {
    func phoneListRow(_ vertical: CGFloat = 11, unfolded: Bool = false, selected: Bool = false, edge: String? = nil) -> some View {
        listRowDensity(vertical)
            .columnRow(selected: selected, edge: edge)
            .alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
            .alignmentGuide(.listRowSeparatorTrailing) { $0[.trailing] }
            .listRowSeparator(unfolded ? .hidden : .automatic, edges: .bottom)
    }

    /// A row with no icon starts where the titles of its level start.
    func plainRow(_ depth: Int) -> some View {
        modifier(PlainRow(depth: depth))
    }
}

private struct PlainRow: ViewModifier {
    let depth: Int
    @Environment(\.isEnabled) private var enabled

    func body(content: Content) -> some View {
        content
            .foregroundStyle(enabled ? Color.accent : Color.captionInk)
            .padding(.leading, CGFloat(depth) * PhoneListInset.step + PhoneListInset.icon + PhoneListInset.gap)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .phoneListRow(0)
    }
}

private struct ContinuedRows: View {
    let embeds: ScreenEmbeds?
    let source: String
    let depth: Int
    let open: () -> Void
    @Environment(ClientHost.self) private var host
    @State private var saved = false

    private struct DraftCheck: Equatable {
        let ref: ScreenRef
        let pending: Bool
    }

    private var check: DraftCheck? {
        guard let embeds else { return nil }
        let ref = ScreenRef(workspace: embeds.screens.ref, route: CompanionKit.ScreenRoute.newSession, params: ["from": source])
        // The list can receive the continuation before the outbox restores the unsent draft.
        let pending = host.outbox?.entries(in: ref.workspace).contains {
            $0.act.route == ref.route && $0.act.params == ref.params
        } == true
        return DraftCheck(ref: ref, pending: pending)
    }

    var body: some View {
        let check = check
        Button("Continued in a new session", action: open)
            .plainRow(depth)
            .task(id: check) {
                guard let embeds, let check else { return }
                let present = await embeds.screens.hasDraft(check.ref)
                if !Task.isCancelled { saved = present }
            }
        if saved, let embeds, let check {
            Button("Report draft") { embeds.present(check.ref) }.plainRow(depth)
        }
    }
}
