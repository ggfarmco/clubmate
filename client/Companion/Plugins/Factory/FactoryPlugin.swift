import SwiftUI

import CompanionKit

struct FactoryPlugin: CompanionPluginUI {
    static let newCard = "idea"

    let id = FactoryPluginInfo.id
    let title = "Factory"
    let systemImage = "square.grid.3x2"
    let requiredCommands: [String] = []
    let tab: CompanionTab? = .factory
    let needsUI = true

    @MainActor
    func makeRoot(context: PluginContext) -> AnyView {
        AnyView(FactoryRoot(context: context))
    }

    @MainActor
    func makeEmptyDetail(context: PluginContext) -> AnyView {
        if context.connection.state == .unauthorized {
            return AnyView(ConnectionUnavailableView(connection: context.connection))
        }
        return AnyView(ContentUnavailableView("No Card Selected", systemImage: systemImage, description: Text("Pick a card or a board to open it.")))
    }

    @MainActor
    func makeDestination(_ destination: Destination, context: PluginContext) -> AnyView? { nil }

    @MainActor
    func badge(context: PluginContext) -> Int { 0 }
}

private struct FactoryRoot: View {
    let context: PluginContext

    var body: some View {
        let workspace = context.navigation.workspace(for: context.connection)
        Group {
            if let workspace {
                SectionScreen(connection: context.connection, workspace: workspace.id, section: FactoryPluginInfo.id, tabRoot: true)
                    .id(workspace.id)
            } else {
                ConnectionUnavailableView(connection: context.connection)
            }
        }
        .tabRootChrome(context, title: "Factory") {
            ToolbarItem(placement: .topBarTrailing) {
                Button("New Card or Idea", systemImage: "plus") { context.navigation.openFactoryPage(FactoryPlugin.newCard) }
                    .disabled(workspace == nil || !context.connection.canWrite)
                    .accessibilityIdentifier("factory.new")
            }
        }
    }
}
