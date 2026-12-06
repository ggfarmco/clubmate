import AppKit
import SwiftUI

import ClubmateKit

struct SplitPane: View {
    let store: WorkspaceUIStore
    let content: SplitContent
    let full: Bool
    let width: CGFloat
    let limit: CGFloat
    let title: String
    var lights = false
    let commit: (Double) -> Void

    @Environment(\.theme) private var theme
    @Environment(\.paneGap) private var gap
    @Environment(\.sduiClientAction) private var outer
    @State private var dragStart: CGFloat?
    @State private var dragWidth: CGFloat?
    @State private var hovering = false

    private var minWidth: CGFloat { CGFloat(SplitLayout.minWidth) }

    private var current: CGFloat {
        min(max(dragWidth ?? width, minWidth), max(minWidth, limit))
    }

    private var slot: String {
        SplitLayout.slot(of: content)
    }

    var body: some View {
        HStack(spacing: 0) {
            if !full { edge }
            VStack(spacing: 0) {
                if content.ownHeader {
                    SplitHeader(title: title, terminal: content.terminal.flatMap(store.terminal), worktree: content.terminal.flatMap(store.terminal).map { store.worktreeName($0.root) } ?? "", lights: lights) { [store] in
                        if content.terminal == nil { store.hideSplit() } else { store.hideTerminal() }
                    }
                }
                pane
                    .environment(\.headerLeadingInset, lights && !content.ownHeader ? WindowLights.inset - theme.gutter : 0)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            .frame(width: full ? nil : current)
            .frame(maxWidth: full ? .infinity : nil, maxHeight: .infinity)
            .background(theme.background, ignoresSafeAreaEdges: [])
            .paneCard(gap > 0 && !full)
            .environment(\.sduiClientAction) { [store, outer] action in
                guard action == SDUIClientAction.hideSplit else { return outer?(action) ?? false }
                store.hideSplit()
                return true
            }
        }
        .testNode("split", role: "pane", label: content.item)
    }

    @ViewBuilder private var pane: some View {
        switch content {
        case .session, .aside, .tour, .askPage:
            SlotPane(store: store, slot: slot)
                .environment(\.headerDragsWindow, true)
                .environment(\.composerFocusSlot, slot)
                .background(PaneMarker(slot: slot))
                .focusedValue(\.focusedPane, slot)
        case .page:
            SlotPane(store: store, slot: slot)
                .background(PaneMarker(slot: slot))
                .modifier(MainFocus(store: store, slot: slot))
        case .terminal(let id):
            TerminalPane(store: store, id: id)
                .id(id)
        case .nvim(let root):
            SplitNvim(store: store, root: root)
                .background(PaneMarker(slot: slot))
        }
    }

    private var edge: some View {
        (gap > 0 ? Color.clear : theme.border)
            .frame(width: max(1, gap))
            .overlay {
                Color.clear
                    .frame(width: 7)
                    .contentShape(Rectangle())
                    .onHover(perform: hover)
                    .onDisappear { hover(false) }
                    .gesture(resize)
                    .testNode((content.isBound ? AgentsSection.asideSlot : "split") + "/resize", role: "divider")
            }
            .zIndex(1)
    }

    private var resize: some Gesture {
        DragGesture(minimumDistance: 1, coordinateSpace: .global)
            .onChanged { drag in
                let start = dragStart ?? current
                dragStart = start
                dragWidth = min(max(start - drag.translation.width, minWidth), max(minWidth, limit))
            }
            .onEnded { _ in
                if let dragWidth { commit(Double(dragWidth)) }
                dragStart = nil
                dragWidth = nil
            }
    }

    private func hover(_ inside: Bool) {
        guard inside != hovering else { return }
        hovering = inside
        if inside { NSCursor.resizeLeftRight.push() } else { NSCursor.pop() }
    }
}

private extension SplitContent {
    var ownHeader: Bool {
        switch self {
        case .terminal, .nvim, .page: true
        case .session, .aside, .tour, .askPage: false
        }
    }
}

private struct SplitHeader: View {
    let title: String
    var terminal: TerminalInstance?
    var worktree = ""
    let lights: Bool
    let hide: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.m) {
            if let terminal {
                TerminalTitle(terminal: terminal, worktree: worktree)
            } else {
                Text(title)
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .help(title)
            }
            Spacer(minLength: 0)
            Button(action: hide) {
                Image(systemName: "xmark")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.text2)
                    .frame(width: theme.rowHeight, height: theme.rowHeight)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help("Hide split (⌘W)")
            .accessibilityLabel("Hide split")
            .testNode("split/hide", role: "button", label: "Hide split")
        }
        .padding(.leading, lights ? WindowLights.inset : theme.gutter)
        .padding(.trailing, theme.gutter)
        .frame(height: theme.header)
        .background { if lights { WindowDragArea() } }
        .background(theme.surface1, ignoresSafeAreaEdges: [])
        .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
        .testNode("split/header", role: "header", label: title)
    }
}

private struct SplitNvim: View {
    let store: WorkspaceUIStore
    let root: String

    @State private var instance: NvimInstance?
    @State private var loaded = false
    @Environment(\.theme) private var theme

    var body: some View {
        Group {
            if let instance, !instance.session.isEmpty, instance.state != "exited" {
                SurfaceHost(sessionID: instance.session, slot: SplitLayout.surfaceSlot)
            } else if loaded {
                PaneStateView(text: text, action: action, running: instance?.state == "starting", keyed: store.shell.keys == .split && store.popup == nil, act: start)
                    .simultaneousGesture(TapGesture().onEnded { store.rememberFocus(SplitLayout.surfaceSlot) })
            } else {
                theme.background
            }
        }
        .task(id: root) { await watch() }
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

    private func watch() async {
        let events = await store.events(NvimInstances.topic)
        if case .success(let list) = await store.run(CommandInvocation(id: NvimInstances.command, args: .object([:]))) {
            instance = NvimInstances.find(root, in: NvimInstances.list(list))
        }
        loaded = true
        guard let events else { return }
        for await event in events where event.workspace.isEmpty || event.workspace == store.workspaceID {
            instance = NvimInstances.find(root, in: NvimInstances.list(event.payload))
        }
    }

    private func start() {
        let invocation = CommandInvocation(id: RowSplit.nvimStartCommand, args: .object(["root": .string(root)]))
        Task { [store] in _ = await store.run(invocation) }
    }
}
