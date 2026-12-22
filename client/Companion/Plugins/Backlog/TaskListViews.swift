import SwiftUI

import CompanionKit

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
