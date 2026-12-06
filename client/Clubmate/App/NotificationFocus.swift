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
        let section = store?.selectedSection
        let main = store?.shell.screen == .main ? store?.mainSection : nil
        let code = section == CodeSection.id
        return HubFocus(
            appActive: NSApp.isActive,
            workspace: active,
            onScreen: store?.onScreen ?? [],
            sidebar: code ? nil : section.flatMap { store?.slot("\($0).sidebar")?.tree },
            main: main.flatMap { store?.mainTree($0) },
            panel: store?.columnSlot.flatMap { store?.slot($0)?.tree }
        )
    }

    func reveal(_ workspace: String, session: String?, owner: String?) {
        windows.open(workspace)
        guard let session, let target = NotificationHub.reveal(workspace: workspace, session: session, owner: owner) else { return }
        Task { [sessions] in
            let connected = await Observed.first(within: Self.revealTimeout) {
                sessions.existing(workspace)?.store.flatMap { $0.connected ? $0 : nil }
            }
            guard let store = connected else { return }
            if store.revealTerminal(session: session) { return }
            store.show(section: target.section)
            if let event = target.event, case .failure(let error) = await store.send(event) {
                sessions.existing(workspace)?.banner.show(error.message)
            }
            if target.focusMain { store.requestFocus(section: target.section, slot: "\(target.section).main") }
        }
    }
}
