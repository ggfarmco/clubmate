import SwiftUI

import CompanionKit

struct AgentStart<Native: View>: View {
    let context: PluginContext
    @ViewBuilder let native: Native
    @State private var ui: WorkspaceUI
    @State private var owner = UUID()

    init(context: PluginContext, workspace: String, @ViewBuilder native: () -> Native) {
        self.context = context
        self.native = native()
        _ui = State(initialValue: context.connection.workspaceUI(workspace))
    }

    var body: some View {
        Group {
            if let tree = ui.startScreen {
                SectionSlot(ui: ui, slot: WorkspaceUI.startSlot, tree: tree, connection: context.connection, viewers: false, opens: opens)
                    .accessibilityIdentifier("agents.start")
            } else if waiting {
                ProgressView()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                native
            }
        }
        .modifier(TabShownWatch(ui: ui, slots: [WorkspaceUI.startSlot], owner: owner))
    }

    private var waiting: Bool {
        context.connection.state == .online && context.connection.supportsUI && ui.failure == nil && ui.view(WorkspaceUI.startSlot) == nil && !ui.absent.contains(WorkspaceUI.startSlot)
    }

    private func opens(_ place: JSONValue) -> Bool {
        guard place["newSession"]?.boolValue == true else { return false }
        AgentsPlugin.openNew(context)
        return true
    }
}
