import SwiftUI

import ClubmateClient
import CompanionKit

struct BacklogPlugin: CompanionPluginUI {
    let id = BacklogPluginInfo.id
    let title = "Backlog"
    let systemImage = "checklist"
    let requiredCommands: [String] = []
    let tab: CompanionTab? = .backlog

    @MainActor
    func makeRoot(context: PluginContext) -> AnyView {
        AnyView(BacklogRoot(context: context))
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
        case .task(let id): AnyView(ScreenDestination(context: context, route: CompanionKit.ScreenRoute.backlogTask, params: ["id": String(id)]))
        case .screen(CompanionKit.ScreenRoute.backlogNew, _): AnyView(NewTaskPage(context: context))
        case .section(BacklogPluginInfo.newTask, _) where context.navigation.tab == .backlog: AnyView(NewTaskPage(context: context))
        default: nil
        }
    }

    @MainActor
    func badge(context: PluginContext) -> Int {
        0
    }

    @MainActor
    static func startNew(_ context: PluginContext) {
        if !context.navigation.capture(context.model, picking: .task) { openNew(context) }
    }

    @MainActor
    static func openNew(_ context: PluginContext) {
        context.navigation.select(BacklogPluginInfo.newTask, tab: .backlog)
    }
}

private struct BacklogRoot: View {
    let context: PluginContext

    var body: some View {
        ScreenRoot(context: context, route: CompanionKit.ScreenRoute.backlogList)
            .tabRootChrome(context, title: "Backlog") {
                ToolbarItem(placement: .primaryAction) {
                    Button("New Task", systemImage: "plus") { BacklogPlugin.startNew(context) }
                        .disabled(context.shownWorkspace == nil || !context.connection.canWrite)
                }
            }
    }
}

/// The page of a new task: the words that the sheet New hands over go into its form.
private struct NewTaskPage: View {
    let context: PluginContext
    @Environment(ClientHost.self) private var host
    @State private var form: ScreenModel?
    @State private var captured: String?

    private var workspace: WorkspaceKey? { context.shownWorkspace.map { WorkspaceKey(computer: context.connection.computer.id, workspace: $0.id) } }
    private var screens: WorkspaceScreens? { workspace.flatMap(host.screens) }
    private var sender: CaptureSender? { workspace.flatMap { context.model.capture(computer: $0.computer, workspace: $0.workspace) } }

    private var adding: String? {
        guard let screens else { return nil }
        return host.outbox?.entries(in: screens.ref).last { $0.act.route == CompanionKit.ScreenRoute.backlogNew }?.id
    }

    var body: some View {
        ScreenDestination(context: context, route: CompanionKit.ScreenRoute.backlogNew, params: [:])
            .onAppear(perform: open)
            .onDisappear(perform: close)
            .onChange(of: form?.tree != nil) { take() }
            .onChange(of: sender?.handed) { take() }
            .onChange(of: adding) { _, id in
                guard id != nil, let captured else { return }
                sender?.clear(captured)
                self.captured = nil
            }
    }

    private func open() {
        guard form == nil, let screens else { return }
        form = screens.client.open(ScreenRef(workspace: screens.ref, route: CompanionKit.ScreenRoute.backlogNew))
        take()
    }

    private func close() {
        if let form { screens?.client.close(form.ref) }
        form = nil
    }

    private func take() {
        guard let form, let tree = form.tree, let text = sender?.takeHanded() else { return }
        captured = text
        func typed(_ field: String) -> String { tree.node(field)?.string("value") ?? "" }
        let description = typed("description")
        guard !description.contains(text) else { return }
        if typed("title").isEmpty { form.set("title", .string(CaptureText.title(text))) }
        form.set("description", .string(CaptureText.joined(description, text)))
    }
}

private struct BacklogEmptyDetail: View {
    let context: PluginContext
    @Environment(ClientHost.self) private var host
    @State private var list: ScreenModel?

    private var screens: WorkspaceScreens? { context.navigation.workspaceKey.flatMap(host.screens) }

    private var open: Int? {
        list?.tree?.firstNode(type: "tree")?.treeItems().filter { ["group:in_progress", "group:todo"].contains($0.id) }.compactMap { $0.item.detail.flatMap(Int.init) }.reduce(0, +)
    }

    var body: some View {
        let workspace = context.shownWorkspace
        ContentUnavailableView {
            Label("No Task Selected", systemImage: "checklist")
        } description: {
            if let workspace, let open {
                Text("\(open) open \(open == 1 ? "task" : "tasks") in \(workspace.name).")
            } else {
                Text("Pick a task to read it, start it or mark it done.")
            }
        } actions: {
            Button("New task") { BacklogPlugin.startNew(context) }
                .buttonStyle(.glassProminent)
                .disabled(workspace == nil || !context.connection.canWrite)
        }
        .onChange(of: context.navigation.workspaceKey, initial: true) { show() }
        .onChange(of: host.outbox != nil) { show() }
        .onDisappear(perform: close)
    }

    private func show() {
        close()
        guard let screens else { return }
        list = screens.client.open(ScreenRef(workspace: screens.ref, route: CompanionKit.ScreenRoute.backlogList))
    }

    private func close() {
        guard let list else { return }
        host.screens(WorkspaceKey(computer: list.ref.workspace.computer, workspace: list.ref.workspace.workspace))?.client.close(list.ref)
        self.list = nil
    }
}
