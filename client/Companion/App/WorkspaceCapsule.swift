import SwiftUI

import CompanionKit

struct WorkspaceCapsule: View {
    let context: PluginContext
    let compactLabel: Bool

    @Environment(PairingFlow.self) private var pairing
    @Environment(\.dynamicTypeSize) private var textSize

    // Reserve room for the inline title and the trailing toolbar buttons. A longer name sends the Inbox and the voice button into the menu of the bar.
    private var nameWidth: CGFloat? {
        if context.navigation.layout != .compact { return textSize > .large ? 56 : 96 }
        return min(96, max(44, context.navigation.windowWidth - 306))
    }

    var body: some View {
        let model = context.model
        let navigation = context.navigation
        let now = Date()
        Menu {
            ControlGroup {
                Button("\(context.connection.computer.titleWord) Details", systemImage: "info.circle") {
                    navigation.push(.macDetails(computer: context.connection.computer.id))
                }
                Button("Pair a Computer", systemImage: "qrcode.viewfinder") { navigation.showingAddComputer = true }
            }
            if !model.joining.waits.isEmpty {
                Section("Waiting") {
                    ForEach(model.joining.waits) { wait in
                        Button { pairing.open(wait, navigation: navigation) } label: {
                            Label(wait.workspace, systemImage: "person.badge.clock")
                            Text(wait.failure?.title ?? InvitationWords.waiting(wait.from))
                        }
                    }
                }
            }
            if otherMacs.count > 0 {
                Section("Other Computers") {
                    ForEach(Array(otherMacs.enumerated()), id: \.element.computer.id) { index, connection in
                        if index > 0 {
                            Divider()
                        }
                        Menu {
                            workspaceRows(connection, now: now)
                            Button("\(connection.computer.titleWord) Details", systemImage: "info.circle") {
                                navigation.push(.macDetails(computer: connection.computer.id))
                            }
                        } label: {
                            Label(connection.computer.name, systemImage: connection.computer.symbol)
                            if let subtitle = macSubtitle(connection, now: now) {
                                Text(subtitle)
                            }
                        }
                        if let workspace = navigation.workspace(for: connection) {
                            workspaceRow(workspace, in: connection, now: now)
                        }
                    }
                }
            }
            Section(context.connection.computer.name + " · " + context.connection.shortPresence) {
                workspaceRows(context.connection, now: now)
            }
        } label: {
            HStack(spacing: 6) {
                Image(systemName: online ? "circle.fill" : "circle")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(model.tag(context.connection.computer.id)?.color ?? Color.accentColor)
                VStack(alignment: .leading, spacing: 0) {
                    Text(navigation.workspace(for: context.connection)?.name ?? context.connection.computer.name)
                    if navigation.layout != .compact, model.namesMacs, navigation.workspace(for: context.connection) != nil {
                        Text(context.connection.computer.name)
                            .font(.caption2)
                            .foregroundStyle(Color.captionInk)
                            .accessibilityIdentifier("workspace.capsule.computer")
                    }
                }
                .lineLimit(1)
                .frame(maxWidth: nameWidth, alignment: .leading)
                if !compactLabel {
                    Image(systemName: "chevron.down")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(Color.captionInk)
                }
            }
        }
        .buttonStyle(.glass)
        .accessibilityIdentifier("workspace.capsule")
        .accessibilityValue(online ? "" : context.connection.shortPresence)
    }

    private var online: Bool {
        context.connection.link.state == .online
    }

    private var otherMacs: [ComputerConnection] {
        context.model.computers.compactMap { context.model.connection($0.id) }.filter { $0.computer.id != context.connection.computer.id }
    }

    private func summary(_ workspace: Workspace, in connection: ComputerConnection) -> WorkspaceSummary {
        WorkspaceSummary.summary(of: workspace, sendsActivity: WorkspaceSummary.sendsActivity(connection.workspaces)) {
            context.model.waitingCount(computer: connection.computer.id, workspace: $0.id)
        }
    }

    /// A computer that no longer takes this device: its old counts say nothing about now.
    private func lost(_ connection: ComputerConnection) -> String? {
        connection.state == .unauthorized ? connection.link.shortPresence : nil
    }

    private func macSubtitle(_ connection: ComputerConnection, now: Date) -> String? {
        if let lost = lost(connection) { return lost }
        let total = WorkspaceSummary.of(connection.workspaces) {
            context.model.waitingCount(computer: connection.computer.id, workspace: $0.id)
        }
        return WorkspaceSummary.macSubtitle(total, offline: connection.isOffline, lastSeen: connection.lastSeen, now: now)
    }

    @ViewBuilder
    private func workspaceRows(_ connection: ComputerConnection, now: Date) -> some View {
        ForEach(Workspace.homeFirst(connection.workspaces)) { workspace in
            workspaceRow(workspace, in: connection, now: now)
        }
    }

    private func workspaceRow(_ workspace: Workspace, in connection: ComputerConnection, now: Date) -> some View {
        let key = WorkspaceKey(computer: connection.computer.id, workspace: workspace.id)
        let state = summary(workspace, in: connection)
        return Toggle(isOn: Binding {
            context.navigation.workspaceKey == key
        } set: { _ in
            context.navigation.switchWorkspace(computer: key.computer, workspace: key.workspace)
        }) {
            Label(WorkspaceSummary.rowName(workspace.name), systemImage: state.glyph(home: workspace.home == true))
            if let subtitle = lost(connection) ?? state.subtitle(now: now, asOf: connection.lastSeen, offline: connection.isOffline) {
                Text(subtitle)
            }
        }
    }
}
