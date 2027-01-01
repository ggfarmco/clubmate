import SwiftUI

import CompanionKit

struct AgentsPlugin: CompanionPluginUI {
    let id = AgentsPluginInfo.id
    let title = "Agents"
    let systemImage = "sparkles"
    let requiredCommands = [AgentCommand.sessions]
    let tab: CompanionTab? = .agents

    @MainActor
    func makeRoot(context: PluginContext) -> AnyView {
        AnyView(ScreenRoot(context: context, route: ScreenRoute.agentsList)
            .tabRootChrome(context, title: title) {
                if context.offers(AgentCommand.new) {
                    ToolbarItem(placement: .primaryAction) {
                        Button("New Session", systemImage: "plus") { Self.startNew(context, picking: .session) }
                            .disabled(context.shownWorkspace == nil || !context.connection.canWrite)
                    }
                }
            })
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
        let place = destination.place
        switch destination {
        case .askDoc, .decide, .session:
            guard context.connection.state != .unauthorized else { return makeEmptyDetail(context: context) }
            return AnyView(ScreenDestination(context: context, route: place.route, params: place.params))
        case .section("agents.graphs", let page):
            return AnyView(ScreenDestination(context: context, route: page == nil ? "agents.graphs.list" : ScreenRoute.run,
                params: page.map { ["graph": $0] } ?? [:]))
        case .section("agents.times", nil):
            return AnyView(ScreenDestination(context: context, route: ScreenRoute.times, params: [:]))
        case .run, .section(AgentsPluginInfo.openQueue, _), .section(AgentsPluginInfo.newSession, _), .section("agents.gates", _), .section("agents.times", _), .section("agents.away", _):
            return AnyView(ScreenDestination(context: context, route: place.route, params: place.params))
        default: return nil
        }
    }

    @MainActor
    func badge(context: PluginContext) -> Int {
        context.shownWorkspace.map {
            context.model.waitingCount(computer: context.connection.computer.id, workspace: $0.id)
        } ?? 0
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
