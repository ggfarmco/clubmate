import SwiftUI

import CompanionKit

struct AgentsEmptyDetail: View {
    let context: PluginContext

    var body: some View {
        let computer = context.connection.computer.id
        let workspace = context.shownWorkspace
        let waiting = workspace.map { context.model.waitingCount(computer: computer, workspace: $0.id) } ?? 0
        let oldest = workspace.flatMap { workspace in context.model.needsYou().first { $0.computer == computer && $0.workspace.id == workspace.id } }
        native(workspace: workspace?.id, waiting: waiting, oldest: oldest?.session.id)
    }

    private func native(workspace: String?, waiting: Int, oldest: String?) -> some View {
        ContentUnavailableView {
            Label("No Session Selected", systemImage: "sparkles")
        } description: {
            Text(waiting == 0 ? "Pick a session to read its transcript and reply." : waiting == 1 ? "1 session needs you." : "\(waiting) sessions need you.")
        } actions: {
            if let oldest {
                Button { context.navigation.select(oldest, tab: .agents) } label: { Text("Open the oldest waiting").foregroundStyle(Color.onAccent) }
                    .buttonStyle(.glassProminent)
            } else if context.offers(AgentCommand.new) {
                let off = workspace == nil || !context.connection.canWrite
                Button { AgentsPlugin.startNew(context, picking: .session) } label: {
                    Text("New session").foregroundStyle(off ? AnyShapeStyle(.secondary) : AnyShapeStyle(Color.onAccent))
                }
                .buttonStyle(.glassProminent)
                .disabled(off)
            }
        }
    }
}

struct HoldPill: View {
    let text: String
    let land: () -> Void

    var body: some View {
        Button(action: land) {
            HStack(spacing: 6) {
                Image(systemName: "arrow.down.to.line")
                    .foregroundStyle(Color.accent)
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
