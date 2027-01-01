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
        WorkspaceMenu(content: content, navigation: context.navigation, pairing: pairing).equatable()
    }

    private var content: WorkspaceMenu.Content {
        let model = context.model
        let navigation = context.navigation
        let now = Date()
        let current = navigation.workspace(for: context.connection)
        return WorkspaceMenu.Content(
            computer: mac(context.connection, last: nil, now: now),
            presence: presence,
            online: online,
            tag: model.tag(context.connection.computer.id),
            workspace: current?.name,
            namesComputer: navigation.layout != .compact && model.namesMacs && current != nil,
            nameWidth: nameWidth,
            compactLabel: compactLabel,
            waits: model.joining.waits,
            others: otherMacs.map { mac($0, last: navigation.workspace(for: $0), now: now) }
        )
    }

    private func mac(_ connection: ComputerConnection, last: Workspace?, now: Date) -> WorkspaceMenu.Mac {
        WorkspaceMenu.Mac(
            id: connection.computer.id,
            name: connection.computer.name,
            titleWord: connection.computer.titleWord,
            symbol: connection.computer.symbol,
            subtitle: macSubtitle(connection, now: now),
            rows: Workspace.homeFirst(connection.workspaces).map { row($0, in: connection, now: now) },
            last: last.map { row($0, in: connection, now: now) }
        )
    }

    private func row(_ workspace: Workspace, in connection: ComputerConnection, now: Date) -> WorkspaceMenu.Row {
        let key = WorkspaceKey(computer: connection.computer.id, workspace: workspace.id)
        let state = summary(workspace, in: connection)
        return WorkspaceMenu.Row(
            key: key,
            name: WorkspaceSummary.rowName(workspace.name),
            symbol: state.glyph(home: workspace.home == true),
            subtitle: lost(connection) ?? state.subtitle(now: now, asOf: connection.lastSeen, offline: connection.isOffline),
            isOn: context.navigation.workspaceKey == key
        )
    }

    private var online: Bool {
        context.connection.link.state == .online
    }

    private var presence: String {
        context.connection.isOffline && context.connection.isCut ? "offline" : context.connection.shortPresence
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
}

/// The menu takes values only. An open menu that is built again goes back to its top, also with the same rows,
/// and the line of each computer changes at each try to connect and at each event.
private struct WorkspaceMenu: View, Equatable {
    struct Row: Equatable, Identifiable {
        let key: WorkspaceKey
        let name: String
        let symbol: String
        let subtitle: String?
        let isOn: Bool
        var id: String { key.workspace }
    }

    struct Mac: Equatable, Identifiable {
        let id: String
        let name: String
        let titleWord: String
        let symbol: String
        let subtitle: String?
        let rows: [Row]
        let last: Row?
    }

    struct Content: Equatable {
        let computer: Mac
        let presence: String
        let online: Bool
        /// Not its colour: a dynamic colour is equal to no other one.
        let tag: MacTag?
        let workspace: String?
        let namesComputer: Bool
        let nameWidth: CGFloat?
        let compactLabel: Bool
        let waits: [JoinWait]
        let others: [Mac]
    }

    let content: Content
    let navigation: AppNavigation
    let pairing: PairingFlow

    nonisolated static func == (lhs: Self, rhs: Self) -> Bool { lhs.content == rhs.content }

    var body: some View {
        Menu {
            ControlGroup {
                details(content.computer)
                Button("Pair a Computer", systemImage: "qrcode.viewfinder") { navigation.showingAddComputer = true }
            }
            if !content.waits.isEmpty {
                Section("Waiting") {
                    ForEach(content.waits) { wait in
                        Button { pairing.open(wait, navigation: navigation) } label: {
                            Label(wait.workspace, systemImage: "person.badge.clock")
                            Text(wait.failure?.title ?? InvitationWords.waiting(wait.from))
                        }
                    }
                }
            }
            if !content.others.isEmpty {
                Section("Other Computers") {
                    ForEach(content.others) { mac in
                        if mac.id != content.others.first?.id {
                            Divider()
                        }
                        Menu {
                            rows(mac)
                            details(mac)
                        } label: {
                            Label(mac.name, systemImage: mac.symbol)
                            if let subtitle = mac.subtitle {
                                Text(subtitle)
                            }
                        }
                        if let last = mac.last {
                            row(last)
                        }
                    }
                }
            }
            Section(content.computer.name + " · " + content.presence) {
                rows(content.computer)
            }
        } label: {
            HStack(spacing: 6) {
                Image(systemName: content.online ? "circle.fill" : "circle")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(content.tag?.color ?? Color.accentColor)
                VStack(alignment: .leading, spacing: 0) {
                    Text(content.workspace ?? content.computer.name)
                    if content.namesComputer {
                        Text(content.computer.name)
                            .font(.caption2)
                            .foregroundStyle(Color.captionInk)
                            .accessibilityIdentifier("workspace.capsule.computer")
                    }
                }
                .lineLimit(1)
                .frame(maxWidth: content.nameWidth, alignment: .leading)
                if !content.compactLabel {
                    Image(systemName: "chevron.down")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(Color.captionInk)
                }
            }
        }
        .buttonStyle(.glass)
        .accessibilityIdentifier("workspace.capsule")
        .accessibilityValue(content.online ? "" : content.presence)
    }

    private func details(_ mac: Mac) -> some View {
        Button("\(mac.titleWord) Details", systemImage: "info.circle") {
            navigation.push(.macDetails(computer: mac.id))
        }
    }

    private func rows(_ mac: Mac) -> some View {
        ForEach(mac.rows) { row($0) }
    }

    private func row(_ row: Row) -> some View {
        Toggle(isOn: Binding {
            row.isOn
        } set: { _ in
            navigation.switchWorkspace(computer: row.key.computer, workspace: row.key.workspace)
        }) {
            Label(row.name, systemImage: row.symbol)
            if let subtitle = row.subtitle {
                Text(subtitle)
            }
        }
    }
}
