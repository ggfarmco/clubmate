import SwiftUI

import ClubmateKit

struct WorkspaceView: View {
    let session: WorkspaceSession
    let windowID: String

    @Environment(AppModel.self) private var app
    @Environment(WindowRouter.self) private var windows
    @Environment(WorkspaceActions.self) private var actions
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.openSettings) private var openSettings
    @State private var factoryViews = FactoryViews()
    @State private var focus = FocusRouter()
    @State private var rowWidth: CGFloat = 0
    @State private var handOver: StartupHandOver
    @State private var watch = StartupWatch()

    init(session: WorkspaceSession, windowID: String) {
        self.session = session
        self.windowID = windowID
        _handOver = State(initialValue: StartupHandOver(skeleton: !session.ready))
    }

    var body: some View {
        content
            .testSurfaces()
            .slotPopup(session)
            .background { VisibleSlotsWatch(store: session.store) { [app] in app.notifications.focusChanged() } }
            .background {
                if let screens = app.client.screens(""), screens.reviewOwner == session.workspaceID {
                    SectionSheet(screens: screens, slot: CodeSection.reviewSlot)
                }
            }
            .environment(factoryViews)
            .environment(\.surfaceDeck, session.deck)
            .environment(\.focusRouter, focus)
            .environment(\.paneFocus, session.panes)
            .environment(\.sidebarSide, app.settings.sidebarSide)
            .environment(\.openPage) { [app] in app.openPage($0) }
            .environment(\.filePicker, FilePicker { [session] target in session.pickFile(target) })
            .environment(\.sduiClientAction, ClientAction(key: "window/\(windowID)") { [app, windowID] action in
                guard action == SDUIClientAction.pairDevice else { return false }
                Task { await app.remoteDevices.pair(in: windowID) }
                return true
            })
            .environment(\.sduiMenuClientAction) { [app, actions, session] action, item in
                if [SDUIClientAction.switchBranch, SDUIClientAction.newWorktree, SDUIClientAction.addFolder].contains(action), !session.worksHere("Folders and branches") { return true }
                switch action {
                case SDUIClientAction.switchBranch: session.chooseBranch(repo: RowSplit.worktree(item))
                case SDUIClientAction.newWorktree:
                    guard let repo = RowSplit.worktree(item) else { return false }
                    session.newWorktree(repo: repo)
                case SDUIClientAction.addFolder: actions.addFolder(to: session.workspaceID)
                case SDUIClientAction.manageFolders: app.showSettings(foldersOf: session.workspaceID)
                case SDUIClientAction.quitNvim: session.quitNvim(ActivityID.nvim(root: item))
                default: return false
                }
                return true
            }
            .overlay(alignment: .bottom) {
                if let previous = CrashNotice.shared.previous {
                    CrashNoticeBar(previous: previous) { [app, session] in
                        CrashNotice.shared.send(client: app.supervisor.client, workspaceID: AppModel.here(session.workspaceID)) { session.banner.show($0) }
                    } dismiss: {
                        CrashNotice.shared.previous = nil
                    }
                }
            }
            .graphStage(lights: true)
            .eventBanner(session.banner)
            .commandPalette(session, make: paletteModel, run: choose)
            .testPresenter("palette", palettePresented)
            .captureField(session)
            .testPresenter("capture", capturePresented)
            .filePicker(session)
            .fuzzyPicker(session)
            .focusedSceneValue(\.workspaceSession, session)
            .task(id: watching) {
                guard watching else { return }
                await watch.run()
            }
            .background { WorkspaceWatch(session: session, focus: focus, handOver: handOver) }
    }

    private var content: some View {
        ZStack {
            WorkspaceBody(session: session, rowWidth: $rowWidth)
            if let placeholder {
                EmptyNodeView(text: placeholder)
            }
            if handOver.skeleton, placeholder == nil {
                StartupSkeleton(record: session.launchRecord, selected: session.launchSection, note: watch.label(app.startWait), showsLog: watch.showsLog, failure: startFailure) { [session] section in
                    session.selectSection(section)
                }
                .allowsHitTesting(!session.ready)
                .transition(.opacity)
            }
        }
    }

    private var placeholder: String? {
        guard !session.ready else { return nil }
        if let store = session.store {
            if let failure = store.failure { return failure }
            if store.connected, store.sections.isEmpty { return "No plugins provide sections" }
        }
        return nil
    }

    private var startFailure: String? {
        session.ready ? nil : app.startFailure
    }

    private var watching: Bool {
        !session.ready && startFailure == nil
    }

    private var palettePresented: Binding<Bool> {
        Binding { [session] in session.overlay == .palette } set: { [session] shown in
            if shown { session.overlay = .palette } else { session.close(.palette) }
        }
    }

    private var capturePresented: Binding<Bool> {
        Binding { [session] in session.overlay == .capture } set: { [session] shown in
            if shown { session.overlay = .capture } else { session.close(.capture) }
        }
    }

    private func paletteModel() -> PaletteModel {
        let entries = paletteEntries()
        let names = session.store?.paletteNames ?? PaletteNames { _ in [] }
        let context = session.store?.paletteContext(entries, doc: session.screens?.doc?.params["path"]) ?? PaletteContext(commands: entries, kinds: [])
        // A path of another computer says nothing on this disk.
        return session.isLocal ? PaletteModel(names: names, context: context) : PaletteModel(names: names, context: context, exists: { _ in true })
    }

    private func choose(_ choice: PaletteChoice) {
        let store = session.store
        switch choice {
        case .command(let entry):
            store?.recordCommand(entry.id)
            if let action = PaletteAction(entryID: entry.id) { perform(action) }
        case .thing(let thing) where thing.kind == .doc:
            thing.path.map(session.openDoc)
        case .thing(let thing):
            store?.show(thing)
        case .search(let text):
            Task { await store?.searchSessions(text) }
        }
    }

    private func paletteEntries() -> [PaletteEntry] {
        let workspaces = (windows.window(windowID)?.workspaces ?? []).map { PaletteWorkspace(id: $0, name: app.placeName($0) ?? $0, home: app.workspace($0)?.home == true) }
        let sections = app.settings.ordered(session.store?.sections ?? [])
        let entries = CommandPalette.entries(commands: commands, sections: sections, sidebar: session.store?.togglesSidebar == true, chat: session.store?.chatSlot != nil, hideChat: false, materials: materials != nil, workspaces: workspaces, active: session.workspaceID, worktrees: session.worktrees.worktrees, editors: app.editors.state?.commands ?? [], keys: session.store?.dockKeys, folders: paletteFolders, foldersList: FolderList(session.store?.slot(AgentsSection.foldersSlot)?.tree) != nil, rows: PaletteWorktree.rows(in: session.store?.slot(AgentsSection.sidebarSlot)?.tree), running: running, session: sessionHeader?.node, pluginKeys: newKey.merging(awayWords) { key, _ in key }, label: ShortcutOverrides.shared.label)
        return session.isLocal ? entries : entries.filter { PaletteAction(entryID: $0.id)?.needsThisMac != true }
    }

    private var commands: [Command] { app.commands(in: session.workspaceID) }

    private var headers: [(slot: String, node: SDUINode)] {
        guard let store = session.store else { return [] }
        return [store.activity.flatMap(store.viewSlot(of:)), store.columnSlot].compactMap { slot in
            slot.flatMap { slot in store.slot(slot)?.tree.leadingHeader.map { (slot, $0) } }
        }
    }

    private var materials: String? { headers.lazy.compactMap(\.node.headerMaterials?.session).first }

    private var sessionHeader: (slot: String, node: SDUINode)? { headers.first { $0.node.headerMaterials != nil } }

    private func chooseInSession(_ id: String) {
        guard let store = session.store, let header = sessionHeader, let item = header.node.id, let entry = CommandPalette.sessionMenu(header.node).first(where: { $0.entry.id == id })?.entry else { return }
        SDUIDispatch(slot: header.slot, workspaceID: session.workspaceID, sink: { [store] in await store.send($0) }, banner: session.banner).choose(entry, item: item, in: header.node)
    }

    private var awayWords: [String: String] {
        guard let words = session.store?.activities[AgentsSection.awayActivity]?.word, !words.isEmpty else { return [:] }
        return [AgentsSection.awayCommand: words]
    }

    private var newKey: [String: String] {
        guard let store = session.store, let key = ShortcutOverrides.shared.label(AppShortcuts.new) else { return [:] }
        let target = store.newTarget
        guard target != .session, let command = CommandInvocation.new(target, commands: commands) else { return [:] }
        return [command.id: key]
    }

    private var running: PaletteRunning {
        guard let store = session.store else { return PaletteRunning() }
        let nvims = store.activities.values.filter { $0.kind == .nvim && $0.state == .running }.sorted { $0.title < $1.title }.map { PaletteRunning.Thing(id: $0.id, name: $0.title) }
        let terminals = store.terminals.filter { !$0.exited }.map { PaletteRunning.Thing(id: $0.id, name: $0.title) }
        return PaletteRunning(nvims: nvims, terminals: terminals)
    }

    private var paletteFolders: [PaletteFolder] {
        // The paths of another computer mean nothing on this disk.
        guard session.isLocal else { return [] }
        return (app.workspace(session.workspaceID)?.folders ?? []).filter { !$0.missing }.map {
            PaletteFolder(path: $0.path, repo: FileManager.default.fileExists(atPath: ($0.path as NSString).appendingPathComponent(".git")))
        }
    }

    private func perform(_ action: PaletteAction) {
        switch action {
        case .command(let id): session.runConfirmed(id, commands: commands)
        case .section(let id): session.store?.select(id)
        case .toggleSidebar: Motion.disclose { session.store?.toggleSidebar() }
        case .toggleChat: session.store?.toggleChat()
        case .hideChat: session.store?.hideChat()
        case .openFolder: actions.openFolder(in: windowID)
        case .openHome: actions.openHome(in: windowID)
        case .newHomeTerminal: actions.newHomeTerminal(in: windowID)
        case .renameWorkspace: actions.rename(session.workspaceID)
        case .closeWorkspace: windows.closeWorkspace(session.workspaceID, in: windowID)
        case .removeWorkspace: actions.remove(session.workspaceID)
        case .moveWorkspaceToNewWindow: windows.moveToNewWindow(session.workspaceID)
        case .switchWorkspace(let id): windows.activate(id, in: windowID)
        case .switchBranch: session.chooseBranch(repo: nil)
        case .addFolder: actions.addFolder(to: session.workspaceID)
        case .showFolders: app.showSettings(foldersOf: session.workspaceID)
        case .newWorktree: session.newWorktree(chooseFolder: true)
        case .removeWorktree: session.chooseWorktreeToRemove()
        case .openDoc: session.chooseDoc()
        case .pairDevice: Task { [app, windowID] in await app.remoteDevices.pair(in: windowID) }
        case .capture: session.quickField()
        case .materials: MaterialsShown.shared.session = materials
        case .checkConnection: app.showLinkPanel(.check, in: windowID)
        case .usageLimits: app.showLinkPanel(.limits, in: windowID)
        case .queued: app.showLinkPanel(.queue, in: windowID)
        case .editor(let id): runEditor(id)
        case .folder(let action, let path): session.folderAction(action, path)
        case .quitNvim(let activity): session.quitNvim(activity)
        case .closeTerminal(let id): session.closeTerminal(TerminalsSection.close(id))
        case .session(let id): chooseInSession(id)
        }
    }

    private func runEditor(_ id: String) {
        let switches: [String: (String, Bool)] = ["nvim-on": (EditorState.neovim, true), "nvim-off": (EditorState.neovim, false)]
        guard let (plugin, on) = switches[id] else {
            app.settingsNavigator.show(.neovim)
            openSettings()
            return
        }
        let editors = app.editors, store = session.store, banner = session.banner
        Task {
            if let error = await editors.set(plugin, on: on) {
                banner.show(error)
                return
            }
            guard on, let store else { return }
            await store.reloadSections()
            _ = store.select(plugin)
        }
    }
}

private struct WorkspaceBody: View {
    let session: WorkspaceSession
    @Binding var rowWidth: CGFloat

    @Environment(AppModel.self) private var app

    var body: some View {
        if let store = session.store, store.selectedSection != nil {
            WorkspaceLayout(store: store, section: store.front, rowWidth: $rowWidth)
                .agentsSessionKeys(active: store.front == AgentsSection.id) { [session, app] in
                    session.show(AgentsSection.last(section: AgentsSection.id, commands: app.commands(in: session.workspaceID)))
                }
                .keyHints()
        }
    }
}

private struct WorkspaceWatch: View {
    let session: WorkspaceSession
    let focus: FocusRouter
    let handOver: StartupHandOver

    @Environment(AppModel.self) private var app
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private static let sidebarSuffix = ".sidebar"

    private struct SidebarKey: Equatable {
        let section: String
        let hidden: Bool
    }

    private var sidebarKey: SidebarKey? {
        guard let store = session.store, let section = store.selectedSection else { return nil }
        return SidebarKey(section: section, hidden: store.sidebarSlot == nil)
    }

    private var panesPending: Bool {
        guard let store = session.store else { return false }
        return [store.sidebarSlot, store.activity.flatMap(store.viewSlot(of:)), store.columnSlot].compactMap(\.self).contains { store.launchKind($0) != nil }
    }

    var body: some View {
        Color.clear
            .onAppear {
                Speed.launch?.shows { [weak session] in session?.speedContent ?? .gone }
                session.focusSettled = { [weak focus] in focus?.pending == nil }
            }
            .onChange(of: session.store?.focusRequest) { _, request in
                guard let request, !request.slot.isEmpty else { return }
                session.closeOverlay()
                if request.slot.hasSuffix(Self.sidebarSuffix) {
                    session.store?.revealSidebar(String(request.slot.dropLast(Self.sidebarSuffix.count)))
                }
                focus.request(request.field ? request.slot + SidebarField.suffix : request.slot, node: request.node)
            }
            .onChange(of: session.store?.connected, initial: true) { _, connected in
                guard connected == true else { return }
                if session.isLocal { Task { await session.worktrees.load(retrying: true) } }
                Task { [app, session] in await app.notifications.tally(session.workspaceID) }
            }
            .onChange(of: app.workspace(session.workspaceID)) {
                if session.isLocal { Task { await session.worktrees.load(retrying: true) } }
            }
            .task(id: session.ready) {
                guard session.ready else { return }
                if panesPending { try? await Task.sleep(for: StartupHandOver.group) }
                handOver.finish(reduceMotion: reduceMotion)
            }
            .onChange(of: panesPending) { _, pending in
                if session.ready, !pending { handOver.finish(reduceMotion: reduceMotion) }
            }
            .onChange(of: session.store?.front) { old, _ in
                if session.overlay != .capture || old?.isEmpty == false { session.closeOverlay() }
                app.notifications.focusChanged()
            }
            .onChange(of: session.store?.mainFocus, initial: true) { _, slot in
                focus.main = slot
                focus.mainSlot = { [weak session] in session?.store?.mainFocus }
                app.notifications.focusChanged()
            }
            .onChange(of: session.store?.screens) {
                session.store?.claimWanted()
            }
            .onChange(of: sidebarKey) { old, new in
                guard let new, new.hidden, old?.section == new.section, old?.hidden == false, let store = session.store, !store.narrow else { return }
                if store.screens.place == .sidebar { store.focus(.main) }
            }
    }
}

private struct VisibleSlotsWatch: View {
    let store: WindowShell?
    let changed: () -> Void

    private var revs: [Int64?] {
        [store?.sidebarSlot, store?.activity.flatMap { store?.viewSlot(of: $0) }, store?.columnSlot].map { slot in slot.flatMap { store?.slot($0)?.rev } }
    }

    var body: some View {
        Color.clear.onChange(of: revs) { changed() }
    }
}
