import AppKit
import SwiftUI

import ClubmateDocument
import ClubmateKit

struct WorkspaceLayout: View {
    let store: WorkspaceUIStore
    let section: String
    @Binding var rowWidth: CGFloat

    @State private var tourWidth: Double?
    @State private var sidebarLive: CGFloat = 0
    @State private var askAsideWidth: Double?

    @Environment(AppModel.self) private var app
    @Environment(WindowRouter.self) private var windows
    @Environment(\.theme) private var theme
    @Environment(\.paneFocus) private var panes
    @Environment(\.focusRouter) private var router
    @Environment(\.openSettings) private var openSettings
    @Environment(\.windowFullScreen) private var fullScreen

    var body: some View {
        let side = app.settings.sidebarSide
        let sidebar = store.sidebarSlot
        let column = store.columnSlot
        let stacked = column != nil && ChatColumn.stacksChat(width: Double(rowWidth))
        let drawer = store.sidebarDrawer
        let gap = gap
        VStack(spacing: 0) {
            panes(sidebar: drawer ? nil : sidebar, column: column, stacked: stacked, side: side)
                .padding(gap)
                .frame(minWidth: 0, maxWidth: .infinity)
                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { [store] width in
                    rowWidth = width
                    store.narrow = SidebarDrawer.narrow(width: Double(width))
                }
                .background {
                    Group {
                        Button("Increase Font Size") { [panes, store] in app.stepFont(1, panes: panes, store: store) }
                            .keyboardShortcut(AppShortcuts.fontIncrease, slot: 1)
                    }
                    .opacity(0)
                    .allowsHitTesting(false)
                    .accessibilityHidden(true)
                }
                .background {
                    if section == CodeSection.id, store.isOpen(CodeSection.reviewSlot) {
                        SlotPane(store: store, slot: CodeSection.reviewSlot)
                            .frame(width: 0, height: 0)
                            .clipped()
                    }
                    if store.isOpen(AgentsSection.sheetSlot) {
                        SlotPane(store: store, slot: AgentsSection.sheetSlot)
                            .frame(width: 0, height: 0)
                            .clipped()
                    }
                }
                .frame(maxHeight: .infinity)
                .clipped()
                .overlay(alignment: voice?.dictating == true ? .top : .bottom) {
                    if let voice {
                        VoicePanel(voice: voice) { [app, store] session in app.revealSession(session, in: store.workspaceID) }
                            .frame(width: VoicePanel.width(row: rowWidth))
                            .padding(voice.dictating ? .top : .bottom, theme.spacing.xl)
                    }
                }
            HStack(spacing: 0) {
                if dockInBand, side == .left {
                    dock(width: sidebarWidth + gap)
                }
                StatusBar(
                    voice: voice, connection: connection, usage: app.usage.usage, awake: app.awake,
                    whichKey: panes?.whichKey, note: panes?.note, mode: panes?.mode,
                    bell: store.sidebarSlot == nil,
                    needs: needsShown ? StatusLine.needs(sidebar: store.slot(AgentsSection.sidebarSlot)?.tree) : [],
                    needsCount: needsShown ? needYou : 0,
                    newFolders: app.newFolders(store.workspaceID).map { URL(fileURLWithPath: $0.path).lastPathComponent },
                    seenFolders: { [app, store] in app.markFoldersSeen(store.workspaceID) },
                    pairPhone: pairPhone,
                    slotShown: store.hasSlot(statusSlot)
                ) { [app] in
                    app.retry()
                } awakeSettings: { [app, openSettings] in
                    app.settingsRequest = .plugin("awake")
                    openSettings()
                } openSession: { [app, store] session, workspace in
                    app.revealSession(session, in: workspace.isEmpty ? store.workspaceID : workspace)
                } showNeed: { [store] row in
                    store.selectedSection = AgentsSection.id
                    store.pickRow(row.id, in: AgentsSection.id)
                    Task { _ = await store.send(UIEvent(workspaceId: store.workspaceID, slot: AgentsSection.sidebarSlot, nodeId: "sessions", action: "select", value: .string(row.id))) }
                } keys: { [panes] in
                    panes?.keysShown.toggle()
                } slot: {
                    SlotPane(store: store, slot: statusSlot, paneTheme: theme.scaled(theme.uiSize - 1))
                }
                .frame(maxWidth: .infinity)
                if dockInBand, side == .right {
                    dock(width: sidebarWidth + gap)
                }
            }
            .frame(height: DockModel.height)
            .background(store.narrow ? theme.surface1 : .clear, ignoresSafeAreaEdges: [])
            .overlay(alignment: .top) {
                theme.border.frame(height: 1).opacity(store.narrow ? 1 : 0)
            }
        }
        .environment(\.paneGap, gap)
        .background(LightsAlign(center: gap + theme.header / 2, lead: gap))
        .overlay(alignment: side == .left ? .leading : .trailing) {
            if drawer, let sidebar {
                VStack(spacing: 0) {
                    SidebarPane(store: store, slot: sidebar, side: side, lights: side == .left && !fullScreen) { [store] event in
                        if SidebarDrawer.closes(event) { store.closeDrawer() }
                    }
                    dock(width: sidebarWidth)
                        .overlay(alignment: .top) { theme.border.frame(height: 1) }
                        .background(theme.surface1, ignoresSafeAreaEdges: [])
                }
                .fixedSize(horizontal: true, vertical: false)
                .compositingGroup()
                .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
                .testNode("sidebar.drawer", role: "drawer")
            }
        }
        .environment(\.voice, voice)
        .onChange(of: store.drawerOpen) { _, open in
            if open, let sidebar = store.sidebarSlot { router?.request(sidebar) }
        }
        .modifier(AgentsKeysSink(focus: agentsFocus))
        .overlay(alignment: .bottomTrailing) {
            if let panes, panes.keysShown {
                PaneKeysCard(pane: panes.mode ?? sectionTitle.uppercased(), groups: PaneKeysHelp.groups(panes.pane, agents: section == AgentsSection.id)) { panes.keysShown = false }
                    .keyMonitor(active: true) { event in
                        guard event.keyCode == 53 else { return false }
                        panes.keysShown = false
                        return true
                    }
            }
        }
        .onChange(of: reviewLayout, initial: true) { _, layout in
            guard let layout else { return }
            Task { [store] in
                _ = await store.send(UIEvent(workspaceId: store.workspaceID, slot: CodeSection.reviewSlot, nodeId: "review", action: "layout", value: .string(layout)))
            }
        }
        .onChange(of: section) { mainFind?.hide() }
        .onChange(of: app.voiceSettings.isOn) { _, on in
            if !on { app.sessions.existing(store.workspaceID)?.voice.cancel() }
        }
    }

    private func panes(sidebar: String?, column: String?, stacked: Bool, side: SidebarSide) -> some View {
        let content = stacked ? AnyLayout(VStackLayout(spacing: 0)) : AnyLayout(HStackLayout(spacing: 0))
        return HStack(spacing: 0) {
            if let sidebar, side == .left {
                SidebarPane(store: store, slot: sidebar, side: .left, lights: !fullScreen)
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { sidebarLive = $0 }
            }
            if let sidebar, side == .right, !stacked {
                mainPane
                SidebarPane(store: store, slot: sidebar, side: .right)
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { sidebarLive = $0 }
                chatColumn(column, stacked: false)
            } else {
                content {
                    mainPane
                    chatColumn(column, stacked: stacked)
                }
                if let sidebar, side == .right {
                    SidebarPane(store: store, slot: sidebar, side: .right)
                        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { sidebarLive = $0 }
                }
            }
        }
        .modifier(ScratchMarker(shown: store.shell.screen == .scratch))
    }

    private var agentsFocus: AgentsFocus? {
        guard section == AgentsSection.id, let panes, let router else { return nil }
        return AgentsFocus(store: store, panes: panes, router: router, side: app.settings.sidebarSide, commands: app.commands)
    }

    private var pairPhone: (() -> Void)? {
        guard app.remoteDevices.status?.companion?.state == .dismissed, let window = windows.window(holding: store.workspaceID) else { return nil }
        return { [app] in Task { await app.remoteDevices.pair(in: window) } }
    }

    @ViewBuilder private func chatColumn(_ slot: String?, stacked: Bool) -> some View {
        if let slot {
            ChatColumnView(store: store, slot: slot, stacked: stacked, width: columnWidth(limit: Double(columnLimit)), limit: columnLimit) { [store] width in
                store.columnWidth = width
            }
        }
    }

    private var mainPane: some View {
        let narrow = store.narrow && store.shell.screen == .main
        let split = narrow && !store.splitCovers ? nil : shownSplit
        let covered = narrow && split != nil
        let full = covered || split.map { SplitLayout.fullWidth($0, area: Double(mainWidth)) } ?? false
        let header = store.slot("\(section).main")?.tree.leadingHeader
        let lights = !sidebarLeads && !fullScreen
        let row = narrow ? AnyLayout(ZStackLayout()) : AnyLayout(HStackLayout(spacing: 0))
        let cards = gap > 0
        return VStack(spacing: 0) {
            if !covered, full {
                paneHeader(lights: lights)
            }
            row {
                if narrow || !full {
                    VStack(spacing: 0) {
                        if !covered, !full, header == nil {
                            paneHeader(lights: lights)
                        }
                        mainContent
                            .environment(\.headerLeadingInset, header != nil && lights ? WindowLights.inset - theme.gutter : 0)
                            .environment(\.headerAccessory, header.map { HeaderAccessory(node: $0, screenSwitch: screenSwitch) })
                            .background(PaneMarker(slot: "\(section).main"))
                            .environment(\.chatColumnShown, store.columnShown)
                            .environment(\.documentFind, mainFind)
                            .environment(\.guidePaneShown, guidePaneShown)
                            .environment(\.headerDragsWindow, true)
                            .keyMonitor(active: pageFindActive, handle: handlePageFind)
                            .modifier(MainFocus(store: store, slot: "\(section).main"))
                            .overlay(alignment: .top) {
                                if let failure = store.failure { BannerLabel(text: failure, edge: .bottom) }
                            }
                            .frame(maxHeight: .infinity)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(theme.background, ignoresSafeAreaEdges: [])
                    .paneCard(cards && !full)
                    .offset(x: covered ? rowWidth : 0)
                    .opacity(covered ? 0 : 1)
                    .allowsHitTesting(!covered)
                    .accessibilityHidden(covered)
                    .environment(\.paneCovered, covered)
                }
                if let split {
                    SplitPane(store: store, content: split, full: full, width: splitWidth(split), limit: CGFloat(SplitLayout.limit(split, area: Double(mainWidth))), title: store.splitTitle(split), lights: covered && lights) { [store] width in
                        switch split {
                        case .askPage: askAsideWidth = width
                        case .tour: tourWidth = width
                        case .aside: store.asideWidth = width
                        default:
                            var next = store.shell
                            next.splitWidth = width
                            store.shell = next
                        }
                    }
                }
            }
        }
        .background(full ? theme.background : .clear, ignoresSafeAreaEdges: [])
        .paneCard(cards && full)
    }

    @ViewBuilder private var mainContent: some View {
        let slot = "\(section).main"
        if section == CodeSection.id, let state = ProcessPane(store.slot(slot)?.tree) {
            PaneStateView(text: state.text, action: state.action, running: state.action == nil, keyed: processKeyed) { [store] in
                Task { _ = await store.send(UIEvent(workspaceId: store.workspaceID, slot: slot, nodeId: ProcessPane.restart, action: ProcessPane.restart)) }
            }
            .simultaneousGesture(TapGesture().onEnded { [store] in store.rememberFocus(slot) })
        } else {
            SlotPane(store: store, slot: slot)
        }
    }

    private var processKeyed: Bool {
        store.shell.keys == (store.shell.screen == .scratch ? .scratchEditor : .main)
            && app.sessions.existing(store.workspaceID)?.overlay == nil && store.popup == nil
    }

    @ViewBuilder private func paneHeader(lights: Bool) -> some View {
        if let root = store.scratchColumnRoot {
            PaneHeader(title: "nvim", icon: "chevron.left.forwardslash.chevron.right", worktree: store.worktreeName(root), lights: lights, screen: screenSwitch)
        } else {
            PaneHeader(title: sectionTitle, lights: lights, screen: screenSwitch)
        }
    }

    private var screenSwitch: ScreenSwitch {
        let session = app.sessions.existing(store.workspaceID)
        return ScreenSwitch(screen: store.shell.screen, enabled: session?.scratchEnabled == true) { session?.toggleScratch() }
    }

    private var shownSplit: SplitContent? {
        guard let split = store.splitShown else { return nil }
        if case .tour = split, !GuideTour.asideVisible(shown: true, aside: asideTree, main: Double(mainWidth)) { return nil }
        return split
    }

    private func splitWidth(_ split: SplitContent) -> CGFloat {
        let saved: Double? = switch split {
        case .askPage: askAsideWidth
        case .tour: tourWidth
        case .aside: store.asideWidth
        default: store.shell.splitWidth
        }
        return CGFloat(SplitLayout.width(split, area: Double(mainWidth), saved: saved))
    }

    private var gap: CGFloat {
        store.narrow ? 0 : PaneGlass.gap
    }

    private var sidebarWidth: CGFloat {
        store.sidebarSlot != nil && !store.sidebarDrawer && sidebarLive > 0 ? sidebarLive : CGFloat(store.sidebarWidth ?? SidebarPane.defaultWidth)
    }

    private var dockInBand: Bool {
        !store.sidebarDrawer
    }

    private func dock(width: CGFloat) -> some View {
        Dock(
            plugins: store.dockPlugins,
            dock: store.dock,
            picked: store.selectedSection,
            attention: Set(store.sectionNeeds.keys).union(needYou > 0 ? [AgentNotifier.section] : []),
            width: width,
            workspace: dockWorkspace,
            pick: { [app, store] id in
                guard let index = store.dockPlugins.firstIndex(where: { $0.id == id }) else { return }
                app.sessions.existing(store.workspaceID)?.pickDock(index + 1, plugins: store.dockPlugins.map(\.id))
            },
            update: { [store] in store.dock = $0 },
            switcher: { [windows, store] in windows.window(holding: store.workspaceID).map(windows.toggleSwitcher) },
            new: newItem
        )
    }

    private var dockWorkspace: DockWorkspace {
        let window = windows.window(holding: store.workspaceID)
        let others = (window.flatMap { windows.window($0)?.workspaces } ?? []).filter { $0 != store.workspaceID }
        let remote = app.remoteDevices.status
        return DockWorkspace(
            name: app.workspace(store.workspaceID)?.name ?? "",
            unread: others.reduce(0) { $0 + app.notifications.unseen($1) },
            dot: remote?.titleDot == true ? remote?.computer?.colour ?? "" : nil
        )
    }

    private var newItem: (() -> Void)? {
        guard let invocation = CommandInvocation.new(section: store.selectedSection, commands: app.commands) else { return nil }
        return { [app, store] in app.sessions.existing(store.workspaceID)?.run(invocation) }
    }

    private var statusSlot: String {
        "\(StatusLine.keysPlugin(store.shell)).status"
    }

    private var needYou: Int {
        app.notifications.agents[store.workspaceID]?.needYou ?? 0
    }

    private var needsShown: Bool {
        StatusLine.needsShown(sidebarOnScreen: store.sidebarSlot != nil, count: needYou)
    }

    private var sidebarLeads: Bool {
        store.sidebarSlot != nil && !store.sidebarDrawer && app.settings.sidebarSide == .left
    }

    private var sectionTitle: String {
        store.sections.first { $0.id == section }?.title ?? ""
    }

    private var mainFind: DocumentFind? {
        app.sessions.existing(store.workspaceID)?.mainFind
    }

    private var pageFindActive: Bool {
        guard let session = app.sessions.existing(store.workspaceID), session.overlay == nil else { return false }
        guard store.popup == nil || session.popupPoppedOut || session.popupHidden else { return false }
        return store.slot("\(section).main")?.tree.hasPageDocument == true
    }

    private func handlePageFind(_ event: NSEvent) -> Bool {
        guard let find = mainFind else { return false }
        let flags = event.modifierFlags
        let key = PopupKeys.pageFindKey(
            keyCode: event.keyCode, characters: event.charactersIgnoringModifiers,
            command: flags.contains(.command), control: flags.contains(.control), option: flags.contains(.option), shift: flags.contains(.shift),
            finding: find.visible
        )
        if key != .find, !Self.focusIn("\(section).main", event.window) { return false }
        switch key {
        case .find: find.show()
        case .findNext: Task { await find.next() }
        case .findPrevious: Task { await find.previous() }
        case .closeFind:
            find.hide()
            router?.request("\(section).main")
        default: return false
        }
        return true
    }

    private static func focusIn(_ slot: String, _ window: NSWindow?) -> Bool {
        guard let window else { return false }
        let responder = window.firstResponder
        if responder == nil || responder === window || responder === window.contentView || responder === window.contentView?.superview { return true }
        return PaneMarker.holds(slot, responder)
    }

    private var mainWidth: CGFloat {
        let sidebar = store.sidebarSlot == nil || store.sidebarDrawer ? 0 : sidebarWidth
        return max(0, rowWidth - 2 * gap - sidebar)
    }

    private var asideTree: SDUINode? {
        store.slot(AgentsSection.asideSlot)?.tree
    }

    private var guidePaneShown: Bool {
        GuideTour.paneShown(shown: store.asideShown, aside: asideTree, main: Double(mainWidth))
    }

    private var columnLimit: CGFloat {
        rowWidth > 0 ? rowWidth / 2 : 640
    }

    private func columnWidth(limit: Double) -> CGFloat {
        CGFloat(ChatColumn.width(saved: store.columnWidth, limit: limit))
    }

    private var editorWidth: Double {
        CodeSection.editorWidth(row: Double(rowWidth), rail: 0, column: store.columnShown ? Double(columnWidth(limit: Double(columnLimit))) : nil)
    }

    private var reviewLayout: String? {
        guard rowWidth > 0, section == CodeSection.id, store.connected, store.hasSlot(CodeSection.reviewSlot) else { return nil }
        return CodeSection.reviewLayout(width: editorWidth)
    }

    private var voice: VoiceController? {
        guard app.voiceSettings.isOn else { return nil }
        return app.sessions.existing(store.workspaceID)?.voice
    }

    private var connection: ConnectionStatus {
        switch app.phase {
        case .ready: store.connected ? .connected : .connecting
        case .connecting: .connecting
        case .reconnecting(let attempt): .reconnecting(attempt: attempt)
        case .failed(let message): .failed(message)
        }
    }
}

private struct ScratchMarker: ViewModifier {
    let shown: Bool

    func body(content: Content) -> some View {
        content.background {
            if shown { Color.clear.testNode("shell.scratch", role: "screen") }
        }
    }
}
