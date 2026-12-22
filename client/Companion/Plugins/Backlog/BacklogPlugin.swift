import SwiftUI

import ClubmateDocument
import CompanionKit

struct BacklogPlugin: CompanionPluginUI {
    let id = BacklogPluginInfo.id
    let title = "Backlog"
    let systemImage = "checklist"
    let requiredCommands = BacklogPluginInfo.requiredCommands
    let tab: CompanionTab? = .backlog

    @MainActor
    func makeRoot(context: PluginContext) -> AnyView {
        AnyView(BacklogListView(context: context))
    }

    @MainActor
    func makeEmptyDetail(context: PluginContext) -> AnyView {
        if context.connection.state == .unauthorized {
            return AnyView(ConnectionUnavailableView(connection: context.connection))
        }
        return AnyView(BacklogEmptyDetail(context: context))
    }

    @MainActor
    func makeDestination(_ destination: Destination, context: PluginContext) -> AnyView? {
        switch destination {
        case .task(let id):
            guard context.connection.state != .unauthorized, let store = Self.store(context) else { return makeEmptyDetail(context: context) }
            return AnyView(TaskDetailView(context: context, store: store, taskID: id).id(String(id)))
        case .section(BacklogPluginInfo.newTask, _) where context.navigation.tab == .backlog:
            guard context.connection.state != .unauthorized, let store = Self.store(context, newTask: true) else { return makeEmptyDetail(context: context) }
            return AnyView(NewTaskView(context: context, store: store))
        default:
            return nil
        }
    }

    @MainActor
    func badge(context: PluginContext) -> Int {
        0
    }

    @MainActor
    static func store(_ context: PluginContext, newTask: Bool = false) -> BacklogStore? {
        let shown = context.shownWorkspace?.id
        guard let workspace = newTask ? context.navigation.newTaskWorkspaces[context.connection.computer.id] ?? shown : shown else { return nil }
        return context.model.backlog(computer: context.connection.computer.id, workspace: workspace)
    }

    @MainActor
    static func startNew(_ context: PluginContext) {
        if let workspace = context.navigation.workspace(for: context.connection) {
            context.navigation.newTaskWorkspaces[context.connection.computer.id] = workspace.id
        }
        context.navigation.select(BacklogPluginInfo.newTask, tab: .backlog)
    }

    @MainActor
    static func owner(_ task: BacklogTask, context: PluginContext) -> String? {
        guard let owner = task.claimedBy else { return nil }
        if task.claimedByUser { return "you" }
        guard AgentSessionID.matches(owner), let workspace = context.navigation.workspace(for: context.connection),
              let session = context.model.agents(computer: context.connection.computer.id, workspace: workspace.id)?.session(owner) else { return owner }
        return "\(session.agentName) · \(session.displayTitle)"
    }
}

struct BacklogEmptyDetail: View {
    let context: PluginContext

    var body: some View {
        let workspace = context.shownWorkspace
        let open = BacklogPlugin.store(context).map { $0.tasks.count { [.inProgress, .todo].contains($0.status) } } ?? 0
        ContentUnavailableView {
            Label("No Task Selected", systemImage: "checklist")
        } description: {
            Text(workspace.map { open == 1 ? "1 open task in \($0.name)." : "\(open) open tasks in \($0.name)." } ?? "Pick a task to read it, start it or mark it done.")
        } actions: {
            Button("New task") { BacklogPlugin.startNew(context) }
                .buttonStyle(.glassProminent)
                .disabled(workspace == nil || !context.connection.canWrite)
        }
    }
}

struct BacklogListView: View {
    let context: PluginContext
    @Environment(\.tabShown) private var shown

    var body: some View {
        let workspace = context.navigation.workspace(for: context.connection)
        Group {
            if let workspace, let store = BacklogPlugin.store(context) {
                TaskListView(context: context, store: store)
                    .task(id: TabFetch(workspace: workspace.id, shown: shown)) {
                        guard shown else { return }
                        await store.refreshIfStale()
                    }
            } else if context.connection.state == .online {
                ContentUnavailableView("No Workspaces", systemImage: "folder", description: Text("Open a workspace in Clubmate on \(context.connection.computer.name)."))
            } else {
                ConnectionUnavailableView(connection: context.connection)
            }
        }
        .tabRootChrome(context, title: "Backlog") {
            ToolbarItem(placement: .primaryAction) {
                Button("New Task", systemImage: "plus") { BacklogPlugin.startNew(context) }
                    .disabled(workspace == nil || !context.connection.canWrite)
            }
        }
    }
}

struct TaskListView: View {
    let context: PluginContext
    let store: BacklogStore
    @State private var expanded: Set<BacklogStatus> = []
    @State private var failure: String?
    @State private var closing: BacklogTask?
    @State private var flow: WayFlow

    init(context: PluginContext, store: BacklogStore) {
        self.context = context
        self.store = store
        _flow = State(initialValue: WayFlow(context: context, store: store))
    }

    var body: some View {
        List(selection: context.navigation.listSelection(.backlog)) {
            TabListRows {
                ListHeader(context: context)
                OfflineRow(connection: context.connection)
                ListAgeSection { store.ageLine(now: $0) }
                if store.searchText.isEmpty {
                    everything
                } else if let search = store.search {
                    found(search)
                }
            }
        }
        .columnList()
        .tabSearch(.backlog, text: Bindable(store).searchQuery, prompt: "Search, or a #number")
        .onSubmit(of: .search) {
            guard let search = store.search, search.query == store.searchText, let pinned = search.pinned else { return }
            context.navigation.select(String(pinned.id), tab: .backlog)
        }
        .overlay {
            if !store.loaded {
                ProgressView()
            } else if !store.searchText.isEmpty {
                if let error = store.searchError {
                    ContentUnavailableView("Search Failed", systemImage: "magnifyingglass", description: Text(error))
                } else if let search = store.search {
                    if search.isEmpty { ContentUnavailableView.search(text: search.query) }
                } else {
                    ProgressView()
                }
            } else if store.tasks.isEmpty {
                ContentUnavailableView {
                    Label("No Tasks", systemImage: "checklist")
                } description: {
                    Text(store.error ?? "Add a task here or in Clubmate; agents pick up Todo tasks.")
                } actions: {
                    Button("New Task", systemImage: "plus") { BacklogPlugin.startNew(context) }
                        .buttonStyle(.glassProminent)
                        .disabled(!context.connection.canWrite)
                }
            }
        }
        .refreshable { await store.refresh() }
        .closeTask($closing, store: store)
        .actionFailure($failure)
        .wayFlow(flow)
    }

    @ViewBuilder
    private func found(_ search: BacklogSearch) -> some View {
        if let pinned = search.pinned {
            Section {
                rows([pinned], pinned: true)
            } header: {
                Text("Task \(pinned.number)")
            } footer: {
                Text("Return opens \(pinned.number)")
                    .foregroundStyle(Color.captionInk)
            }
        }
        if let missing = search.missing {
            Section {
                Text(missing)
                    .foregroundStyle(Color.captionInk)
                    .listRowDensity()
            }
        }
        ForEach(search.groups, id: \.status) { group in
            Section {
                rows(group.tasks)
            } header: {
                HStack {
                    Text(group.status.label)
                    Spacer()
                    Text("\(group.tasks.count)")
                }
            }
        }
    }

    @ViewBuilder
    private var everything: some View {
        if !store.outbox.isEmpty {
            Section("Queued") {
                ForEach(store.outbox) { item in
                    QueuedLine(item: item, queuedLine: context.connection.queuedLine, sendAgain: { attempt($failure) { try await store.sendAgain(item) } }) { store.queue.cancel(item) }
                        .columnRow()
                }
            }
        }
        ForEach(store.groups, id: \.status) { group in
            if BacklogStatus.folded.contains(group.status) {
                Section(isExpanded: Binding(get: { expanded.contains(group.status) }, set: { open in
                    if open { expanded.insert(group.status) } else { expanded.remove(group.status) }
                })) {
                    rows(group.tasks)
                } header: {
                    Button {
                        Motion.disclose { toggle(group.status) }
                    } label: {
                        HStack {
                            Text("\(group.status.label) · \(group.tasks.count)")
                            Spacer()
                            Image(systemName: "chevron.right")
                                .rotationEffect(.degrees(expanded.contains(group.status) ? 90 : 0))
                        }
                        .contentShape(.rect)
                    }
                    .buttonStyle(.plain)
                }
            } else {
                Section {
                    rows(group.tasks)
                } header: {
                    HStack {
                        Text(group.status.label)
                        Spacer()
                        Text("\(group.tasks.count)")
                    }
                }
            }
        }
    }

    private func selected(_ task: BacklogTask) -> Bool {
        context.navigation.layout != .compact && context.navigation.selected(.backlog) == String(task.id)
    }

    private func rows(_ tasks: [BacklogTask], pinned: Bool = false) -> some View {
        ForEach(tasks) { task in
            TaskRow(task: task, owner: BacklogPlugin.owner(task, context: context), queued: store.queued(task.id).contains { $0.failure == nil }, pinned: pinned)
                .tag(String(task.id))
                .columnRow(selected: selected(task), ring: pinned)
                .swipeActions(edge: .trailing) {
                    if task.status != .done {
                        Button("Done", systemImage: "checkmark") {
                            if task.place == nil { perform { try await store.done(task.id) } } else { flow.pick(.done, task.id) }
                        }
                        .tint(Color.success)
                    }
                    if !task.status.closed, closes {
                        Button("Won't do", systemImage: BacklogStatus.wontDo.symbol) {
                            if task.place == nil { closing = task } else { flow.pick(.wontDo, task.id) }
                        }
                        .tint(.gray)
                    }
                }
                .swipeActions(edge: .leading) {
                    if task.place != nil {
                        EmptyView()
                    } else if task.status == .todo || task.status == .idea {
                        Button(agentStart ? "Start agent" : "Start", systemImage: "play.fill") { perform { try await start(task) } }
                            .tint(.accentColor)
                    } else if task.status == .inProgress {
                        Button("Release", systemImage: "arrow.uturn.backward") { perform { try await store.release(task.id) } }
                    }
                }
                .contextMenu {
                    TaskActions(task: task, store: store, agentStart: agentStart, discusses: context.connection.supports(BacklogCommand.discuss), failure: $failure, close: closes ? { closing = $0 } : nil) { flow.pick($0, task.id) }
                }
        }
    }

    private var agentStart: Bool {
        context.connection.supports(BacklogCommand.start)
    }

    private var closes: Bool {
        context.connection.supports(BacklogCommand.close)
    }

    private func start(_ task: BacklogTask) async throws {
        if agentStart { try await store.start(task.id) } else { try await store.claim(task.id) }
    }

    private func toggle(_ status: BacklogStatus) {
        if expanded.contains(status) { expanded.remove(status) } else { expanded.insert(status) }
    }

    private func perform(_ action: @escaping @MainActor () async throws -> Void) {
        attempt($failure, action)
    }
}

struct TaskActions: View {
    let task: BacklogTask
    let store: BacklogStore
    let agentStart: Bool
    let discusses: Bool
    var page = false
    @Binding var failure: String?
    var close: ((BacklogTask) -> Void)?
    let pick: (BacklogWay.Kind) -> Void

    var body: some View {
        if !page { ways }
        if task.status != .done {
            Button("Mark Done", systemImage: "checkmark.circle") {
                if task.place == nil { perform { try await store.done(task.id) } } else { pick(.done) }
            }
        }
        if !task.status.closed, let close {
            Button("Won't do…", systemImage: BacklogStatus.wontDo.symbol) {
                if task.place == nil { close(task) } else { pick(.wontDo) }
            }
        }
        if task.place?.word != BacklogMark.board { moves }
        Menu("Priority", systemImage: "flag") {
            Picker("Priority", selection: Binding(get: { task.priority }, set: { priority in
                perform { try await store.update(task.id, ["priority": .string(priority.rawValue)]) }
            })) {
                ForEach(BacklogPriority.allCases) { priority in
                    Text(priority.label).tag(priority)
                }
            }
        }
    }

    @ViewBuilder
    private var ways: some View {
        switch task.place?.word {
        case BacklogMark.board:
            if store.hasBoards {
                Button("Open card", systemImage: "rectangle.split.3x1") { pick(.openCard) }
            }
            Button("Return to backlog…", systemImage: "arrow.uturn.backward") { pick(.returnToBacklog) }
        case BacklogMark.discuss:
            Button("Open discussion", systemImage: "bubble.left") { pick(.openDiscussion) }
        default:
            let open = task.status == .todo || task.status == .idea
            if open {
                if agentStart {
                    Button("Start agent", systemImage: "play") { perform { try await store.start(task.id) } }
                } else {
                    Button("Start", systemImage: "play") { perform { try await store.claim(task.id) } }
                }
            }
            if open, discusses {
                Button("Discuss first…", systemImage: "bubble.left") { pick(.discuss) }
            }
            if store.hasBoards, open || task.status == .notNow || task.claimedByUser {
                Button("Send to board…", systemImage: "rectangle.split.3x1") { pick(.send) }
            }
            if task.status == .inProgress {
                Button("Release", systemImage: "arrow.uturn.backward") { perform { try await store.release(task.id) } }
            }
        }
    }

    private var moves: some View {
        Menu("Move to", systemImage: "arrow.right.circle") {
            ForEach(BacklogStatus.moveTargets.filter { $0 != task.status }) { status in
                Button(status.label, systemImage: status.symbol) { perform { try await store.move(task.id, to: status) } }
            }
        }
    }

    private func perform(_ action: @escaping @MainActor () async throws -> Void) {
        attempt($failure, action)
    }
}

struct TaskRow: View {
    let task: BacklogTask
    let owner: String?
    var queued = false
    var pinned = false

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            TaskStatusIcon(status: task.status)
            VStack(alignment: .leading, spacing: 2) {
                Text("\(PriorityTag(priority: task.priority).text)\(task.title)")
                    .lineLimit(2)
                (mark + Text(subtitle))
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            RowChevron()
                .frame(height: 22)
        }
        .frame(minHeight: 44)
        .listRowDensity()
    }

    private var mark: Text {
        guard let place = task.place else { return Text("") }
        return Text(place.word).foregroundStyle(place.needsYou ? Color.warningInk : Color.captionInk) + Text(" · ")
    }

    private var subtitle: String {
        let detail = task.place != nil ? nil : task.status == .inProgress ? owner ?? task.noteLine : task.noteLine
        let tail = pinned ? [task.status.label, task.tags.isEmpty ? detail : task.tags.joined(separator: ", ")] : [detail]
        return ((queued ? ["Queued"] : []) + [task.number] + tail.compactMap { $0 }).joined(separator: " · ")
    }
}

struct TaskStatusIcon: View {
    let status: BacklogStatus

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 14, weight: .semibold))
            .foregroundStyle(status == .inProgress ? Color.accentColor : Color.captionInk)
            .frame(width: 28, height: 28)
            .background(status == .inProgress ? Color.accentWash : Color.chipFill, in: .circle)
            .accessibilityLabel(status.label)
    }

    private var symbol: String {
        switch status {
        case .inProgress: "play"
        case .done: "checkmark"
        default: status.symbol
        }
    }
}

struct PriorityTag: View {
    let priority: BacklogPriority

    var text: Text {
        guard let glyph = priority.glyph else { return Text("") }
        return Text(glyph + " ").foregroundStyle(Color.captionInk)
    }

    var body: some View {
        if priority.glyph != nil {
            text
                .accessibilityLabel("\(priority.label) priority")
        }
    }
}

private struct TaskDetail: Equatable {
    let task: BacklogTask?
    var fresh = false
    var failed = false
}

private struct TaskFetch: Equatable {
    let task: BacklogTask
    let online: Bool
    let retry: Int
}

struct TaskDetailView: View {
    let context: PluginContext
    let store: BacklogStore
    let taskID: Int
    @State private var editing = false
    @State private var failure: String?
    @State private var closing: BacklogTask?
    @State private var flow: WayFlow
    @State private var detail: TaskDetail?
    @State private var retries = 0
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openURL) private var openURL
    @Environment(\.horizontalSizeClass) private var sizeClass

    init(context: PluginContext, store: BacklogStore, taskID: Int) {
        self.context = context
        self.store = store
        self.taskID = taskID
        _flow = State(initialValue: WayFlow(context: context, store: store))
    }

    private var top: BacklogTop? {
        detail?.task?.top
    }

    private var offersWays: Bool {
        context.connection.supports(BacklogCommand.discuss)
    }

    var body: some View {
        Group {
            if let task = store.task(taskID) {
                content(task)
                    .environment(\.rowFaintInk, .faint)
                    .toolbar {
                        ToolbarItem(placement: .primaryAction) {
                            Button("Edit") { editing = true }
                                .disabled(!context.connection.canWrite || detail?.fresh != true)
                        }
                        ToolbarItem(placement: .primaryAction) {
                            Menu("More", systemImage: "ellipsis") {
                                ShowInButton()
                                TaskActions(task: task, store: store, agentStart: context.connection.supports(BacklogCommand.start), discusses: offersWays, page: top != nil, failure: $failure, close: closes ? { closing = $0 } : nil) { kind in
                                    if let full = detail?.task, let way = top?.way(kind) { flow.run(way, full) } else { flow.pick(kind, taskID) }
                                }
                            }
                            .disabled(!context.connection.canWrite)
                        }
                    }
                    .sheet(isPresented: $editing) {
                        NavigationStack {
                            TaskEditorView(store: store, connection: context.connection, task: detail?.task ?? task) { _ in editing = false }
                        }
                    }
            } else if store.fetched {
                ContentUnavailableView("Task Not Found", systemImage: "checklist", description: Text("It was deleted or moved out of this workspace."))
            } else if let error = store.error {
                ContentUnavailableView("Task Unavailable", systemImage: "checklist", description: Text(error))
            } else if store.fetched {
                ContentUnavailableView("Task Not Found", systemImage: "checklist")
            } else {
                ProgressView()
            }
        }
        .navigationTitle(store.task(taskID)?.number ?? "Task")
        .navigationBarTitleDisplayMode(.inline)
        .transcriptViewers(key: "task/\(taskID)", store: nil)
        .closeTask($closing, store: store)
        .actionFailure($failure)
        .wayFlow(flow)
    }

    private var closes: Bool {
        context.connection.supports(BacklogCommand.close)
    }

    @ViewBuilder
    private func wontDoButton(_ task: BacklogTask) -> some View {
        if closes {
            Button("Won't do", systemImage: BacklogStatus.wontDo.symbol) { closing = task }
                .buttonStyle(.glass)
        }
    }

    private func content(_ task: BacklogTask) -> some View {
        let full = detail?.task ?? task
        return ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                ForEach(store.queued(taskID)) { queued in
                    QueuedLine(item: queued, queuedLine: context.connection.queuedLine, sendAgain: { attempt($failure) { try await store.sendAgain(queued) } }) { store.queue.cancel(queued) }
                        .padding(12)
                        .background(.quaternary.opacity(0.5), in: .rect(cornerRadius: 12))
                }
                HStack(spacing: 8) {
                    Label(task.status.label, systemImage: task.status.symbol)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Color.captionInk)
                    if let glyph = task.priority.glyph {
                        Text("\(glyph) \(task.priority.label)")
                            .font(.subheadline)
                            .foregroundStyle(Color.captionInk)
                            .accessibilityLabel("\(task.priority.label) priority")
                    }
                }
                Text(task.title)
                    .font(.title2.bold())
                    .textSelection(.enabled)
                if top != nil {
                    if let state = top?.state { TaskStateLine(state: state) }
                } else if offersWays, detail?.failed != true {
                    EmptyView()
                } else {
                    ownerLines(task)
                }
                buttons(task)
                if !full.tags.isEmpty {
                    VStack(alignment: .leading, spacing: 16) {
                        HStack(alignment: .firstTextBaseline, spacing: 14) {
                            Text("Tags")
                            Text(full.tags.joined(separator: ", "))
                                .foregroundStyle(Color.captionInk)
                        }
                        .font(.subheadline)
                        .accessibilityElement(children: .combine)
                        Divider()
                    }
                }
                if !task.note.isEmpty {
                    Text(task.note)
                        .font(.callout)
                        .textSelection(.enabled)
                        .padding(12)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(.quaternary.opacity(0.5), in: .rect(cornerRadius: 12))
                }
                if !full.description.isEmpty, detail != nil {
                    if let html = full.descriptionHtml {
                        DocumentWebView(content: DocumentContent(path: "", html: html, rev: html.hashValue), theme: .phone(dark: scheme == .dark), size: .fit, onLink: follow)
                    } else {
                        MarkdownView(text: full.description)
                            .textSelection(.enabled)
                    }
                } else if detail?.failed == true, detail?.task == nil {
                    HStack {
                        Text("Couldn't load the description")
                            .foregroundStyle(Color.captionInk)
                        Spacer()
                        Button("Retry") { retries += 1 }
                            .buttonStyle(.borderless)
                            .disabled(context.connection.state != .online)
                    }
                    .font(.footnote)
                    .accessibilityIdentifier("taskBodyFailed")
                }
                if let full = detail?.task, !full.links.isEmpty {
                    TaskSection(title: "Links", count: full.links.count) {
                        ForEach(full.links) { link in
                            Button { context.navigation.push(.task(link.task), from: context.navigation.origin()) } label: {
                                TaskRefRow(symbol: (link.status ?? .other).symbol, label: "#\(link.task) \(link.title ?? "")", detail: link.detail, chevron: true, stacked: true)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
                if let full = detail?.task, !full.attachments.isEmpty {
                    TaskSection(title: "Attachments", count: full.attachments.count) {
                        ForEach(Array(full.attachments.enumerated()), id: \.offset) { _, attachment in
                            if opensHere(attachment) {
                                Button { open(attachment) } label: {
                                    TaskRefRow(symbol: attachment.symbol, label: attachment.label, detail: attachment.kindWord, chevron: true)
                                }
                                .buttonStyle(.plain)
                            } else {
                                TaskRefRow(symbol: attachment.symbol, label: attachment.label, detail: "on the Mac", chevron: false)
                            }
                        }
                    }
                }
                if let full = detail?.task, !full.history.isEmpty {
                    TaskSection(title: "Owners", count: full.history.count) {
                        ForEach(Array(full.history.enumerated()), id: \.offset) { _, event in
                            if let session = event.session {
                                Button { openSession(session) } label: { OwnerRow(event: event) }
                                    .buttonStyle(.plain)
                            } else {
                                OwnerRow(event: event)
                            }
                        }
                    }
                }
                Text(footer(task))
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            .padding()
            .frame(maxWidth: 720, alignment: .leading)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .refreshable { await store.refresh() }
        .task(id: TaskFetch(task: task, online: context.connection.state == .online, retry: retries)) {
            if detail == nil, let saved = store.saved(task.id) {
                detail = TaskDetail(task: saved)
            }
            let full = try? await store.get(task.id)
            guard !Task.isCancelled else { return }
            detail = TaskDetail(task: full ?? detail?.task, fresh: full != nil || detail?.fresh == true, failed: full == nil)
        }
        .onChange(of: store.arrival) { _, arrival in
            guard let arrival, arrival.task == taskID, flow.sheet == nil, !editing else { return }
            store.arrival = nil
            openSession(arrival.session)
        }
    }

    @ViewBuilder
    private func ownerLines(_ task: BacklogTask) -> some View {
        if task.status == .inProgress, let owner = BacklogPlugin.owner(task, context: context) {
            Label("In progress by \(([owner] + [detail?.task?.ownerState].compactMap { $0 }).joined(separator: " · "))", systemImage: "person.crop.circle")
                .font(.callout)
                .foregroundStyle(Color.captionInk)
        }
        if let last = detail?.task?.lastOwner, task.status != .inProgress || task.claimedBy != last.session {
            lastOwner(last)
        }
    }

    private func follow(_ link: DocumentLink) {
        switch link {
        case .external(let url):
            openURL(url)
        case .doc(let path, _):
            if let id = path.split(separator: "/").last.flatMap({ Int($0) }), path.hasPrefix("/task/") {
                context.navigation.push(.task(id), from: context.navigation.origin())
            }
        case .file, .anchor, .ignore:
            break
        }
    }

    private func opensHere(_ attachment: BacklogAttachment) -> Bool {
        switch attachment.opens {
        case .url: URL(string: attachment.ref) != nil
        case .doc: attachment.path != nil && context.navigation.workspace(for: context.connection) != nil
        default: false
        }
    }

    private func open(_ attachment: BacklogAttachment) {
        switch attachment.opens {
        case .url:
            if let url = URL(string: attachment.ref) { openURL(url) }
        case .doc:
            guard let path = attachment.path else { return }
            let (file, anchor) = DocsStore.split(path)
            context.navigation.openLink(file, anchor: anchor, from: context.navigation.origin())
        default:
            break
        }
    }

    @ViewBuilder
    private func buttons(_ task: BacklogTask) -> some View {
        Group {
            if let full = detail?.task, let top = full.top {
                offered(top, full)
            } else if offersWays, detail?.failed != true {
                Color.clear
                    .frame(height: 52)
            } else if task.place != nil {
                EmptyView()
            } else if let primary = detail?.task?.primary, [.todo, .idea, .inProgress].contains(task.status) {
                VStack(alignment: .leading, spacing: 8) {
                    primaryButton(primary, task)
                    if primary.action == .start, let summary = primary.summary, !summary.isEmpty {
                        Text("Passes the \(summary)")
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                    }
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 10) {
                            secondaryButtons(primary, task)
                        }
                        VStack(alignment: .leading, spacing: 8) {
                            secondaryButtons(primary, task)
                        }
                    }
                }
            } else {
                legacyButtons(task)
            }
        }
        .disabled(top == nil && !context.connection.canWrite)
    }

    @ViewBuilder
    private func offered(_ top: BacklogTop, _ task: BacklogTask) -> some View {
        let writes = context.connection.canWrite
        VStack(alignment: .leading, spacing: 8) {
            if !top.actions.isEmpty {
                TaskWays(top.actions, wide: sizeClass == .regular, writes: writes) { flow.run($0, task) }
            }
            if task.status.closed || task.status == .notNow {
                Button(task.status.closed ? "Reopen" : "Move to Todo", systemImage: task.status.closed ? "arrow.counterclockwise" : "circle") { perform { try await store.move(task.id, to: .todo) } }
                    .buttonStyle(.glass)
                    .disabled(!writes)
            }
        }
    }

    @ViewBuilder
    private func secondaryButtons(_ primary: BacklogPrimary, _ task: BacklogTask) -> some View {
        if task.status == .inProgress {
            if task.claimedByUser {
                Button("Release", systemImage: "arrow.uturn.backward") { perform { try await store.release(task.id) } }
                    .buttonStyle(.glass)
            } else if primary.action != .takeback {
                Button("Take back", systemImage: "person") { perform { try await store.takeBack(task.id) } }
                    .buttonStyle(.glass)
            }
        }
        Button("Done", systemImage: "checkmark") { perform { try await store.done(task.id) } }
            .buttonStyle(.glass)
        wontDoButton(task)
    }

    @ViewBuilder
    private func primaryButton(_ primary: BacklogPrimary, _ task: BacklogTask) -> some View {
        switch primary.action {
        case .start:
            Button(primary.label, systemImage: "play.fill") {
                flow.run(BacklogWay(kind: .start, label: primary.label), detail?.task ?? task)
            }
            .buttonStyle(.glassProminent)
        case .reveal:
            Button { reveal(primary) } label: {
                Label(primary.label, systemImage: primary.run == nil ? "sparkles" : "point.3.connected.trianglepath.dotted")
                    .lineLimit(1)
            }
            .buttonStyle(.glassProminent)
            .disabled(primary.session == nil)
        case .takeback:
            Button(primary.label, systemImage: "person") { perform { try await store.takeBack(task.id) } }
                .buttonStyle(.glassProminent)
        case .other:
            EmptyView()
        }
    }

    private func reveal(_ primary: BacklogPrimary) {
        guard let session = primary.session else { return }
        openSession(session)
    }

    private func openSession(_ session: String) {
        flow.open(session)
    }

    @ViewBuilder
    private func lastOwner(_ last: BacklogOwnerEvent) -> some View {
        let line = Label {
            Text("Last owner: \(last.who) · \(OwnerRow.detail(last))")
        } icon: {
            Image(systemName: "clock.arrow.circlepath")
        }
        .font(.callout)
        .foregroundStyle(Color.captionInk)
        if let session = last.session {
            Button { openSession(session) } label: {
                HStack {
                    line
                        .frame(maxWidth: .infinity, alignment: .leading)
                    RowChevron()
                }
                .frame(minHeight: 44)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
        } else {
            line
        }
    }

    private func legacyButtons(_ task: BacklogTask) -> some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 10) {
                legacyRow(task)
            }
            VStack(alignment: .leading, spacing: 8) {
                legacyRow(task)
            }
        }
    }

    @ViewBuilder
    private func legacyRow(_ task: BacklogTask) -> some View {
        switch task.status {
        case .todo, .idea:
            if context.connection.supports(BacklogCommand.start) {
                Button("Start agent", systemImage: "play.fill") { perform { try await store.start(task.id) } }
                    .buttonStyle(.glassProminent)
            } else {
                Button("Start", systemImage: "play.fill") { perform { try await store.claim(task.id) } }
                    .buttonStyle(.glassProminent)
            }
            Button("Done", systemImage: "checkmark") { perform { try await store.done(task.id) } }
                .buttonStyle(.glass)
            wontDoButton(task)
        case .inProgress:
            Button("Done", systemImage: "checkmark") { perform { try await store.done(task.id) } }
                .buttonStyle(.glassProminent)
            Button("Release", systemImage: "arrow.uturn.backward") { perform { try await store.release(task.id) } }
                .buttonStyle(.glass)
            wontDoButton(task)
        case .notNow:
            Button("Move to Todo", systemImage: "circle") { perform { try await store.move(task.id, to: .todo) } }
                .buttonStyle(.glass)
            wontDoButton(task)
        case .done:
            Button("Reopen", systemImage: "arrow.counterclockwise") { perform { try await store.move(task.id, to: .todo) } }
                .buttonStyle(.glass)
        case .wontDo:
            Button("Reopen", systemImage: "arrow.counterclockwise") { perform { try await store.move(task.id, to: .todo) } }
                .buttonStyle(.glass)
            Button("Done", systemImage: "checkmark") { perform { try await store.done(task.id) } }
                .buttonStyle(.glass)
        case .other:
            EmptyView()
        }
    }

    private func footer(_ task: BacklogTask) -> String {
        var parts: [String] = []
        if let created = task.createdAt {
            let by = task.createdBy == "user" ? "you" : task.createdBy.isEmpty ? nil : task.createdBy
            parts.append("Added \(created.formatted(.relative(presentation: .named)))" + (by.map { " by \($0)" } ?? ""))
        }
        if let updated = task.updatedAt, updated != task.createdAt {
            parts.append("updated \(updated.formatted(.relative(presentation: .named)))")
        }
        return parts.joined(separator: " · ")
    }

    private func perform(_ action: @escaping @MainActor () async throws -> Void) {
        attempt($failure, action)
    }
}

struct TaskSection<Content: View>: View {
    let title: String
    let count: Int
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("\(title) · \(count)")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Color.captionInk)
                .padding(.bottom, 6)
            VStack(alignment: .leading, spacing: 0) {
                content()
            }
            .padding(.horizontal, 12)
            .background(.quaternary.opacity(0.5), in: .rect(cornerRadius: 12))
        }
    }
}

struct TaskRefRow: View {
    let symbol: String
    let label: String
    let detail: String
    let chevron: Bool
    var stacked = false

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: symbol)
                .foregroundStyle(Color.captionInk)
                .frame(width: 20)
            if stacked {
                VStack(alignment: .leading, spacing: 2) {
                    Text(label)
                        .lineLimit(2)
                    Text(detail)
                        .font(.subheadline)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, 6)
            } else {
                Text(label)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(detail)
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
                    .fixedSize()
            }
            if chevron {
                RowChevron()
            }
        }
        .frame(minHeight: 44)
        .contentShape(.rect)
    }
}

struct OwnerRow: View {
    let event: BacklogOwnerEvent

    static func detail(_ event: BacklogOwnerEvent) -> Text {
        let what = Text(event.what).foregroundStyle(event.danger ? Color.dangerInk : Color.captionInk)
        guard let at = event.at else { return what }
        return Text("\(what) · \(time(at))")
    }

    static func time(_ date: Date) -> String {
        Calendar.current.isDateInToday(date) ? date.formatted(date: .omitted, time: .shortened) : date.formatted(.dateTime.day().month(.abbreviated).hour().minute())
    }

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: event.danger ? "xmark.circle" : event.session == nil ? "person" : "sparkles")
                .foregroundStyle(event.danger ? Color.dangerInk : Color.captionInk)
                .frame(width: 20)
            VStack(alignment: .leading, spacing: 2) {
                Text(event.who)
                    .lineLimit(1)
                Self.detail(event)
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.vertical, 6)
            if event.session != nil {
                RowChevron()
            }
        }
        .frame(minHeight: 44)
        .contentShape(.rect)
    }
}

struct StartPick: Equatable {
    var agent = ""
    var model = ""
    var effort = ""
    var mode = ""
    var place = ""

    init(_ options: BacklogStart) {
        agent = (options.agents.first { $0.blocked == nil } ?? options.agents.first)?.value ?? ""
        place = options.where.first?.value ?? ""
    }
}

struct StartAgentRows: View {
    let options: BacklogStart
    var efforts = true
    @Binding var pick: StartPick

    var body: some View {
        let agent = options.agents.first { $0.value == pick.agent }
        Group {
            StartChoiceRow(title: "Agent", choices: options.agents.map { StartChoice(value: $0.value, label: $0.label, detail: $0.blocked == nil ? $0.word : "can't run here", disabled: $0.blocked != nil) }, footer: options.agents.compactMap(\.blocked), selection: $pick.agent)
            StartChoiceRow(title: "Model", choices: StartChoice.list(agent?.models), selection: $pick.model)
            if efforts {
                StartChoiceRow(title: "Effort", choices: StartChoice.list(agent?.efforts), selection: $pick.effort)
            }
        }
        .onChange(of: pick.agent) {
            pick.model = ""
            pick.effort = ""
            pick.mode = ""
        }
    }
}

struct StartAgentView: View {
    let number: String
    let summary: String?
    let options: BacklogStart
    let start: @MainActor (StartPick, String?) async throws -> Void
    let cancel: () -> Void
    @State private var pick: StartPick
    @State private var prompt: String
    @State private var editingPrompt = false
    @State private var sending = false
    @State private var failure: String?

    init(number: String, summary: String?, options: BacklogStart, start: @escaping @MainActor (StartPick, String?) async throws -> Void, cancel: @escaping () -> Void) {
        self.number = number
        self.summary = summary
        self.options = options
        self.start = start
        self.cancel = cancel
        _pick = State(initialValue: StartPick(options))
        _prompt = State(initialValue: options.prompt)
    }

    private var agent: BacklogAgent? {
        options.agents.first { $0.value == pick.agent }
    }

    private var modes: [BacklogOption] {
        agent.map { $0.modes.isEmpty ? options.modes : $0.modes } ?? options.modes
    }

    var body: some View {
        Form {
            Section {
                StartAgentRows(options: options, pick: $pick)
            } header: {
                Text("Agent")
            } footer: {
                if let agent, agent.models.count <= 1, agent.efforts.count <= 1 {
                    Text("\(agent.label) hasn't run here yet, so it uses its own model and effort. Its list fills in after its first session.")
                }
            }
            Section {
                StartChoiceRow(title: "Mode", choices: StartChoice.list(modes), selection: $pick.mode)
                StartChoiceRow(title: "Where", choices: StartChoice.list(options.where), selection: $pick.place)
                if editingPrompt {
                    TextField("Prompt", text: $prompt, axis: .vertical)
                        .lineLimit(6...16)
                        .accessibilityIdentifier("startPrompt")
                } else {
                    HStack(spacing: 12) {
                        LabeledContent("Prompt", value: summary.flatMap { $0.isEmpty ? nil : $0 } ?? "the title")
                        Button("Edit") { editingPrompt = true }
                            .buttonStyle(.borderless)
                    }
                }
            } footer: {
                if let owns = options.owns {
                    Text(owns)
                }
            }
        }
        .navigationTitle("Start agent on \(number)")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                Button("Cancel", action: cancel)
            }
            ToolbarItem(placement: .confirmationAction) {
                if sending {
                    ProgressView()
                } else {
                    Button("Start") { send() }
                        .disabled(agent?.blocked != nil)
                }
            }
        }
        .actionFailure($failure)
    }

    private func send() {
        sending = true
        Task {
            do {
                try await start(pick, prompt == options.prompt ? nil : prompt)
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
            }
            sending = false
        }
    }
}

struct StartChoice: Identifiable, Equatable {
    let value: String
    let label: String
    var detail: String?
    var disabled = false

    var id: String { value }

    static func list(_ options: [BacklogOption]?) -> [StartChoice] {
        let list = options ?? []
        guard !list.isEmpty else { return [StartChoice(value: "", label: "Default")] }
        return list.map { StartChoice(value: $0.value, label: $0.label) }
    }
}

struct StartChoiceRow: View {
    let title: String
    let choices: [StartChoice]
    var footer: [String] = []
    @Binding var selection: String

    var body: some View {
        NavigationLink {
            StartChoiceList(title: title, choices: choices, footer: footer, selection: $selection)
        } label: {
            LabeledContent(title, value: choices.first { $0.value == selection }?.label ?? choices.first?.label ?? "")
        }
    }
}

private struct StartChoiceList: View {
    let title: String
    let choices: [StartChoice]
    let footer: [String]
    @Binding var selection: String
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        List {
            Section {
                ForEach(choices) { choice in
                    Button {
                        selection = choice.value
                        dismiss()
                    } label: {
                        HStack {
                            Text(choice.label)
                                .foregroundStyle(choice.disabled ? Color.captionInk : Color.primary)
                            Spacer()
                            if let detail = choice.detail {
                                Text(detail)
                                    .foregroundStyle(Color.captionInk)
                            }
                            if choice.value == selection {
                                Image(systemName: "checkmark")
                                    .foregroundStyle(.tint)
                            }
                        }
                    }
                    .disabled(choice.disabled)
                }
            } footer: {
                if !footer.isEmpty {
                    Text(footer.joined(separator: "\n"))
                }
            }
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
    }
}

struct CloseTaskView: View {
    let number: String
    let title: String
    var confirm: BacklogConfirm?
    let close: @MainActor (String) async throws -> Void
    let cancel: () -> Void
    @State private var reason = ""
    @State private var sending = false
    @State private var failure: String?
    @FocusState private var focused: Bool

    private var trimmed: String {
        reason.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var body: some View {
        Form {
            Section {
                TextField("Why won't it be done?", text: $reason, axis: .vertical)
                    .lineLimit(3...8)
                    .focused($focused)
                    .accessibilityIdentifier("wontDoReason")
            } header: {
                Text("\(number) · \(title)")
                    .lineLimit(2)
                    .textCase(nil)
            } footer: {
                Text([confirm?.words ?? "", "The reason goes into the task's note as “Won't do: …”."].filter { !$0.isEmpty }.joined(separator: "\n"))
            }
        }
        .navigationTitle("Won't Do")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                Button("Cancel", action: cancel)
            }
            ToolbarItem(placement: .confirmationAction) {
                if sending {
                    ProgressView()
                } else {
                    Button(confirm?.danger == true ? confirm?.button ?? "Close Task" : "Close Task") { send() }
                        .disabled(trimmed.isEmpty)
                }
            }
        }
        .onAppear { focused = true }
        .actionFailure($failure)
    }

    private func send() {
        sending = true
        Task {
            do {
                try await close(trimmed)
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
            }
            sending = false
        }
    }
}

extension View {
    func closeTask(_ closing: Binding<BacklogTask?>, store: BacklogStore) -> some View {
        sheet(item: closing) { task in
            NavigationStack {
                CloseTaskView(number: task.number, title: task.title) { reason in
                    try await store.close(task.id, reason: reason)
                    closing.wrappedValue = nil
                } cancel: {
                    closing.wrappedValue = nil
                }
            }
            .presentationDetents([.medium, .large])
        }
    }
}

struct NewTaskView: View {
    let context: PluginContext
    let store: BacklogStore

    var body: some View {
        TaskEditorView(store: store, connection: context.connection, task: nil) { id in
            guard let id else { return context.navigation.pop() }
            context.navigation.replaceTop(.task(id))
        }
    }
}

struct TaskEditorView: View {
    let store: BacklogStore
    let connection: ComputerConnection
    let finished: (Int?) -> Void
    @State private var task: BacklogTask?
    @State private var seen: String?
    @State private var edited: BacklogDraft
    @State private var saving = false
    @State private var failure: String?
    @State private var refused: QueuedAction?
    @State private var conflicts: [BacklogConflict] = []
    @State private var rebased = false
    @FocusState private var titleFocused: Bool

    init(store: BacklogStore, connection: ComputerConnection, task: BacklogTask?, finished: @escaping (Int?) -> Void) {
        self.store = store
        self.connection = connection
        self.finished = finished
        _task = State(initialValue: task)
        _seen = State(initialValue: task.flatMap { store.seen($0.id) })
        _edited = State(initialValue: task.map(BacklogDraft.init) ?? BacklogDraft())
    }

    private var draft: Binding<BacklogDraft> {
        task == nil ? Binding(get: { store.newDraft }, set: { store.newDraft = $0 }) : $edited
    }

    private var action: String {
        task == nil ? "add" : "save"
    }

    var body: some View {
        let blocked = connection.queues ? connection.queueNote : connection.blocked(action)
        Form {
            if refused != nil {
                Section {
                    ForEach(conflicts) { conflict in
                        VStack(alignment: .leading, spacing: 2) {
                            Text("\(conflict.field) on the Mac")
                                .font(.footnote)
                                .foregroundStyle(Color.captionInk)
                            Text(conflict.mac)
                                .lineLimit(4)
                                .textSelection(.enabled)
                        }
                    }
                } header: {
                    Label("Changed on the Mac", systemImage: "exclamationmark.circle")
                        .textCase(nil)
                        .accessibilityIdentifier("taskChanged")
                } footer: {
                    Text(rebased ? "Fields you didn't edit now show the Mac's version. Save sends your edits." : "Save sends only the fields you edited, over the Mac's version.")
                }
            }
            Section {
                TextField("Title", text: draft.title)
                    .focused($titleFocused)
                    .submitLabel(.next)
                    .accessibilityIdentifier("taskTitle")
                TextField("Description (Markdown)", text: draft.description, axis: .vertical)
                    .lineLimit(4...14)
            } footer: {
                if let blocked {
                    Text(blocked)
                        .foregroundStyle(Color.captionInk)
                        .accessibilityIdentifier("taskBlocked")
                }
            }
            Section {
                Picker("Priority", selection: draft.priority) {
                    ForEach(BacklogPriority.allCases) { priority in
                        Text(priority.label).tag(priority)
                    }
                }
                .pickerStyle(.segmented)
                if task?.status == .inProgress {
                    LabeledContent("Status", value: BacklogStatus.inProgress.label)
                } else {
                    Picker("Status", selection: draft.status) {
                        ForEach(task == nil ? BacklogStatus.addable : BacklogStatus.moveTargets + [.done] + (task?.status == .wontDo || draft.wrappedValue.status == .wontDo ? [.wontDo] : [])) { status in
                            Label(status.label, systemImage: status.symbol).tag(status)
                        }
                    }
                }
            } footer: {
                if task == nil {
                    Text("Agents pick up Todo tasks; Idea and Not now wait for you.")
                }
            }
        }
        .navigationTitle(task.map { "Edit \($0.number)" } ?? "New Task")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if task != nil {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { finished(nil) }
                }
            }
            ToolbarItem(placement: .confirmationAction) {
                if saving {
                    ProgressView()
                } else {
                    Button(task == nil ? "Add" : "Save") { save() }
                        .disabled(!draft.wrappedValue.isValid || !connection.canWrite)
                }
            }
        }
        .onAppear { if task == nil, store.newDraft.title.isEmpty { titleFocused = true } }
        .actionFailure($failure)
    }

    private func save() {
        saving = true
        Task {
            do {
                if let task {
                    if let refusal = try await store.update(task.id, edited.changes(from: task), seen: seen, replacing: refused) {
                        await rebase(task, refusal)
                    } else {
                        finished(task.id)
                    }
                } else {
                    finished(try await store.addNew()?.id)
                }
            } catch {
                failure = connection.failure(error, action: action)
            }
            saving = false
        }
    }

    private func rebase(_ base: BacklogTask, _ refusal: QueuedAction) async {
        refused = refusal
        seen = store.seen(base.id)
        guard let mac = try? await store.get(base.id) else { return }
        let merged = edited.rebased(from: base, onto: mac)
        Motion.disclose {
            edited = merged.draft
            conflicts = merged.conflicts
            task = mac
            rebased = true
        }
    }
}

@MainActor
func attempt(_ failure: Binding<String?>, _ action: @escaping @MainActor () async throws -> Void) {
    Task {
        do {
            try await action()
        } catch {
            failure.wrappedValue = (error as? RemoteError)?.message ?? error.localizedDescription
        }
    }
}

extension View {
    func actionFailure(_ failure: Binding<String?>) -> some View {
        alert("Something Went Wrong", isPresented: Binding(get: { failure.wrappedValue != nil }, set: { if !$0 { failure.wrappedValue = nil } })) {
            Button("OK") { failure.wrappedValue = nil }
        } message: {
            Text(failure.wrappedValue ?? "")
        }
    }
}
