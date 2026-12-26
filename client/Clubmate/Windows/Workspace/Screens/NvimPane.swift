import SwiftUI

import ClubmateKit

struct NvimPane: View {
    let store: WorkspaceUIStore
    let root: String
    let slot: String
    let keyed: Bool

    @State private var asked = false
    @FocusState private var focused: Bool
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme
    @Environment(\.focusRouter) private var router
    @Environment(\.surfaceDeck) private var deck

    private var instance: NvimInstance? {
        NvimInstances.find(root, in: store.nvims ?? [])
    }

    private var session: WorkspaceSession? {
        app.sessions.existing(store.workspaceID)
    }

    private var loaded: Bool {
        asked || store.nvims != nil
    }

    private var surface: String? {
        guard let instance, !instance.session.isEmpty, instance.state != "exited" else { return nil }
        return instance.session
    }

    var body: some View {
        Group {
            if let surface {
                SurfaceHost(sessionID: surface, slot: slot)
            } else if loaded {
                PaneStateView(icon: "chevron.left.forwardslash.chevron.right", text: text, action: action, running: instance?.state == "starting", failed: instance?.state == "exited", keyed: keyed && session?.popup == nil, act: start)
                    .focusable()
                    .focusEffectDisabled()
                    .focused($focused)
                    .reportsFocus(.keys(""), focused, slot: slot)
                    .simultaneousGesture(TapGesture().onEnded { focused = true })
            } else {
                theme.background
            }
        }
        .background(PaneMarker(slot: slot))
        .onFocusPending(router, initial: true) { claim() }
        .onChange(of: surface) { claim() }
        .onChange(of: loaded) { claim() }
        .onChange(of: session?.worktrees.worktree(at: root)?.id, initial: true) {
            if let session, let tree = session.worktrees.worktree(at: root) { session.showsRoot(tree) }
        }
        .task {
            if store.nvims == nil { await store.loadNvims() }
            asked = true
            if surface == nil, instance?.state != "starting", store.startedRestored(root) { start() }
        }
    }

    private func claim() {
        guard let pending = router?.pending, pending.slot == slot else { return }
        if let surface {
            guard router?.take(slot) == true else { return }
            deck?.focus(surface)
        } else if loaded, router?.take(slot) == true {
            focused = true
        }
    }

    private var text: String {
        switch instance?.state {
        case nil: "nvim is not running"
        case "exited": "nvim exited"
        default: "Starting nvim…"
        }
    }

    private var action: String? {
        switch instance?.state {
        case nil: "Start"
        case "exited": "Restart"
        default: nil
        }
    }

    private func start() {
        let invocation = CommandInvocation(id: RowSplit.nvimStartCommand, args: .object(["root": .string(root)]))
        Task { [store] in _ = await store.run(invocation) }
    }
}
