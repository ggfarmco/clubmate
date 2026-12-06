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
            .environment(\.sduiClientAction) { [app, windowID] action in
                guard action == SDUIClientAction.pairDevice else { return false }
                Task { await app.remoteDevices.pair(in: windowID) }
                return true
            }
            .environment(\.sduiMenuClientAction) { [actions, session] action, item in
                switch action {
                case SDUIClientAction.switchBranch: session.chooseBranch(repo: RowSplit.worktree(item))
                case SDUIClientAction.newWorktree:
                    guard let repo = RowSplit.worktree(item) else { return false }
                    session.newWorktree(repo: repo)
                case SDUIClientAction.addFolder: actions.addFolder(to: session.workspaceID)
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
            .task(id: watching) {
                guard watching else { return }
                await watch.run()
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
            .onChange(of: session.store?.mainSection, initial: true) { _, main in
                focus.main = main
                app.notifications.focusChanged()
            }
            .onChange(of: autoNewKey, initial: true) { old, new in
                let store = session.store
                let section = store?.sections.first { $0.id == new.section }
                let main = new.section.flatMap { store?.mainTree($0) }
                guard session.autoNew.fires(from: old, to: new, section: section, main: main) else { return }
                session.run(.new(section: new.section, commands: app.commands))
            }
            .onChange(of: sidebarKey) { old, new in
                guard let new, new.hidden, old?.section == new.section, old?.hidden == false, let store = session.store, !(store.narrow && store.shell.screen == .main), let main = store.mainSection else { return }
                focus.request("\(main).main")
            }
            .onChange(of: columnKey) { old, new in
                guard let old, let new, old.section == new.section, old.shown != new.shown else { return }
                focus.request(new.shown ? ChatColumn.slot(for: new.section) : "\(new.section).main")
            }
    }

    private struct ColumnKey: Equatable {
        let section: String
        let shown: Bool
    }

    private var columnKey: ColumnKey? {
        guard let store = session.store, let section = store.mainSection, store.togglesChat, store.columnTerminal == nil else { return nil }
        return ColumnKey(section: section, shown: store.columnShown)
    }

    private static let sidebarSuffix = ".sidebar"

    private struct SidebarKey: Equatable {
        let section: String
        let hidden: Bool
    }

    private var sidebarKey: SidebarKey? {
        guard let store = session.store, let section = store.selectedSection else { return nil }
        return SidebarKey(section: section, hidden: store.sidebarSlot == nil)
    }

    private var autoNewKey: AutoNewGate.Key {
        let section = session.store?.mainSection
        return AutoNewGate.Key(section: section, loaded: section.map { session.store?.hasSlot("\($0).main") == true } ?? false)
    }

    private var content: some View {
        ZStack {
            if let store = session.store, store.selectedSection != nil, let section = store.mainSection {
                WorkspaceLayout(store: store, section: section, rowWidth: $rowWidth)
                    .agentsSessionKeys(active: section == AgentsSection.id) { [session, app] in
                        session.run(AgentsSection.last(section: store.mainSection, commands: app.commands))
                    }
            } else if let placeholder {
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

    private var panesPending: Bool {
        guard let store = session.store, let section = store.mainSection else { return false }
        return [store.sidebarSlot, "\(section).main", store.columnSlot].compactMap(\.self).contains { store.launchKind($0) != nil }
    }

    private var palettePresented: Binding<Bool> {
        Binding { [session] in session.overlay == .palette } set: { [session] shown in
            if shown { session.overlay = .palette } else { session.close(.palette) }
        }
    }

    private func paletteEntries() -> [PaletteEntry] {
        let workspaces = (windows.window(windowID)?.workspaces ?? []).map { PaletteWorkspace(id: $0, name: app.workspace($0)?.name ?? $0, home: app.workspace($0)?.home == true) }
        let sections = app.settings.ordered(session.store?.sections ?? [])
        return CommandPalette.entries(commands: app.commands, sections: sections, sidebar: session.store?.togglesSidebar == true, chat: session.store?.togglesChat == true, hideChat: session.store?.scratchColumnRoot != nil && session.store?.columnShown == true, workspaces: workspaces, active: session.workspaceID, worktrees: session.worktrees.worktrees, editors: app.editors.state?.commands ?? [], keys: session.store?.dockKeys, folders: paletteFolders, rows: PaletteWorktree.rows(in: session.store?.slot(AgentsSection.sidebarSlot)?.tree))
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
        case .toggleSidebar: session.store?.toggleSidebar()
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
        case .newWorktree: session.newWorktree(chooseFolder: true)
        case .removeWorktree: session.chooseWorktreeToRemove()
        case .openDoc: session.chooseDoc()
        case .pairDevice: Task { [app, windowID] in await app.remoteDevices.pair(in: windowID) }
        case .editor(let id): runEditor(id)
        case .folder(let action, let path): session.folderAction(action, path)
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

private struct VisibleSlotsWatch: View {
    let store: WorkspaceUIStore?
    let changed: () -> Void

    private var revs: [Int64?] {
        let section = store?.selectedSection, main = store?.mainSection
        return [section.flatMap { store?.slot("\($0).sidebar")?.rev }, main.flatMap { store?.slot("\($0).main")?.rev }, store?.columnSlot.flatMap { store?.slot($0)?.rev }]
    }

    var body: some View {
        Color.clear.onChange(of: revs) { changed() }
    }
}
