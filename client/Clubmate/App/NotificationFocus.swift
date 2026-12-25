import AppKit
import Foundation

import ClubmateKit

@MainActor
struct NotificationFocus {
    let windows: WindowRouter
    let sessions: SessionRegistry
    let openSettings: @MainActor (SettingsRequest) -> Void
    let ask: @MainActor (String, String) -> Void

    private static let revealTimeout: Duration = .seconds(10)

    var current: HubFocus {
        guard let window = windows.keyWindowID, windows.host(window)?.isKeyWindow == true,
              let active = windows.window(window)?.active else { return HubFocus(appActive: NSApp.isActive, workspace: nil) }
        let store = sessions.existing(active)?.store
        let section = store?.sidebarSlot
        return HubFocus(
            appActive: NSApp.isActive,
            workspace: active,
            onScreen: store?.onScreen ?? [],
            sidebar: section.flatMap { store?.slot($0)?.tree },
            main: store?.mainTree,
            panel: store?.columnSlot.flatMap { store?.slot($0)?.tree }
        )
    }

    func open(_ place: MovedPlace, in workspace: String, restored: Bool) {
        if restored, windows.activeWorkspace != workspace { return }
        switch place {
        case .settings(let page, let row):
            openSettings(SettingsRequest(workspace: WorkspaceSettingsPlace(workspace, page: page, row: row)))
        case .trigger(let id):
            Task { await openTrigger(id, in: workspace) }
        case .agents:
            sessions.existing(workspace)?.store?.show(section: AgentsSection.id)
        }
    }

    private func openTrigger(_ id: String, in workspace: String) async {
        guard let session = sessions.existing(workspace), let store = session.store else { return }
        let reply: JSONValue
        switch await store.run(CommandInvocation(id: TriggerPlace.command, args: .object(["id": .string(id)]))) {
        case .success(let shown): reply = shown
        case .failure(let error):
            store.show(section: AgentsSection.id)
            return session.banner.show(TriggerPlace.gone(error) ? "This trigger is gone" : error.commandText)
        }
        switch TriggerPlace(reply) {
        case .devices:
            openSettings(SettingsRequest(.phone))
        case .hooks:
            open(.settings(.hooks, row: nil), in: workspace, restored: false)
        case .session(let started):
            reveal(workspace, session: started, owner: AgentNotifier.section)
        case .background(let name):
            store.show(section: AgentsSection.id)
            guard await Confirmation.ask("“\(name)” runs in the background", detail: "This trigger has no session to show. An agent can change it, pause it or delete it.", action: "Ask an agent") else { return }
            ask(workspace, "Change the trigger “\(name)” (\(id)): ")
        }
    }

    func reveal(_ workspace: String, session: String?, owner: String?, open: NotifyOpen? = nil, address: String? = nil, beside: Bool = false) {
        windows.open(workspace)
        if let open {
            Task { [sessions] in await Self.connected(workspace, in: sessions)?.showPage(open) }
            return
        }
        if let address {
            Task { [sessions] in
                guard let store = await Self.connected(workspace, in: sessions) else { return }
                store.markUser()
                store.show(address)
            }
            return
        }
        guard let session, let target = NotificationHub.reveal(workspace: workspace, session: session, owner: owner) else { return }
        Task { [sessions] in
            guard let store = await Self.connected(workspace, in: sessions) else { return }
            if store.revealTerminal(session: session) { return }
            if beside, target.section == AgentsSection.id, AgentsSection.isSession(session), store.showNeedBeside(session) { return }
            store.show(section: target.section)
            if let event = target.event, case .failure(let error) = await store.send(event) {
                sessions.existing(workspace)?.banner.show(error.message)
            }
            if target.section == AgentsSection.id, let row = target.event?.value.stringValue { store.showAgentsRow(row) }
            if target.focusMain { store.requestFocus(section: target.section, slot: "\(target.section).main") }
        }
    }

    func decide(in workspace: String) {
        windows.open(workspace)
        Task { [sessions] in await Self.connected(workspace, in: sessions)?.decide() }
    }

    func open(_ workspace: String) async -> Bool {
        windows.open(workspace)
        return await Self.connected(workspace, in: sessions) != nil
    }

    private static func connected(_ workspace: String, in sessions: SessionRegistry) async -> WorkspaceUIStore? {
        await Observed.first(within: revealTimeout) {
            sessions.existing(workspace)?.store.flatMap { $0.connected ? $0 : nil }
        }
    }
}
