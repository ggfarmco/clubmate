import SwiftUI

import ClubmateKit

struct PaneStateView: View {
    let text: String
    var action: String?
    var running = false
    let keyed: Bool
    let act: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(spacing: theme.spacing.m) {
            HStack(spacing: theme.spacing.s) {
                if running {
                    Image(systemName: "play.circle")
                        .foregroundStyle(theme.accentInk)
                }
                Text(text)
                    .foregroundStyle(theme.muted)
                    .multilineTextAlignment(.center)
                    .textSelection(.enabled)
            }
            .font(theme.ui)
            if let action {
                button(action)
            }
        }
        .padding(theme.gutter)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(theme.background, ignoresSafeAreaEdges: [])
        .testNode("pane.state", role: "text", label: text)
        .keyMonitor(active: keyed && action != nil) { event in
            guard event.keyCode == 36 || event.keyCode == 76, !event.isARepeat, event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty else { return false }
            act()
            return true
        }
    }

    private func button(_ label: String) -> some View {
        Button(action: act) {
            HStack(spacing: theme.spacing.s) {
                KeyCapLabel(label: "↩", onAccent: keyed)
                Text(label)
                    .font(theme.uiSmall)
            }
            .foregroundStyle(keyed ? theme.onAccent : theme.foreground)
            .padding(theme.spacing.chip)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(keyed ? theme.accent : theme.surface2))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(keyed ? .clear : theme.borderStrong))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
        .testNode("pane.state/action", role: "button", label: label)
    }
}

struct TerminalPane: View {
    let store: WorkspaceUIStore
    let id: String

    @Environment(AppModel.self) private var app
    @Environment(\.focusRouter) private var router
    @Environment(\.surfaceDeck) private var deck
    @Environment(\.theme) private var theme
    @FocusState private var focused: Bool

    var body: some View {
        let terminal = store.terminal(id)
        Group {
            if let terminal, !terminal.exited {
                SurfaceHost(sessionID: terminal.session, slot: SplitLayout.surfaceSlot)
            } else if terminal != nil {
                PaneStateView(text: "exited", action: "Restart", keyed: keyed) { [app, store, id] in
                    Task { await app.sessions.existing(store.workspaceID)?.restartTerminal(id) }
                }
                .focusable()
                .focusEffectDisabled()
                .focused($focused)
                .simultaneousGesture(TapGesture().onEnded { store.rememberFocus(SplitLayout.surfaceSlot) })
            } else {
                theme.background
            }
        }
        .background(PaneMarker(slot: SplitLayout.surfaceSlot))
        .onChange(of: router?.pending, initial: true) { claim(terminal) }
        .onChange(of: terminal?.session) { claim(store.terminal(id)) }
    }

    private var keyed: Bool {
        store.keysTerminal == id && app.sessions.existing(store.workspaceID)?.overlay == nil && store.popup == nil
    }

    private func claim(_ terminal: TerminalInstance?) {
        guard let terminal, router?.take(SplitLayout.surfaceSlot) == true else { return }
        if terminal.exited {
            focused = true
        } else {
            deck?.focus(terminal.session)
        }
    }
}
