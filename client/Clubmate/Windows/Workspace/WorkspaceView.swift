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
            .environment(\.surfaceDeck, session.deck)
            .environment(\.webViewDeck, session.webDeck)
            .environment(\.focusRouter, focus)
            .environment(\.paneFocus, session.panes)
            .environment(\.sidebarSide, app.settings.sidebarSide)
            .environment(\.filePicker, FilePicker { [session] target in session.pickFile(target) })
            .environment(\.sduiClientAction, ClientAction(key: "window/\(windowID)") { [app, windowID] action in
                guard action == SDUIClientAction.pairDevice else { return false }
                Task { await app.remoteDevices.pair(in: windowID) }
                return true
            })
            .environment(\.sduiMenuClientAction) { [actions, session] action, item in
                switch action {
                case SDUIClientAction.switchBranch: session.chooseBranch(repo: RowSplit.worktree(item))
                case SDUIClientAction.newWorktree:
                    guard let repo = RowSplit.worktree(item) else { return false }
                    session.newWorktree(repo: repo)
                case SDUIClientAction.addFolder: actions.addFolder(to: session.workspaceID)
                case SDUIClientAction.quitNvim: session.quitNvim(ActivityID.nvim(root: item))
                default: return false
                }
                return true
            }
            .eventBanner(session.banner)
            .commandPalette(session, entries: paletteEntries, run: perform)
            .testPresenter("palette", palettePresented)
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

    private func paletteEntries() -> [PaletteEntry] {
        let workspaces = (windows.window(windowID)?.workspaces ?? []).map { PaletteWorkspace(id: $0, name: app.workspace($0)?.name ?? $0, home: app.workspace($0)?.home == true) }
        let sections = app.settings.ordered(session.store?.sections ?? [])
        return CommandPalette.entries(commands: app.commands, sections: sections, sidebar: session.store?.togglesSidebar == true, chat: session.store?.togglesChat == true, hideChat: false, workspaces: workspaces, active: session.workspaceID, worktrees: session.worktrees.worktrees, editors: app.editors.state?.commands ?? [], keys: session.store?.dockKeys, folders: paletteFolders, foldersList: FolderList(session.store?.slot(AgentsSection.foldersSlot)?.tree) != nil, rows: PaletteWorktree.rows(in: session.store?.slot(AgentsSection.sidebarSlot)?.tree), parts: paletteParts)
    }

    private var paletteParts: PaletteParts {
        guard let store = session.store else { return PaletteParts() }
        let nvims = store.activities.values.filter { $0.kind == .nvim && $0.state == .running }.sorted { $0.title < $1.title }.map { PaletteParts.Thing(id: $0.id, name: $0.title) }
        let terminals = store.terminals.filter { !$0.exited }.map { PaletteParts.Thing(id: $0.id, name: $0.title) }
        let close = store.container.active.keysPart.map { _ in ShortcutOverrides.shared.label(AppShortcuts.close) ?? "⌘W" }
        return PaletteParts(close: close, nvims: nvims, terminals: terminals)
    }

    private var paletteFolders: [PaletteFolder] {
        (app.workspace(session.workspaceID)?.folders ?? []).filter { !$0.missing }.map {
            PaletteFolder(path: $0.path, repo: FileManager.default.fileExists(atPath: ($0.path as NSString).appendingPathComponent(".git")))
        }
    }

    private func perform(_ action: PaletteAction) {
        switch action {
        case .command(let id): session.runConfirmed(id, commands: app.commands)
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
        case .showFolders: session.panes.foldersShown = true
        case .newWorktree: session.newWorktree(chooseFolder: true)
        case .removeWorktree: session.chooseWorktreeToRemove()
        case .openDoc: session.chooseDoc()
        case .pairDevice: Task { [app, windowID] in await app.remoteDevices.pair(in: windowID) }
        case .editor(let id): runEditor(id)
        case .folder(let action, let path): session.folderAction(action, path)
        case .closePart: session.flash(session.store?.closePart())
        case .quitNvim(let activity): session.quitNvim(activity)
        case .closeTerminal(let id):
            let activity = ActivityID.terminal(id)
            session.closeTerminal(TerminalsSection.close(id), ending: session.store?.container.active.holder(of: activity).map { (activity, $0.id) })
        }
    }

    private func runEditor(_ id: String) {
        let switches: [String: (String, Bool)] = ["vscode-on": (EditorState.vscode, true), "vscode-off": (EditorState.vscode, false), "nvim-on": (EditorState.neovim, true), "nvim-off": (EditorState.neovim, false)]
        guard let (plugin, on) = switches[id] else {
            app.settingsRequest = .general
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
            let section = store.mainSection ?? store.selectedSection ?? ""
            WorkspaceLayout(store: store, section: section, rowWidth: $rowWidth)
                .agentsSessionKeys(active: section == AgentsSection.id || store.selectedSection == AgentsSection.id) { [session, app] in
                    session.show(AgentsSection.last(section: AgentsSection.id, commands: app.commands))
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

    private var keysSlot: String? {
        guard let store = session.store, let part = store.container.active.keysPart else { return nil }
        return store.focusSlot(of: part)
    }

    private var sidebarKey: SidebarKey? {
        guard let store = session.store, let section = store.selectedSection else { return nil }
        return SidebarKey(section: section, hidden: store.sidebarSlot == nil)
    }

    private var panesPending: Bool {
        guard let store = session.store else { return false }
        let parts = store.container.active.parts.compactMap { $0.activity.flatMap(store.viewSlot(of:)) }
        return ([store.sidebarSlot].compactMap(\.self) + parts).contains { store.launchKind($0) != nil }
    }

    var body: some View {
        Color.clear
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
                Task { await session.worktrees.load(retrying: true) }
                Task { [app, session] in await app.notifications.tally(session.workspaceID) }
            }
            .onChange(of: app.workspace(session.workspaceID)) {
                Task { await session.worktrees.load(retrying: true) }
            }
            .task(id: session.ready) {
                guard session.ready else { return }
                if panesPending { try? await Task.sleep(for: StartupHandOver.group) }
                handOver.finish(reduceMotion: reduceMotion)
            }
            .onChange(of: panesPending) { _, pending in
                if session.ready, !pending { handOver.finish(reduceMotion: reduceMotion) }
            }
            .onChange(of: session.store?.selectedSection) {
                session.closeOverlay()
                app.notifications.focusChanged()
            }
            .onChange(of: keysSlot, initial: true) { _, slot in
                focus.main = slot
                focus.mainSlot = { [weak session] in
                    guard let store = session?.store, let part = store.container.active.keysPart else { return nil }
                    return store.focusSlot(of: part)
                }
                app.notifications.focusChanged()
            }
            .onChange(of: session.store?.container) {
                session.store?.claimWanted()
            }
            .onChange(of: sidebarKey) { old, new in
                guard let new, new.hidden, old?.section == new.section, old?.hidden == false, let store = session.store, !store.narrow else { return }
                store.focusKeysPart()
            }
    }
}

private struct VisibleSlotsWatch: View {
    let store: WorkspaceUIStore?
    let changed: () -> Void

    private var revs: [Int64?] {
        let section = store?.selectedSection
        let parts = store?.container.active.parts.compactMap { part in part.activity.flatMap { store?.viewSlot(of: $0) } } ?? []
        return [section.flatMap { store?.slot("\($0).sidebar")?.rev }] + parts.map { store?.slot($0)?.rev }
    }

    var body: some View {
        Color.clear.onChange(of: revs) { changed() }
    }
}
