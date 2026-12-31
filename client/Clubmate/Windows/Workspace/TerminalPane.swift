import SwiftUI

import ClubmateKit

struct PaneStateView: View {
    var icon: String?
    let text: String
    var detail: String?
    var action: String?
    var running = false
    var failed = false
    let keyed: Bool
    let act: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(spacing: theme.spacing.m) {
            if let icon {
                Image(systemName: SymbolName.resolve(icon))
                    .font(theme.ui)
                    .foregroundStyle(failed ? theme.dangerInk : running ? theme.accentInk : theme.muted)
            }
            Text(text)
                .font(theme.ui)
                .foregroundStyle(failed ? theme.dangerInk : theme.muted)
                .multilineTextAlignment(.center)
                .textSelection(.enabled)
            if let detail {
                Text(detail)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .multilineTextAlignment(.center)
                    .lineLimit(4)
                    .frame(maxWidth: CGFloat(FactorySection.readingMax))
                    .textSelection(.enabled)
                    .help(detail)
                    .testNode("pane.state/detail", role: "text", label: detail)
            }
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
            Text(label)
                .font(theme.uiSmall)
                .foregroundStyle(keyed ? theme.onAccent : theme.foreground)
                .padding(theme.spacing.chip)
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(keyed ? theme.accent : theme.surface2))
                .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(keyed ? .clear : theme.borderStrong))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(KeyEntryLabel.tooltip(label, key: "↩"))
        .accessibilityLabel(label)
        .testNode("pane.state/action", role: "button", label: label)
    }
}

struct TerminalPane: View {
    let store: WindowShell
    let id: String
    let slot: String

    @Environment(AppModel.self) private var app
    @Environment(\.focusRouter) private var router
    @Environment(\.surfaceDeck) private var deck
    @Environment(\.theme) private var theme
    @FocusState private var focused: Bool

    var body: some View {
        let terminal = store.terminal(id)
        Group {
            if let terminal, !terminal.exited {
                SurfaceHost(sessionID: terminal.session, slot: slot)
            } else if terminal != nil {
                PaneStateView(icon: "apple.terminal", text: "exited", action: "Restart", keyed: keyed) { [app, store, id] in
                    Task { await app.sessions.existing(store.workspaceID)?.restartTerminal(id) }
                }
                .focusable()
                .focusEffectDisabled()
                .focused($focused)
                .simultaneousGesture(TapGesture().onEnded { store.rememberFocus(slot) })
            } else {
                theme.background
            }
        }
        .background(PaneMarker(slot: slot))
        .onFocusPending(router, initial: true) { claim(terminal) }
        .onChange(of: terminal?.session) { claim(store.terminal(id)) }
        .keyMonitor(active: keyed && app.client.screens("")?.reviewLies(over: store.workspaceID) != true && store.sendsReview(id), overTerminals: true, handle: sendReview)
    }

    private func sendReview(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags
        guard ShortcutOverrides.shared.combos(ReviewSheet.sendKey, slot: ReviewSheet.slot).contains(where: {
            $0.matches(keyCode: event.keyCode, command: flags.contains(.command), control: flags.contains(.control), option: flags.contains(.option), shift: flags.contains(.shift))
        }) else { return false }
        if !event.isARepeat { store.sendReview(id) }
        return true
    }

    private var keyed: Bool {
        store.keysTerminal == id && app.sessions.existing(store.workspaceID).map { $0.overlay == nil && $0.popup == nil } == true
    }

    private func claim(_ terminal: TerminalInstance?) {
        guard let terminal, router?.take(slot) == true else { return }
        if terminal.exited {
            focused = true
        } else {
            deck?.focus(terminal.session)
        }
    }
}
