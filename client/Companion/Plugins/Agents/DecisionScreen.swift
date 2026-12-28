import SwiftUI
import CompanionKit

extension EnvironmentValues {
    @Entry var canCloseDecisionDoc: (() -> Bool)?
}

struct DecisionScreen: View {
    let tree: SDUINode
    let context: SDUIContext
    let seat: ScreenSeat
    let connection: ComputerConnection
    @State private var desk = DecisionDesk()
    @Environment(AppNavigation.self) private var navigation

    private var decision: Decision? { Decision.find(in: tree) }

    var body: some View {
        SDUINodeView(node: tree, context: context)
            .environment(desk)
            .environment(\.askDocStep, askDoc)
            .onChange(of: decision, initial: true) { _, value in
                guard let value else { return }
                desk.show(value)
                navigation.decideRow = value.row
            }
            .task(id: decision?.key) {
                guard let key = decision?.key else { return }
                try? await Task.sleep(for: DecisionGuard.hold)
                if !Task.isCancelled { desk.settle(key) }
            }
    }

    private func askDoc(_ ask: DecisionAskDoc) -> AnyView {
        let ref = ScreenRef(workspace: seat.screens.ref, route: "agents.askdoc", params: ["session": ask.session, "doc": ask.request])
        return AnyView(ScreenPage(ref, in: seat.screens, connection: connection)
            .environment(\.canCloseDecisionDoc, { desk.takes && decision?.askDoc == ask })
            .id(ask.id))
    }
}
