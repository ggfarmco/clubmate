import AppKit
import SwiftUI

import ClubmateDocument
import ClubmateKit

private struct ReviewFit: Equatable {
    let root: String
    let layout: String
    let start: Int
}

struct WorkspaceLayout: View {
    let store: WindowShell
    let section: String
    @Binding var rowWidth: CGFloat

    @State private var lightsShown = false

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
        let gap = PaneGlass.gap
        let open = store.drawerOpen && sidebar != nil
        let covered = open && side == .left
        let bar = PageBar.sections.contains(store.front) ? PageBar(store: store, lights: !sidebarLeads && !fullScreen, sidebar: showSidebar != nil, plus: showSidebar != nil && !open) : nil
        let corner = bar == nil && !sidebarLeads && !covered && (!fullScreen || showSidebar != nil)
        VStack(spacing: 0) {
            panes(sidebar: drawer ? nil : sidebar, side: side, bar: bar)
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
                .frame(maxHeight: .infinity)
                .clipped()
                .overlay(alignment: .bottom) {
                    if let voice {
                        VoicePanel(voice: voice, inColumn: store.voiceColumnShown) { [app, store] session in app.revealSession(session, in: store.workspaceID) }
                            .frame(width: VoicePanel.width(row: rowWidth))
                            .padding(.bottom, theme.spacing.xl)
                    }
                }
            BottomBand(store: store, voice: voice, showSidebar: showSidebar)
        }
        .overlay(alignment: .topLeading) {
            if corner { CornerLights(shown: $lightsShown, lights: !fullScreen, showSidebar: showSidebar) }
        }
        .environment(\.paneGap, gap)
        .background(lightsAlign(inDrawer: drawer && sidebar != nil && side == .left, corner: corner, gap: gap))
        .overlay {
            ZStack(alignment: side == .left ? .leading : .trailing) {
                if drawer, let sidebar {
                    SidebarPane(store: store, slot: sidebar, side: side, lights: side == .left && !fullScreen, sent: { [store] event in
                        if SidebarDrawer.closes(event) { store.closeDrawer() }
                    }, hide: { [store] in Motion.disclose { store.toggleSidebar() } })
                    .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
                    .fixedSize(horizontal: true, vertical: false)
                    .compositingGroup()
                    .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
                    .testNode("sidebar.drawer", role: "drawer")
                    .transition(.move(edge: side == .left ? .leading : .trailing))
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: side == .left ? .leading : .trailing)
            .clipped()
            .padding(.bottom, DockModel.height)
        }
        .animation(Motion.disclosure, value: store.drawerOpen)
        .environment(\.voice, voice)
        .onChange(of: store.drawerOpen) { _, open in
            if open, let sidebar = store.sidebarSlot, router?.pending?.slot != sidebar { router?.request(sidebar) }
        }
        .modifier(AgentsKeysSink(focus: agentsFocus))
        .overlay(alignment: .bottomTrailing) {
            if let panes, panes.keysShown {
                PaneKeysCard(pane: panes.mode ?? sectionTitle.uppercased(), groups: PaneKeysHelp.groups(panes.pane, agents: section == AgentsSection.id, label: { ShortcutOverrides.shared.label($0, slot: panes.slot ?? "") })) { panes.keysShown = false }
                    .keyMonitor(active: true, gate: true) { event in
                        guard event.keyCode == 53 else { return false }
                        panes.keysShown = false
                        return true
                    }
            }
        }
        .onChange(of: reviewFit, initial: true) { _, fit in
            guard let fit else { return }
            Task { [store] in await store.fitReview(fit.root, layout: fit.layout) }
        }
        .onChange(of: section) { mainFind?.hide() }
        .onChange(of: app.voiceSettings.isOn) { _, on in
            if !on { app.sessions.existing(store.workspaceID)?.voice.cancel() }
        }
    }

    private func panes(sidebar: String?, side: SidebarSide, bar: PageBar?) -> some View {
        HStack(spacing: 0) {
            if let sidebar, side == .left {
                SidebarPane(store: store, slot: sidebar, side: .left, lights: !fullScreen, hide: { [store] in Motion.disclose { store.toggleSidebar() } })
                    .transition(.move(edge: .leading).combined(with: .opacity))
            }
            ScreenView(store: store, bar: bar)
                .environment(\.documentFind, mainFind)
                .modifier(PageFindKeys(store: store))
                .overlay(alignment: .top) {
                    if let failure = store.failure { BannerLabel(text: failure, edge: .bottom) }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            if let sidebar, side == .right {
                SidebarPane(store: store, slot: sidebar, side: .right, hide: { [store] in Motion.disclose { store.toggleSidebar() } })
                    .transition(.move(edge: .trailing).combined(with: .opacity))
            }
        }
    }

    private var showSidebar: (() -> Void)? {
        guard store.sidebarSlot == nil || store.sidebarDrawer, store.togglesSidebar else { return nil }
        return { [store] in Motion.disclose { store.toggleSidebar() } }
    }

    private var agentsFocus: AgentsFocus? {
        guard section == AgentsSection.id, let panes, let router else { return nil }
        return AgentsFocus(store: store, panes: panes, router: router, side: app.settings.sidebarSide, commands: app.commands(in: store.workspaceID))
    }

    private func lightsAlign(inDrawer: Bool, corner: Bool, gap: CGFloat) -> LightsAlign {
        if corner { return LightsAlign(center: gap + theme.pageHeader / 2, lead: gap, hidden: !lightsShown) }
        if inDrawer { return LightsAlign(center: theme.pageHeader / 2, lead: 0) }
        return LightsAlign(center: gap + theme.pageHeader / 2, lead: gap)
    }

    private var reviewFit: ReviewFit? {
        guard rowWidth > 0, store.connected, store.isLocal, let root = store.screens.nvimRoot else { return nil }
        return ReviewFit(root: root, layout: CodeSection.reviewLayout(width: Double(rowWidth)), start: store.editorsStarts)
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

    private var voice: VoiceController? {
        guard app.voiceSettings.isOn, store.isLocal else { return nil }
        return app.sessions.existing(store.workspaceID)?.voice
    }
}

private struct BottomBand: View {
    let store: WindowShell
    let voice: VoiceController?
    let showSidebar: (() -> Void)?

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme
    @Environment(\.paneFocus) private var panes
    @Environment(\.workspaceWindow) private var windowID
    @Environment(\.openSettings) private var openSettings

    var body: some View {
        GeometryReader { geo in
            HStack(spacing: 0) {
                DockBand(store: store, width: CGFloat(FooterFit.dock(footer: Double(geo.size.width))))
                status
            }
        }
        .frame(height: DockModel.height)
        .transaction(value: store.sidebarSlot) { $0.animation = nil }
    }

    private var status: some View {
        let listHidden = showSidebar != nil && store.sidebarSlot == nil
        return StatusBar(
            store: store, voice: voice, connection: connection, limits: app.limits(first: store.workspaceID), limitsShown: limitsShown, awake: app.awake,
            whichKey: panes?.whichKey, note: panes?.note, mode: panes?.mode,
            label: store.sections.first { $0.id == store.front }?.title ?? "",
            plus: listHidden && !PageBar.sections.contains(store.front),
            name: listHidden ? name : nil,
            bell: store.sidebarSlot == nil,
            needsCount: needsShown ? needYou : 0,
            newFolders: app.newFolders(store.workspaceID).map { URL(fileURLWithPath: $0.path).lastPathComponent },
            slotShown: store.slot(statusSlot).map { $0.tree.type != "stack" || !$0.tree.children.isEmpty } ?? false,
            queued: app.hosts.queue(store.workspaceID), online: host?.online ?? false, problem: problem
        ) { [app, windowID] kind in
            app.showLinkPanel(kind, in: windowID)
        } limitsPanel: { [app, store] in
            UsagePanel(workspace: store.workspaceID)
        } retry: { [app, store] in
            app.retry(store.workspaceID)
        } showFolders: { [app, store] in
            app.showSettings(foldersOf: store.workspaceID)
        } seenFolders: { [app, store] in
            app.markFoldersSeen(store.workspaceID)
        } awakeSettings: { [app, openSettings] in
            app.settingsNavigator.show(.awake)
            openSettings()
        } openSession: { [app, store] session, workspace in
            app.revealSession(session, in: workspace.isEmpty ? store.workspaceID : workspace)
        } decide: { [store] in
            store.decide()
        } slot: {
            SlotPane(store: store, slot: statusSlot, paneTheme: theme.scaled(theme.uiSize - 1))
        }
    }

    private var name: StatusName? {
        guard let activity = store.activity else { return nil }
        switch ActivityID.kind(of: activity) {
        case .session, .page: return nil
        case .nvim: return ActivityID.nvimRoot(of: activity).map { StatusName(icon: "arrow.triangle.branch", text: store.worktreeName($0)) }
        case .terminal: return StatusName(icon: "apple.terminal", text: store.title(of: activity))
        }
    }

    private var statusSlot: String {
        "\(store.place == .sidebar ? store.screens.tree : store.front).status"
    }

    private var needYou: Int {
        app.notifications.agents[store.workspaceID]?.needYou ?? 0
    }

    private var needsShown: Bool {
        StatusLine.needsShown(sidebar: store.sidebarSlot.flatMap(store.slot)?.tree, count: needYou, passed: store.needsPassed)
    }

    private var host: ClientHost? { app.hosts.host(store.workspaceID) }

    private var limitsShown: Binding<Bool> {
        Binding { [app, windowID] in windowID.map { app.linkPanel.kind(in: $0) == .limits } ?? false } set: { [app, windowID] shown in
            guard let windowID else { return }
            if shown { app.linkPanel.show(.limits, in: windowID) } else if app.linkPanel.kind(in: windowID) == .limits { app.linkPanel.close() }
        }
    }

    /// What the bar says about the line: the loss of another computer is not a trouble of the core of this Mac.
    private var problem: String? {
        guard let host else { return nil }
        if host.remote != nil { return host.connection.status.line }
        return host.switchFailure == nil ? nil : "text not saved"
    }

    private var connection: ConnectionStatus {
        if let host, host.remote != nil { return !host.online ? .reconnecting(attempt: 0) : store.connected ? .connected : .connecting }
        if let failure = app.client.switchFailure { return .failed(failure) }
        return switch app.phase {
        case .ready where !app.client.online: .reconnecting(attempt: 0)
        case .ready: store.connected ? .connected : .connecting
        case .connecting: .connecting
        case .reconnecting(let attempt): .reconnecting(attempt: attempt)
        case .failed(let message): .failed(message)
        }
    }
}

private struct DockBand: View {
    let store: WindowShell
    let width: CGFloat

    @Environment(AppModel.self) private var app
    @Environment(WindowRouter.self) private var windows
    @Environment(WorkspaceActions.self) private var actions

    var body: some View {
        Dock(
            plugins: store.dockPlugins,
            dock: store.dock,
            picked: store.front,
            attention: Set(store.sectionNeeds.keys).union(needYou > 0 ? [AgentNotifier.section] : []),
            width: width,
            workspace: dockWorkspace,
            pick: { [store] id in store.pickDock(id) },
            update: { [store] in store.dock = $0 },
            act: act
        )
        .background(alignment: .leading) {
            TerminalListAnchor(store: store).frame(width: DockModel.switcher)
        }
    }

    private func act(_ action: DockWorkspace.Action) {
        guard let window = windows.window(holding: store.workspaceID) else { return }
        switch action {
        case .home: actions.openHome(in: window)
        case .start: store.show(AgentsSection.startActivity)
        case .open(let id): windows.activate(id, in: window)
        case .all: windows.toggleSwitcher(in: window)
        case .new: actions.openFolder(in: window)
        case .settings: app.showSettings(ofWorkspace: store.workspaceID)
        }
    }

    private var dockWorkspace: DockWorkspace {
        let open = windows.window(holding: store.workspaceID).flatMap { windows.window($0)?.workspaces } ?? []
        let others = open.filter { $0 != store.workspaceID }
        let remote = app.remoteDevices.status
        return DockWorkspace(
            name: app.placeName(store.workspaceID) ?? "",
            remote: !WorkspaceKey(store.workspaceID).isLocal,
            unread: others.reduce(0) { $0 + app.notifications.count($1) },
            dot: WorkspaceKey(store.workspaceID).isLocal && remote?.titleDot == true ? remote?.computer?.colour ?? "" : nil,
            open: open.filter { app.workspace($0)?.home != true }.map { id in
                let tally = app.notifications.agents[id]
                return DockWorkspace.Open(id: id, name: app.placeName(id) ?? id, needYou: tally?.needYou ?? 0, running: tally?.active ?? 0, current: id == store.workspaceID)
            }
        )
    }

    private var needYou: Int {
        app.notifications.agents[store.workspaceID]?.needYouOwn ?? 0
    }
}

private struct PageFindKeys: ViewModifier {
    let store: WindowShell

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
        guard session.popup == nil || session.popupPoppedOut || session.popupHidden else { return false }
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
        store.activity.flatMap(store.viewSlot(of:))
    }
}
