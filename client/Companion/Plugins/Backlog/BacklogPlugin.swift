import SwiftUI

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
        if !context.navigation.capture(context.model, picking: .task) { openNew(context) }
    }

    @MainActor
    static func openNew(_ context: PluginContext) {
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
