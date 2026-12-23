import AppKit
import Foundation

import ClubmateKit

@MainActor
struct NotificationFocus {
    let windows: WindowRouter
    let sessions: SessionRegistry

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

    func reveal(_ workspace: String, session: String?, owner: String?, open: NotifyOpen? = nil, beside: Bool = false) {
        windows.open(workspace)
        if let open {
            Task { [sessions] in await Self.connected(workspace, in: sessions)?.showPage(open) }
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
