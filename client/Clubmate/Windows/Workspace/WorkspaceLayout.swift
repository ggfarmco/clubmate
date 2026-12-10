import AppKit
import SwiftUI

import ClubmateDocument
import ClubmateKit

struct WorkspaceLayout: View {
    let store: WorkspaceUIStore
    let section: String
    @Binding var rowWidth: CGFloat

    @State private var sidebarLive: CGFloat = 0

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
        let drawer = store.sidebarDrawer
        let gap = gap
        VStack(spacing: 0) {
            panes(sidebar: drawer ? nil : sidebar, side: side)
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
                    if store.isOpen(CodeSection.reviewSlot) {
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
            BottomBand(store: store, sidebarWidth: sidebarWidth, gap: gap, voice: voice)
        }
        .environment(\.paneGap, gap)
        .background(lightsAlign(inDrawer: drawer && sidebar != nil && side == .left, gap: gap))
        .overlay(alignment: side == .left ? .leading : .trailing) {
            if drawer, let sidebar {
                VStack(spacing: 0) {
                    SidebarPane(store: store, slot: sidebar, side: side, lights: side == .left && !fullScreen) { [store] event in
                        if SidebarDrawer.closes(event) { store.closeDrawer() }
                    }
                    DockBand(store: store, width: sidebarWidth)
                        .overlay(alignment: .top) { theme.border.frame(height: 1) }
                        .background(theme.surface1, ignoresSafeAreaEdges: [])
                }
                .fixedSize(horizontal: true, vertical: false)
                .compositingGroup()
                .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
                .testNode("sidebar.drawer", role: "drawer")
                .transition(.move(edge: side == .left ? .leading : .trailing))
            }
        }
        .animation(Motion.disclosure, value: store.drawerOpen)
        .environment(\.voice, voice)
        .onChange(of: store.drawerOpen) { _, open in
            if open, let sidebar = store.sidebarSlot, router?.pending?.slot != sidebar { router?.request(sidebar) }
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

    private func panes(sidebar: String?, side: SidebarSide) -> some View {
        HStack(spacing: 0) {
            if let sidebar, side == .left {
                SidebarPane(store: store, slot: sidebar, side: .left, lights: !fullScreen, hide: { [store] in Motion.disclose { store.toggleSidebar() } })
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { sidebarLive = $0 }
                    .transition(.move(edge: .leading).combined(with: .opacity))
            }
            VStack(spacing: gap) {
                TabBar(store: store, lights: !sidebarLeads && !fullScreen, showSidebar: showSidebar) { [session] note in session?.flash(note) }
                LayoutView(store: store) { [session] note in session?.flash(note) }
                    .environment(\.documentFind, mainFind)
                    .modifier(PageFindKeys(store: store))
                    .overlay(alignment: .top) {
                        if let failure = store.failure { BannerLabel(text: failure, edge: .bottom) }
                    }
                    .frame(maxHeight: .infinity)
            }
            .frame(maxWidth: .infinity)
            if let sidebar, side == .right {
                SidebarPane(store: store, slot: sidebar, side: .right, hide: { [store] in Motion.disclose { store.toggleSidebar() } })
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { sidebarLive = $0 }
                    .transition(.move(edge: .trailing).combined(with: .opacity))
            }
        }
    }

    private var session: WorkspaceSession? {
        app.sessions.existing(store.workspaceID)
    }

    private var showSidebar: (() -> Void)? {
        guard store.sidebarSlot == nil || store.sidebarDrawer, store.togglesSidebar else { return nil }
        return { [store] in Motion.disclose { store.toggleSidebar() } }
    }

    private var agentsFocus: AgentsFocus? {
        guard section == AgentsSection.id, let panes, let router else { return nil }
        return AgentsFocus(store: store, panes: panes, router: router, side: app.settings.sidebarSide, commands: app.commands)
    }

    private var gap: CGFloat {
        store.narrow ? 0 : PaneGlass.gap
    }

    private var sidebarWidth: CGFloat {
        store.sidebarSlot != nil && !store.sidebarDrawer && sidebarLive > 0 ? sidebarLive : CGFloat(store.sidebarWidth ?? SidebarPane.defaultWidth)
    }

    private func lightsAlign(inDrawer: Bool, gap: CGFloat) -> LightsAlign {
        if inDrawer { return LightsAlign(center: theme.header / 2, lead: 0) }
        return LightsAlign(center: gap + (sidebarLeads ? theme.header : TabBar.height) / 2, lead: gap)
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

    private var reviewLayout: String? {
        guard rowWidth > 0, store.connected, store.hasSlot(CodeSection.reviewSlot) else { return nil }
        return CodeSection.reviewLayout(width: Double(rowWidth))
    }

    private var voice: VoiceController? {
        guard app.voiceSettings.isOn else { return nil }
        return app.sessions.existing(store.workspaceID)?.voice
    }
}

private struct BottomBand: View {
    let store: WorkspaceUIStore
    let sidebarWidth: CGFloat
    let gap: CGFloat
    let voice: VoiceController?

    @Environment(AppModel.self) private var app
    @Environment(WindowRouter.self) private var windows
    @Environment(\.theme) private var theme
    @Environment(\.paneFocus) private var panes
    @Environment(\.openSettings) private var openSettings

    var body: some View {
        let side = app.settings.sidebarSide
        HStack(spacing: 0) {
            if dockInBand, side == .left {
                DockBand(store: store, width: sidebarWidth + gap)
            }
            StatusBar(
                voice: voice, connection: connection, usage: app.usage.usage, awake: app.awake,
                whichKey: panes?.whichKey, note: panes?.note, mode: panes?.mode,
                bell: store.sidebarSlot == nil,
                needs: needsShown ? StatusLine.needs(sidebar: store.slot(AgentsSection.sidebarSlot)?.tree) : [],
                needsCount: needsShown ? needYou : 0,
                newFolders: app.newFolders(store.workspaceID).map { URL(fileURLWithPath: $0.path).lastPathComponent },
                showFolders: { [panes] in panes?.foldersShown = true },
                seenFolders: { [app, store] in app.markFoldersSeen(store.workspaceID) },
                pairPhone: pairPhone,
                slotShown: store.slot(statusSlot).map { $0.tree.type != "stack" || !$0.tree.children.isEmpty } ?? false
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
                DockBand(store: store, width: sidebarWidth + gap)
            }
        }
        .frame(height: DockModel.height)
        .background(alignment: side == .left ? .topLeading : .topTrailing) {
            Color.clear.frame(width: DockModel.folders, height: 1)
                .folderList(FolderList(store.slot(AgentsSection.foldersSlot)?.tree), store: store, here: store.sidebarDrawer && store.sidebarSlot == nil)
        }
        .background(store.narrow ? theme.surface1 : .clear, ignoresSafeAreaEdges: [])
        .overlay(alignment: .top) {
            theme.border.frame(height: 1).opacity(store.narrow ? 1 : 0)
        }
    }

    private var pairPhone: (() -> Void)? {
        guard app.remoteDevices.status?.companion?.state == .dismissed, let window = windows.window(holding: store.workspaceID) else { return nil }
        return { [app] in Task { await app.remoteDevices.pair(in: window) } }
    }

    private var dockInBand: Bool {
        !store.sidebarDrawer
    }

    private var statusSlot: String {
        "\(StatusLine.keysPlugin(place: store.place, picked: store.pickedPlugin, keysActivity: store.container.active.keysPart?.activity)).status"
    }

    private var needYou: Int {
        app.notifications.agents[store.workspaceID]?.needYou ?? 0
    }

    private var needsShown: Bool {
        StatusLine.needsShown(sidebarOnScreen: store.sidebarSlot != nil, count: needYou)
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

private struct DockBand: View {
    let store: WorkspaceUIStore
    let width: CGFloat

    @Environment(AppModel.self) private var app
    @Environment(WindowRouter.self) private var windows

    var body: some View {
        Dock(
            plugins: store.dockPlugins,
            dock: store.dock,
            picked: store.selectedSection,
            attention: Set(store.sectionNeeds.keys).union(needYou > 0 ? [AgentNotifier.section] : []),
            width: width,
            workspace: dockWorkspace,
            folders: FolderList(store.slot(AgentsSection.foldersSlot)?.tree).map { FolderButton(list: $0, store: store) },
            pick: { [app, store] id in
                guard let index = store.dockPlugins.firstIndex(where: { $0.id == id }) else { return }
                app.sessions.existing(store.workspaceID)?.pickDock(index + 1, plugins: store.dockPlugins.map(\.id))
            },
            update: { [store] in store.dock = $0 },
            switcher: { [windows, store] in windows.window(holding: store.workspaceID).map(windows.toggleSwitcher) }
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

    private var needYou: Int {
        app.notifications.agents[store.workspaceID]?.needYou ?? 0
    }
}

private struct PageFindKeys: ViewModifier {
    let store: WorkspaceUIStore

    @Environment(AppModel.self) private var app
    @Environment(\.focusRouter) private var router

    func body(content: Content) -> some View {
        content.keyMonitor(active: pageFindActive, handle: handlePageFind)
    }

    private var mainFind: DocumentFind? {
        app.sessions.existing(store.workspaceID)?.mainFind
    }

    private var pageFindActive: Bool {
        guard let session = app.sessions.existing(store.workspaceID), session.overlay == nil else { return false }
        guard store.popup == nil || session.popupPoppedOut || session.popupHidden else { return false }
        return keysSlot.flatMap { store.slot($0)?.tree.hasPageDocument } == true
    }

    private func handlePageFind(_ event: NSEvent) -> Bool {
        guard let find = mainFind else { return false }
        let flags = event.modifierFlags
        let key = PopupKeys.pageFindKey(
            keyCode: event.keyCode, characters: event.charactersIgnoringModifiers,
            command: flags.contains(.command), control: flags.contains(.control), option: flags.contains(.option), shift: flags.contains(.shift),
            finding: find.visible
        )
        guard let slot = keysSlot else { return false }
        if key != .find, !Self.focusIn(slot, event.window) { return false }
        switch key {
        case .find: find.show()
        case .findNext: Task { await find.next() }
        case .findPrevious: Task { await find.previous() }
        case .closeFind:
            find.hide()
            router?.request(slot)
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

    private var keysSlot: String? {
        store.container.active.keysPart.flatMap { $0.activity.flatMap(store.viewSlot(of:)) }
    }
}
