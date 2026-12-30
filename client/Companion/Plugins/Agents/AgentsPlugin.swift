import SwiftUI

import CompanionKit

struct AgentsPlugin: CompanionPluginUI {
    let id = AgentsPluginInfo.id
    let title = "Agents"
    let systemImage = "sparkles"
    let requiredCommands = AgentsPluginInfo.requiredCommands
    let tab: CompanionTab? = .agents

    @MainActor
    func makeRoot(context: PluginContext) -> AnyView {
        AnyView(AgentsListView(context: context))
    }

    @MainActor
    func makeEmptyDetail(context: PluginContext) -> AnyView {
        if context.connection.state == .unauthorized {
            return AnyView(ConnectionUnavailableView(connection: context.connection))
        }
        return AnyView(AgentsEmptyDetail(context: context))
    }

    @MainActor
    func makeDestination(_ destination: Destination, context: PluginContext) -> AnyView? {
        if case .askDoc(let session, let request) = destination {
            guard context.connection.state != .unauthorized, let store = Self.store(context) else { return makeEmptyDetail(context: context) }
            return AnyView(AskDocPageView(context: context, store: store, session: session, request: request).id(destination))
        }
        if destination == .decide {
            guard context.connection.state != .unauthorized, let store = Self.store(context), let workspace = context.shownWorkspace else { return makeEmptyDetail(context: context) }
            return AnyView(DecisionScreen(context: context, store: store, workspace: workspace.id).id(workspace.id))
        }
        let selection: String
        var item: String?
        switch destination {
        case .session(let id), .run(let id):
            selection = id
        case .section(let id, let entry) where id == AgentsPluginInfo.newSession || id == AgentsPluginInfo.openQueue || id.hasPrefix(AgentsPluginInfo.id + "."):
            selection = id
            item = entry
        default:
            return nil
        }
        guard context.connection.state != .unauthorized, let store = Self.store(context) else {
            return makeEmptyDetail(context: context)
        }
        if selection == AgentsPluginInfo.newSession {
            return AnyView(NewSessionView(context: context, store: store, worktree: item).id(item ?? ""))
        }
        if selection == AgentsPluginInfo.openQueue {
            return AnyView(OpenQueueView(context: context, store: store))
        }
        if selection.hasPrefix(AgentsPluginInfo.id + "."), let workspace = context.navigation.workspace(for: context.connection) {
            return AnyView(SectionScreen(connection: context.connection, workspace: workspace.id, section: selection, item: item).id("\(workspace.id)/\(selection)/\(item ?? "")"))
        }
        if GraphRun.isRun(selection) {
            return AnyView(RunDetailView(context: context, store: store, runID: selection).id(selection))
        }
        return AnyView(SessionDetailView(context: context, store: store, sessionID: selection).id(selection))
    }

    @MainActor
    func badge(context: PluginContext) -> Int {
        Self.store(context)?.needsInputCount ?? 0
    }

    @MainActor
    static func store(_ context: PluginContext) -> AgentsStore? {
        guard let workspace = context.shownWorkspace else { return nil }
        return context.model.agents(computer: context.connection.computer.id, workspace: workspace.id)
    }

    @MainActor
    static func startNew(_ context: PluginContext, picking kind: CaptureKind? = nil) {
        if !context.navigation.capture(context.model, picking: kind) { openNew(context) }
    }

    @MainActor
    static func openNew(_ context: PluginContext, in worktree: String? = nil) {
        guard let worktree else { return context.navigation.select(AgentsPluginInfo.newSession, tab: .agents) }
        context.navigation.setPath([StackEntry(.section(id: AgentsPluginInfo.newSession, item: worktree))], tab: .agents)
    }
}

struct AgentsEmptyDetail: View {
    let context: PluginContext

    var body: some View {
        let computer = context.connection.computer.id
        let workspace = context.shownWorkspace
        let waiting = workspace.map { context.model.waitingCount(computer: computer, workspace: $0.id) } ?? 0
        let oldest = workspace.flatMap { workspace in context.model.needsYou().first { $0.computer == computer && $0.workspace.id == workspace.id } }
        if let workspace, oldest == nil {
            AgentStart(context: context, workspace: workspace.id) { native(workspace: workspace.id, waiting: waiting, oldest: nil) }
                .id(workspace.id)
        } else {
            native(workspace: workspace?.id, waiting: waiting, oldest: oldest?.session.id)
        }
    }

    private func native(workspace: String?, waiting: Int, oldest: String?) -> some View {
        ContentUnavailableView {
            Label("No Session Selected", systemImage: "sparkles")
        } description: {
            Text(waiting == 0 ? "Pick a session to read its transcript and reply." : waiting == 1 ? "1 session needs you." : "\(waiting) sessions need you.")
        } actions: {
            if let oldest {
                Button("Open the oldest waiting") { context.navigation.select(oldest, tab: .agents) }
                    .buttonStyle(.glassProminent)
            } else {
                Button("New session") { AgentsPlugin.startNew(context, picking: .session) }
                    .buttonStyle(.glassProminent)
                    .disabled(workspace == nil || !context.connection.canWrite)
            }
        }
    }
}

struct AgentsListView: View {
    let context: PluginContext
    @Environment(\.tabShown) private var shown

    var body: some View {
        let workspace = context.navigation.workspace(for: context.connection)
        Group {
            if let workspace, let store = AgentsPlugin.store(context) {
                SessionListView(context: context, store: store)
                    .task(id: TabFetch(workspace: workspace.id, shown: shown)) {
                        guard shown else { return }
                        if store.fetched { try? await Task.sleep(for: Motion.navigationSettle) }
                        guard !Task.isCancelled else { return }
                        await store.refreshIfStale()
                    }
            } else if context.connection.state == .online {
                ContentUnavailableView("No Workspaces", systemImage: "folder", description: Text("Open a workspace in Clubmate on \(context.connection.computer.name)."))
            } else {
                ConnectionUnavailableView(connection: context.connection)
            }
        }
        .tabRootChrome(context, title: "Agents") {
            ToolbarItem(placement: .primaryAction) {
                Button("New Session", systemImage: "plus") { AgentsPlugin.startNew(context) }
                    .disabled(workspace == nil || !context.connection.canWrite)
            }
        }
    }
}

struct SessionListView: View {
    let context: PluginContext
    let store: AgentsStore
    @State private var unfolded: Set<SessionGroup> = []

    var body: some View {
        List(selection: selection) {
            TabListRows {
                ListHeader(context: context)
                OfflineRow(connection: context.connection)
                ListAgeSection { store.ageLine(now: $0) }
                ForEach(store.queue?.notes(computer: context.connection.computer.id) ?? []) { note in
                    Section {
                        QueueNoteRow(note: note) { store.queue?.dismiss(note) }
                            .listRowInsets(EdgeInsets())
                            .columnRow()
                    }
                }
                if !store.pendingCreates.isEmpty {
                    Section("Starting") {
                        ForEach(store.pendingCreates) { item in
                            QueuedLine(item: item, queuedLine: context.connection.queuedLine) { store.queue?.cancel(item) }
                                .selectionDisabled()
                                .columnRow()
                        }
                    }
                }
                if store.searching {
                    found
                } else {
                    if !wide, store.loaded, nothing { start }
                    sections
                }
            }
        }
        .overlay(alignment: .leading) {
            if context.navigation.menu.state.listStop {
                PaneBar(label: "Session list has keyboard focus", id: "list.focus")
                    .padding(.leading, 4)
            }
        }
        .columnList()
        .tabSearch(.agents, text: Bindable(store).searchQuery, prompt: "Search sessions")
        .overlay {
            if !store.loaded {
                ProgressView()
            } else if store.searching {
                if let error = store.searchError {
                    ContentUnavailableView("Search Failed", systemImage: "magnifyingglass", description: Text(error))
                } else if let results = store.searchResults {
                    if results.isEmpty { ContentUnavailableView.search(text: store.searchQuery) }
                } else {
                    ProgressView()
                }
            } else if wide, nothing {
                if context.connection.workspaceUI(store.workspace).startScreen != nil {
                    Text("No Agent Sessions")
                        .foregroundStyle(Color.captionInk)
                } else {
                    empty
                }
            }
        }
        .refreshable {
            await store.refresh()
            store.landList()
        }
        .toolbar {
            if context.navigation.layout == .compact, let pill {
                ToolbarItem(placement: .topBarLeading) {
                    HoldPill(text: pill) { Motion.disclose { store.landList() } }
                }
            }
        }
        .overlay(alignment: .top) {
            if context.navigation.layout != .compact, let pill {
                HoldPill(text: pill) { Motion.disclose { store.landList() } }
                    .padding(.horizontal, 12)
                    .glassEffect(.regular.interactive(), in: .capsule)
                    .padding(.top, 8)
                    .transition(.move(edge: .top).combined(with: .opacity))
            }
        }
        .modifier(ListOnScreen(store: store, navigation: context.navigation))
        .onChange(of: store.arrived) { _, arrived in
            guard let arrived else { return }
            store.arrived = nil
            context.navigation.land(arrived)
        }
    }

    private var selection: Binding<String?> {
        let list = context.navigation.listSelection(.agents)
        return Binding(get: { list.wrappedValue }, set: { tag in
            list.wrappedValue = tag
            if store.searching { context.navigation.asksUnfold(context.navigation.path(.agents).last?.destination) }
        })
    }

    private var nothing: Bool {
        store.sessions.isEmpty && !store.closedShown
    }

    private var start: some View {
        Section {
            AgentStart(context: context, workspace: store.workspace) { empty }
                .id(store.workspace)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 24)
                .selectionDisabled()
                .listRowInsets(EdgeInsets())
                .listRowSeparator(.hidden)
                .bareRow()
        }
    }

    private var empty: some View {
        ContentUnavailableView {
            Label("No Agent Sessions", systemImage: "sparkles")
        } description: {
            Text(store.error ?? "Start a session and follow it from here.")
        } actions: {
            Button("New Session", systemImage: "plus") { AgentsPlugin.startNew(context, picking: .session) }
                .buttonStyle(.glassProminent)
                .disabled(!context.connection.canWrite)
        }
    }

    private var pill: String? {
        store.searching ? nil : store.hold.pill
    }

    private var picked: String? {
        wide ? context.navigation.listed(.agents) : nil
    }

    private var found: some View {
        Section {
            ForEach(store.searchResults ?? []) { result in
                Group {
                    if let session = store.session(result.session) {
                        SessionRow(session: session, chevron: true, words: !session.isClosed)
                    } else {
                        FoundSessionRow(result: result)
                    }
                }
                .listRowDensity()
                .tag(result.session)
                .columnRow(selected: picked == result.session)
                .accessibilityIdentifier("row." + result.session)
            }
        }
    }

    @ViewBuilder
    private var sections: some View {
        if store.treeMode {
            tree
        } else {
            stateSections
        }
        endRows
    }

    @ViewBuilder
    private var tree: some View {
        let shown = store.shownSections
        ForEach(shown) { listSection($0, last: $0.id == shown.last?.id) }
    }

    @ViewBuilder
    private func listSection(_ shown: CompanionKit.ShownSection, last: Bool) -> some View {
        let section = shown.section
        if let title = section.title(now: .now) {
            Section(isExpanded: Binding(get: { shown.open }, set: { _ in })) {
                rows(shown.rows)
                closedLines(shown.lines)
            } header: {
                FoldHeader(id: section.id, title: title, count: section.kind == .open ? store.sessions.listedOpen : section.count, warns: section.kind == .needsYou, words: shown.words, open: shown.open) {
                    Motion.disclose { store.toggle(section) }
                } action: {
                    if section.kind == .open, context.connection.supports(OpenCommand.queue) {
                        Button("Answer all", action: answerAll)
                            .buttonStyle(.borderless)
                            .tint(.accentColor)
                            .fontWeight(.semibold)
                            .fixedSize()
                            .contentShape(.rect.inset(by: -12))
                    } else if let worktree = section.worktree, context.connection.supports(AgentsStore.placesCommand) {
                        Button("New session in \(title)", systemImage: "plus") { AgentsPlugin.openNew(context, in: worktree) }
                            .labelStyle(.iconOnly)
                            .buttonStyle(.borderless)
                            .tint(.accentColor)
                            .fontWeight(.semibold)
                            .frame(minWidth: FoldHeaderMetrics.action, minHeight: FoldHeaderMetrics.action)
                            .contentShape(.rect.inset(by: -11))
                            .disabled(!context.connection.canWrite)
                            .accessibilityIdentifier("section.add." + title)
                    } else if shown.words != nil, !wide || section.fold != ListFolds.paused {
                        Color.clear.frame(width: FoldHeaderMetrics.action, height: 1)
                    }
                }
            }
            .listSectionSpacing(shown.open || last ? .default : .custom(FoldHeaderMetrics.gap))
        } else {
            Section {
                rows(shown.rows)
            }
        }
    }

    @ViewBuilder
    private var stateSections: some View {
        ForEach(store.groups) { group in
            let items = group.sessions.flatMap { $0.rows(expanded: store.expanded, folded: store.foldedRows) }.map { ListRow(section: group.id, item: $0, place: nil) }
            let count = group.sessions.count
            if group.group.folds {
                let open = unfolded.contains(group.group)
                Section(isExpanded: Binding(get: { open }, set: { _ in })) {
                    rows(items)
                } header: {
                    Button {
                        Motion.disclose {
                            if unfolded.remove(group.group) == nil { unfolded.insert(group.group) }
                        }
                    } label: {
                        HStack {
                            Text("\(group.group.title) · \(count)")
                            Spacer()
                            Image(systemName: "chevron.right")
                                .rotationEffect(.degrees(open ? 90 : 0))
                        }
                        .contentShape(.rect)
                    }
                    .buttonStyle(.plain)
                }
            } else if group.group == .open {
                Section {
                    rows(items)
                } header: {
                    HStack(spacing: 10) {
                        Text(group.group.title)
                        Spacer()
                        if context.connection.supports(OpenCommand.queue) {
                            Button("Answer all", action: answerAll)
                                .buttonStyle(.borderless)
                                .tint(.accentColor)
                                .fontWeight(.semibold)
                                .contentShape(.rect.inset(by: -12))
                        }
                        Text("\(group.sessions.reduce(0) { $0 + $1.openInTree })")
                    }
                }
            } else {
                Section {
                    rows(items)
                } header: {
                    HStack {
                        Text(group.title(now: .now))
                        Spacer()
                        Text("\(count)")
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var endRows: some View {
        if !store.endRows.isEmpty {
            Section {
                ForEach(store.endRows) { row in
                    HStack(spacing: 12) {
                        Image(systemName: row.icon)
                            .foregroundStyle(row.attention ? Color.warningInk : Color.captionInk)
                            .frame(width: 24)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(row.label)
                            if let state = row.state {
                                (Text(state).foregroundStyle(row.attention ? Color.warningInk : Color.captionInk) + Text(row.which.map { " · " + $0 } ?? "").foregroundStyle(Color.captionInk))
                                    .font(.footnote)
                                    .lineLimit(1)
                            }
                        }
                        Spacer()
                        Text(row.detail)
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                    }
                    .listRowDensity()
                    .tag(row.section)
                    .columnRow(selected: picked == row.section)
                }
            }
        }
    }

    private var wide: Bool {
        context.navigation.layout != .compact
    }

    private func answerAll() {
        store.beginOpenPass()
        context.navigation.select(AgentsPluginInfo.openQueue, tab: .agents)
    }

    private func closedLines(_ lines: [ClosedLine]) -> some View {
        ForEach(lines) { line in
            ClosedLineRow(store: store, line: line)
                .listRowDensity()
                .modifier(ClosedLineSelection(line: line, picked: picked))
                .onAppear { store.visibleRows.insert(line.id) }
                .onDisappear { store.visibleRows.remove(line.id) }
        }
    }

    private func rows(_ rows: [ListRow]) -> some View {
        ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
            let item = row.item
            let nestedBelow = index + 1 < rows.count && rows[index + 1].item.depth > 0
            HStack(spacing: 0) {
                if let repo = item.repo {
                    PendingRepoRow(row: repo)
                } else {
                    SessionRow(session: item.node.session, depth: item.depth, waitingChildren: item.node.waitingDescendants, waitingAsides: item.node.waitingAsides, chevron: item.toggleCount == nil, taskRow: item.taskRow, place: row.place, mirror: row.section.hasPrefix(ListSection.inboxPrefix) && item.depth == 0, words: store.treeMode, folded: item.toggleCount != nil && !item.expanded)
                }
                if let count = item.toggleCount {
                    SubagentToggle(count: count, expanded: item.expanded) {
                        Motion.disclose { store.toggleTree(item) }
                    }
                }
            }
            .listRowDensity()
            .listRowSeparator(item.depth > 0 ? .hidden : .automatic, edges: .top)
            .listRowSeparator(nestedBelow ? .hidden : .automatic, edges: .bottom)
            .tag(row.selects)
            .selectionDisabled(item.repo != nil || item.node.session.settings != nil)
            .columnRow(selected: picked == row.selects)
            .modifier(NoReplySwipe(way: item.repo == nil && context.connection.supports(AgentCommand.noReply) ? item.node.session.noReply : nil) { try await store.noReply(item.node.session.id, $0) })
            .accessibilityIdentifier(row.section.hasPrefix("inbox") ? "inbox." + item.id : "row." + item.id)
            .onAppear { store.visibleRows.insert(row.id) }
            .onDisappear { store.visibleRows.remove(row.id) }
        }
    }
}

enum FoldHeaderMetrics {
    static let action: CGFloat = 22
    static let gap: CGFloat = 0
}

private struct FoldHeader<Action: View>: View {
    let id: String
    let title: String
    let count: Int
    let warns: Bool
    let words: String?
    let open: Bool
    let fold: () -> Void
    @ViewBuilder let action: () -> Action

    @Environment(\.dynamicTypeSize) private var size

    var body: some View {
        HStack(spacing: 10) {
            Button(action: fold) {
                label
                    .frame(maxWidth: .infinity, minHeight: 28, alignment: .leading)
                    .contentShape(.rect.inset(by: -8))
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel([title, "\(count)", words].compactMap(\.self).joined(separator: ", "))
            .accessibilityValue(open ? "Expanded" : "Collapsed")
            .accessibilityAddTraits([.isButton, .isHeader])
            .accessibilityIdentifier("section." + id)
            action()
            Button(action: fold) {
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
                    .rotationEffect(.degrees(open ? 90 : 0))
                    .contentShape(.rect.inset(by: -14))
            }
            .buttonStyle(.plain)
            .accessibilityHidden(true)
        }
    }

    @ViewBuilder
    private var label: some View {
        if size.isAccessibilitySize {
            VStack(alignment: .leading, spacing: 2) {
                name
                note
            }
        } else {
            HStack(spacing: 10) {
                name
                Spacer(minLength: 0)
                note
            }
        }
    }

    private var name: some View {
        HStack(spacing: 0) {
            Text(title)
                .lineLimit(1)
                .truncationMode(.middle)
            (Text(" · ") + Text("\(count)").foregroundStyle(warns ? AnyShapeStyle(Color.warningInk) : AnyShapeStyle(.foreground)))
                .monospacedDigit()
                .fixedSize()
        }
    }

    @ViewBuilder
    private var note: some View {
        if let words {
            Text(words)
                .font(.subheadline.weight(.medium))
                .foregroundStyle(Color.warningInk)
                .lineLimit(1)
                .fixedSize()
        }
    }
}

private struct ListOnScreen: ViewModifier {
    let store: AgentsStore
    let navigation: AppNavigation
    @Environment(\.scenePhase) private var phase

    func body(content: Content) -> some View {
        content.onChange(of: onScreen, initial: true) { _, shown in
            store.listOnScreen = shown
            if shown { store.landList() }
        }
    }

    private var onScreen: Bool {
        guard phase != .background, navigation.listTab == .agents else { return false }
        return navigation.layout == .compact ? navigation.path(.agents).isEmpty : navigation.listShown(.agents, shown: true)
    }
}

struct HoldPill: View {
    let text: String
    let land: () -> Void

    var body: some View {
        Button(action: land) {
            HStack(spacing: 6) {
                Image(systemName: "arrow.down.to.line")
                    .foregroundStyle(Color.accentColor)
                Text(text)
                    .fixedSize()
            }
            .font(.footnote.weight(.semibold))
            .lineLimit(1)
            .padding(.horizontal, 4)
            .frame(minHeight: 36)
            .contentShape(.capsule)
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("list.hold")
        .accessibilityHint("Shows the waiting changes")
    }
}


struct SubagentToggle: View {
    let count: Int
    let expanded: Bool
    let toggle: () -> Void

    var body: some View {
        Button(action: toggle) {
            HStack(spacing: 4) {
                Text("\(count)")
                    .monospacedDigit()
                Image(systemName: "chevron.right")
                    .rotationEffect(.degrees(expanded ? 90 : 0))
            }
            .font(.subheadline)
            .foregroundStyle(Color.captionInk)
            .frame(minWidth: 44, minHeight: 44, alignment: .trailing)
            .contentShape(.rect)
        }
        .buttonStyle(.borderless)
        .tint(Color.captionInk)
        .accessibilityLabel(expanded ? "Hide \(count) subagents" : "Show \(count) subagents")
    }
}

private struct NoReplySwipe: ViewModifier {
    let way: NoReply?
    let send: @MainActor (NoReply) async throws -> Void

    @State private var failure: String?

    func body(content: Content) -> some View {
        content
            .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                if let way {
                    Button(way.label, systemImage: way.symbol) {
                        Task {
                            do { try await send(way) } catch { failure = (error as? RemoteError)?.message ?? error.localizedDescription }
                        }
                    }
                    .tint(Color.accent)
                }
            }
            .alert(failure ?? "", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {}
    }
}

struct SessionRow: View {
    let session: AgentSession
    var depth = 0
    var waitingChildren = 0
    var waitingAsides = 0
    var chevron = false
    var taskRow: RepoRow?
    var place: String?
    var mirror = false
    var words = true
    var folded = false

    var body: some View {
        TimelineView(.periodic(from: .now, by: session.askHoldUntil == nil ? 30 : 1)) { timeline in
            HStack(alignment: .top, spacing: 12) {
                SessionGlyphView(glyph: session.glyph(waitingChildren: waitingChildren), size: depth > 0 ? 24 : 28, muted: words && !mirror && session.pointsToNeedsYou, review: session.gateRound != nil)
                VStack(alignment: .leading, spacing: 2) {
                    if depth > 0, session.repo == nil, session.gateRound == nil, session.card == nil {
                        Text(session.subagentLabel)
                            .font(.subheadline)
                            .foregroundStyle(Color.captionInk)
                    }
                    HStack(alignment: .top, spacing: 8) {
                        if depth > 0, let repo = session.repo {
                            RepoName(name: repo, font: .body.weight(session.needsYou ? .semibold : .regular))
                                .frame(maxWidth: .infinity, alignment: .leading)
                        } else {
                            Text(session.displayTitle)
                                .font(.body.weight(session.needsYou ? .semibold : .regular))
                                .foregroundStyle(session.isClosed ? Color.captionInk : .primary)
                                .lineLimit(2)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        if session.glyph == .open, let label = session.openLabel {
                            OpenCountChip(text: label)
                                .frame(height: 22)
                        }
                    }
                    if let chip = session.cardChip {
                        CardChip(text: chip)
                    }
                    if let word = taskRow?.word {
                        Text(word)
                            .font(.subheadline)
                            .foregroundStyle(Color.stateTone(taskRow?.tone) ?? Color.captionInk)
                            .lineLimit(1)
                    } else if let line = session.listLine(now: timeline.date, mirror: mirror, words: words, place: place, waitingChildren: waitingChildren, waitingAsides: waitingAsides, folded: folded) {
                        StateLineText(line: line)
                            .font(.subheadline)
                            .lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if session.talk != nil {
                    TalkWord()
                } else if chevron, session.glyph != .open {
                    RowChevron()
                        .frame(height: 22)
                }
            }
            .padding(.leading, CGFloat(min(depth, 2)) * 24)
            .frame(minHeight: 44)
            .contentShape(.rect)
            .accessibilityElement(children: .combine)
        }
    }
}

struct FoundSessionRow: View {
    let result: AgentSearchResult

    var body: some View {
        TimelineView(.periodic(from: .now, by: 30)) { timeline in
            HStack(alignment: .top, spacing: 12) {
                SessionGlyphView(glyph: result.glyph)
                VStack(alignment: .leading, spacing: 2) {
                    Text(result.displayTitle)
                        .foregroundStyle(result.status == .closed ? Color.captionInk : .primary)
                        .lineLimit(2)
                    StateLineText(line: result.stateLine(now: timeline.date))
                        .font(.subheadline)
                        .lineLimit(1)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                RowChevron()
                    .frame(height: 22)
            }
            .frame(minHeight: 44)
            .contentShape(.rect)
            .accessibilityElement(children: .combine)
        }
    }
}

struct CardChip: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.caption.weight(.medium))
            .foregroundStyle(Color.captionInk)
            .lineLimit(1)
            .padding(.horizontal, 8)
            .frame(minHeight: 20)
            .overlay(Capsule().strokeBorder(Color.faint, lineWidth: 1))
            .accessibilityIdentifier("card.chip")
    }
}

struct StateLineText: View {
    let line: SessionStateLine

    var body: some View {
        let lead = Text(line.lead.map { $0 + " " } ?? "").foregroundStyle(Color.warningInk)
        let text = (line.mono ? Text(line.text).font(.mono(.subheadline)) : Text(line.text)).foregroundStyle(line.tone.ink)
        HStack(spacing: 0) {
            Text("\(lead)\(text)")
                .lineLimit(1)
            if let age = line.age {
                Text(" · " + age)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
                    .fixedSize()
            }
        }
    }
}

struct SessionGlyphView: View {
    let glyph: SessionGlyph
    var size: CGFloat = 28
    var muted = false
    var review = false

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: size * 0.5, weight: .semibold))
            .foregroundStyle(muted ? Color.captionInk : foreground)
            .frame(width: size, height: size)
            .background(muted ? Color.chipFill : background, in: shape)
            .accessibilityHidden(true)
    }

    private var shape: AnyShape {
        glyph == .step ? AnyShape(.rect(cornerRadius: size * 0.22)) : AnyShape(.circle)
    }

    private var symbol: String {
        if review, glyph == .permission { return "exclamationmark.shield.fill" }
        return switch glyph {
        case .connect: "folder.fill.badge.plus"
        case .permission: "hand.raised.fill"
        case .question: "questionmark.bubble.fill"
        case .step: "dollarsign"
        case .cap: "exclamationmark"
        case .childWaiting: "exclamationmark"
        case .asksParent: "arrow.up"
        case .running: "play.fill"
        case .stopped: "xmark"
        case .paused: "pause.fill"
        case .review: "eye"
        case .open, .done: "checkmark"
        case .closed: "archivebox"
        case .aside: "bubble.left.and.bubble.right"
        case .gate: "exclamationmark"
        case .held: "shield.fill"
        case .slotWait: "hourglass"
        case .landing: "arrow.down.to.line"
        case .trust: "exclamationmark.shield.fill"
        case .talk: "text.bubble.fill"
        }
    }

    private var foreground: Color {
        switch glyph {
        case .connect, .permission, .question, .step, .cap, .gate, .trust, .talk: Color.onWarning
        case .childWaiting: Color.warningInk
        case .asksParent, .running, .review, .held, .landing: .accentColor
        case .stopped: Color.dangerInk
        case .open: Color.successInk
        case .paused, .done, .closed, .aside, .slotWait: Color.captionInk
        }
    }

    private var background: Color {
        switch glyph {
        case .connect, .permission, .question, .step, .cap, .gate, .trust, .talk: Color.warning
        case .childWaiting: Color.warning.opacity(0.18)
        case .asksParent, .running, .review, .held, .landing: Color.accentWash
        case .stopped: Color.dangerInk.opacity(0.18)
        case .paused, .open, .done, .closed, .aside, .slotWait: Color.chipFill
        }
    }
}


struct Tag: View {
    let text: String
    let color: Color

    var body: some View {
        Text(text)
            .font(.caption.weight(.semibold))
            .foregroundStyle(.white)
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(color, in: .capsule)
    }
}

struct ConnectionBanner: View {
    let connection: ComputerConnection

    var body: some View {
        Button {
            connection.reconnectNow()
        } label: {
            Label {
                VStack(alignment: .leading, spacing: 2) {
                    Text(connection.state.label)
                        .foregroundStyle(connection.state == .connecting ? Color.captionInk : Color.primary)
                    if let detail = connection.offlineDetail {
                        Text(detail).font(.footnote).foregroundStyle(Color.captionInk)
                    }
                }
            } icon: {
                Image(systemName: connection.state == .unauthorized ? "lock.slash" : "wifi.slash")
                    .foregroundStyle(Color.captionInk)
            }
        }
        .disabled(connection.state == .connecting)
    }
}

struct ListAgeSection: View {
    let line: (Date) -> String?
    @State private var now = Date.now

    var body: some View {
        Group {
            if let text = line(now) {
                Section {
                    Label(text, systemImage: "clock.arrow.circlepath")
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .accessibilityIdentifier("listAge")
                }
            }
        }
        .onReceive(Timer.publish(every: 30, on: .main, in: .common).autoconnect()) { now = $0 }
    }
}

struct ConnectionUnavailableView: View {
    let connection: ComputerConnection
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        switch connection.state {
        case .unauthorized:
            ContentUnavailableView {
                Label("Access Revoked", systemImage: "lock.slash")
            } description: {
                Text("\(connection.computer.name) no longer accepts this phone. Pair it again: on that Mac choose Clubmate › Pair iPhone or iPad…")
            } actions: {
                Button("Pair Again") { navigation.showingAddComputer = true }
                    .buttonStyle(.glassProminent)
            }
        case .offline(let reason):
            ContentUnavailableView {
                Label("\(connection.computer.name) Is Offline", systemImage: "wifi.slash")
            } description: {
                Text(reason ?? "Check that the Mac is awake and Tailscale is connected.")
            } actions: {
                Button("Try Again") { connection.reconnectNow() }
                    .buttonStyle(.glass)
            }
        case .connecting, .online:
            ProgressView("Connecting to \(connection.computer.name)…")
        }
    }
}

