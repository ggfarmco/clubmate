import SwiftUI

import CompanionKit

struct DecisionScreen: View {
    let context: PluginContext
    let store: AgentsStore
    let workspace: String

    @State private var ui: WorkspaceUI
    @State private var owner = UUID()
    @State private var desk = DecisionDesk()
    @Environment(AppNavigation.self) private var navigation

    init(context: PluginContext, store: AgentsStore, workspace: String) {
        self.context = context
        self.store = store
        self.workspace = workspace
        _ui = State(initialValue: context.connection.workspaceUI(workspace))
    }

    private static let runPage = "run:"

    private var tree: SDUINode? { ui.deciding ? ui.view(WorkspaceUI.decideSlot)?.tree : nil }
    private var decision: Decision? { tree.flatMap(Decision.find) }

    var body: some View {
        Group {
            if ui.absent.contains(WorkspaceUI.decideSlot) {
                ContentUnavailableView("Not on This Mac Yet", systemImage: "questionmark.bubble", description: Text("Update Clubmate on your Mac to answer here."))
            } else if let tree {
                SectionSlot(ui: ui, slot: WorkspaceUI.decideSlot, tree: tree, connection: context.connection, allows: desk.allows, step: { desk.key }, opens: opens)
            } else if let failure = ui.failure {
                ContentUnavailableView("Can't Load What Needs You", systemImage: "exclamationmark.triangle", description: Text(failure))
            } else {
                ProgressView()
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color.ground)
        .navigationTitle(AppNavigation.decideTitle)
        .toolbarTitleDisplayMode(.inline)
        .environment(desk)
        .environment(\.askDocStep, askDoc)
        .modifier(TabShownWatch(ui: ui, slots: [WorkspaceUI.decideSlot], owner: owner))
        .onChange(of: decision, initial: true) { _, decision in
            guard let decision else { return }
            desk.show(decision)
            navigation.decideRow = decision.row
        }
        .task(id: decision?.key) {
            guard let key = decision?.key else { return }
            try? await Task.sleep(for: DecisionGuard.hold)
            guard !Task.isCancelled else { return }
            desk.settle(key)
        }
    }

    private func askDoc(_ ask: DecisionAskDoc) -> AnyView {
        AnyView(AskDocPageView(context: context, store: store, session: ask.session, request: ask.request) { [ui, desk] json in
            guard desk.takes else { throw CancellationError() }
            _ = try await ui.send(slot: WorkspaceUI.decideSlot, nodeId: ask.id, action: DecisionAskDoc.action, value: .string(json))
        }
        .id(ask.id))
    }

    private var here: WorkspaceKey { WorkspaceKey(computer: context.connection.computer.id, workspace: workspace) }

    private func opens(_ place: JSONValue) -> Bool {
        if let other = place["workspace"]?.stringValue {
            guard context.connection.workspaces.contains(where: { $0.id == other }) else { return true }
            navigation.pop()
            navigation.switchWorkspace(computer: context.connection.computer.id, workspace: other)
            navigation.openDecide()
        } else if let card = place["card"]?.stringValue {
            navigation.push(.section(id: FactoryPluginInfo.id, item: CardEntry.page(of: card)), from: navigation.origin(), in: here)
        } else if let doc = place["doc"]?.stringValue {
            navigation.openLink(doc, anchor: nil, from: navigation.origin())
        } else if let page = place["page"]?.stringValue, page.hasPrefix(Self.runPage) {
            navigation.push(.run(String(page.dropFirst(Self.runPage.count))), from: navigation.origin(), in: here)
        } else if let page = place["page"]?.stringValue, page.hasPrefix(GateEntry.dockRow) {
            navigation.sectionItem = String(page.dropFirst(GateEntry.dockRow.count))
            navigation.push(.section(id: GateEntry.section, item: nil), from: navigation.origin(), in: here)
        } else {
            return false
        }
        return true
    }
}
