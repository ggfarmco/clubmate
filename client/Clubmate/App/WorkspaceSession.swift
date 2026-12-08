import AppKit
import Foundation
import Observation

import ClubmateDocument
import ClubmateKit

enum WorkspaceOverlay: Equatable {
    case palette
    case pickFile
    case picker
}

struct PickerRequest {
    let model: FuzzyPickerModel
    let choose: @MainActor (PickerItem) -> Void
}

@MainActor
@Observable
final class WorkspaceSession {
    let workspaceID: String
    let deck = SurfaceDeck()
    let webDeck = WebViewDeck()
    let panes = PaneFocus()
    let banner = EventBanner()
    var overlay: WorkspaceOverlay?
    private(set) var picker: PickerRequest?
    private(set) var filePicker: FilePickerModel?
    var thumbnail: NSImage?
    @ObservationIgnored private var waitingTerminal: JSONValue?
    var popupPoppedOut = false
    var popupHidden = false
    private(set) var popupFocusRequest = 0
    @ObservationIgnored var popupHost: PopupWindowHost?
    let popupZoom = DocumentZoom()
    let popupFind = DocumentFind()
    let mainFind = DocumentFind()
    private(set) var store: WorkspaceUIStore?
    let launchRecord: LaunchRecord?
    private(set) var launchSection: String?
    @ObservationIgnored private let lookup: @MainActor () -> Workspace?
    @ObservationIgnored private(set) lazy var worktrees = WorktreeModel(
        run: storeRun,
        confirm: { message, detail in await Confirmation.ask(message, detail: detail, action: "Remove", destructive: true) },
        report: { [weak self] message in self?.banner.show(message) }
    )

    @ObservationIgnored private(set) lazy var voice = VoiceController(
        run: storeRun,
        source: VoiceCapture(),
        focusedComposer: { [weak self] in self?.store?.drafts.focused },
        insert: { [weak self] composer, text in self?.store?.drafts.dictate(composer, text) },
        pointer: { [weak self] in VoicePointer(section: self?.store?.selectedSection ?? "") }
    )

    static let revealCommand = "agents.reveal"

    init(workspaceID: String, launchRecord: LaunchRecord? = nil, workspace: @escaping @MainActor () -> Workspace?) {
        self.workspaceID = workspaceID
        self.launchRecord = launchRecord
        lookup = workspace
    }

    func newWorktree(chooseFolder: Bool) {
        let groups = worktrees.groups
        Task {
            var repo: String?
            if chooseFolder, groups.count > 1 {
                guard let index = await ChoicePrompt.ask("New Worktree in", options: groups.map(\.name), action: "Continue") else { return }
                repo = groups[index].repo
            }
            guard let branch = await TextPrompt.ask("New Worktree", text: "", action: "Create") else { return }
            await worktrees.create(branch, repo: repo)
        }
    }

    func newWorktree(repo: String) {
        Task {
            guard let branch = await TextPrompt.ask("New Worktree", text: "", action: "Create") else { return }
            await worktrees.create(branch, repo: repo)
        }
    }

    private var storeRun: WorktreeModel.Run {
        { [weak self] invocation in
            guard let store = self?.store else { return .failure(.notRunning) }
            return await store.run(invocation)
        }
    }

    func openPicker(_ placeholder: String, source: @escaping FuzzyPickerModel.Source, choose: @escaping @MainActor (PickerItem) -> Void) {
        picker?.model.cancel()
        picker = PickerRequest(model: FuzzyPickerModel(placeholder: placeholder, source: source), choose: choose)
        overlay = .picker
    }

    func chooseDoc() {
        let docs = DocsPicker(run: storeRun)
        openPicker("Open doc", source: docs.source) { [weak self] item in
            self?.run(DocsPicker.open(item))
        }
    }

    func chooseWorktreeToRemove() {
        Task {
            await worktrees.menuOpened()
            let trees = worktrees.linked
            guard !trees.isEmpty, let index = await ChoicePrompt.ask("Remove Worktree", options: trees.map(worktrees.label), action: "Continue") else { return }
            await worktrees.remove(repo: trees[index].repo, path: trees[index].path)
        }
    }

    func removeWorktree(_ tree: Worktree) {
        Task { await worktrees.remove(repo: tree.repo, path: tree.path) }
    }

    func askToRemoveFolder(_ path: String) {
        run(CommandInvocation(id: "agents.folder-sheet", args: .object(["path": .string(path)])))
    }

    func askToAddRepos(_ folder: String) {
        run(CommandInvocation(id: "agents.repos-sheet", args: .object(["path": .string(folder)])))
    }

    func askToCleanUp(_ folder: String?) {
        run(CommandInvocation(id: "agents.cleanup-sheet", args: .object(folder.map { ["folder": .string($0)] } ?? [:])))
    }

    func folderAction(_ action: FolderAction, _ path: String) {
        switch action {
        case .cleanUp: askToCleanUp(path)
        case .addRepos: askToAddRepos(path)
        case .remove: askToRemoveFolder(path)
        case .reveal: NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: path)])
        case .nvim, .terminal, .newSession:
            guard let store, let rowAction = action.rowAction else { return }
            let event = UIEvent(workspaceId: workspaceID, slot: AgentsSection.sidebarSlot, nodeId: "sessions", action: rowAction, value: .string(RowSplit.worktreePrefix + path))
            Task { _ = await store.send(event) }
        }
    }

    func chooseBranch(repo: String?) {
        Task {
            await worktrees.menuOpened()
            let title = repo.map { "Switch \(URL(fileURLWithPath: $0).lastPathComponent) to branch" } ?? "Switch branch"
            openPicker(title, source: worktrees.branchSource(repo: repo)) { [weak self] item in
                guard let self else { return }
                Task { await self.worktrees.pick(item) }
            }
        }
    }

    func switchBranch(_ branch: Branch) {
        Task { await worktrees.switchBranch(branch) }
    }

    func openSession(_ id: String) {
        let run = storeRun
        let banner = banner
        Task {
            if case .failure(let failure) = await run(CommandInvocation(id: Self.revealCommand, args: .object(["session": .string(id)]))) {
                banner.show(failure.message)
            }
        }
    }


    func pickFile(_ target: @escaping @MainActor (String) -> Void) {
        filePicker?.cancel()
        filePicker = FilePickerModel(run: storeRun, dismiss: { [weak self] in self?.close(.pickFile) }, pick: target)
        overlay = .pickFile
    }

    func toggle(_ overlay: WorkspaceOverlay) {
        self.overlay = self.overlay == overlay ? nil : overlay
    }

    func closeOverlay() {
        if let overlay { close(overlay) }
    }

    func close(_ overlay: WorkspaceOverlay) {
        guard self.overlay == overlay else { return }
        self.overlay = nil
        if overlay == .pickFile {
            filePicker?.cancel()
            filePicker = nil
        }
        if overlay == .picker {
            picker?.model.cancel()
            picker = nil
        }
    }

    func switchPopupFocus() {
        popupFocusRequest += 1
    }

    func container(_ rule: (Container) -> (Container, ContainerNote?)) {
        guard let store else { return }
        flash(store.change(rule(store.container)))
    }

    func goToTab(_ key: Int) {
        guard let store, let index = ContainerRules.tabIndex(key: key, count: store.container.tabs.count) else { return }
        container { ContainerRules.goToTab($0, index) }
    }

    func closeTab() {
        guard let store else { return }
        flash(store.closeTab(store.container.front))
    }

    func togglePad() {
        container(ContainerRules.togglePad)
    }

    func pickDock(_ index: Int, plugins: [String]) {
        guard let store, ready else {
            if plugins.indices.contains(index - 1) { selectSection(plugins[index - 1]) }
            return
        }
        store.pickDock(index)
    }

    func closeKey() -> Bool {
        guard let store, case .part = store.place else { return false }
        flash(store.closePart())
        return true
    }

    func walk(_ direction: Direction) {
        store?.walk(direction)
    }

    func toggleTerminal() {
        guard let store else { return }
        let root = store.keysRoot
        let held = store.terminals.filter { $0.root == root }.map { ActivityID.terminal($0.id) }
        let (next, move) = ContainerRules.terminalTarget(store.container, root: root, terminals: held, new: false)
        switch move {
        case .refused(let note):
            flash(note)
        case .hidden, .shown:
            store.change((next, nil))
        case .fill(let part):
            guard let root else { return }
            Task {
                guard let target = TerminalInstances.target(root: root, shown: nil, in: store.terminals.filter { !store.shown(terminal: $0.id) }) else {
                    store.change((next, nil))
                    return await startTerminal(root, store, in: part)
                }
                if target.exited { await restartTerminal(target.id) }
                store.change(ContainerRules.fill(next, activity: ActivityID.terminal(target.id), in: part))
            }
        }
    }

    func newWorktreeTerminal() {
        guard let store else { return }
        let (next, move) = ContainerRules.terminalTarget(store.container, root: store.keysRoot, terminals: [], new: true)
        switch move {
        case .refused(let note): flash(note)
        case .fill(let part):
            guard let root = store.keysRoot else { return }
            store.change((next, nil))
            Task { await startTerminal(root, store, in: part) }
        case .hidden, .shown: store.change((next, nil))
        }
    }

    private func startTerminal(_ root: String, _ store: WorkspaceUIStore, in part: PartID? = nil) async {
        if let failure = await store.newTerminal(.object(["root": .string(root)]), in: part) { banner.show(failure.message) }
    }

    func restartTerminal(_ id: String) async {
        guard let store else { return }
        if case .failure(let failure) = await store.run(CommandInvocation(id: TerminalsSection.restartCommand, args: .object(["id": .string(id)]))) {
            banner.show(failure.message)
        }
        await store.loadTerminals()
    }

    func askToRestartTerminal(_ id: String) {
        Task {
            guard await allowed(TerminalsSection.close(id).args, busy: TerminalsSection.busyCommand, message: TerminalsSection.busyMessage, action: "Restart") else { return }
            await restartTerminal(id)
        }
    }

    func askToRenameTerminal(_ id: String) {
        guard let store, let terminal = store.terminal(id) else { return }
        Task {
            guard let title = await TextPrompt.ask("Rename Terminal", text: terminal.title, action: "Rename"),
                  !title.trimmingCharacters(in: .whitespaces).isEmpty else { return }
            run(CommandInvocation(id: TerminalsSection.renameCommand, args: .object(["id": .string(id), "title": .string(title)])))
        }
    }

    func closeKeysTerminal() -> Bool {
        guard let id = store?.keysTerminal else { return false }
        closeTerminal(TerminalsSection.close(id))
        return true
    }

    func flash(_ note: ContainerNote?) {
        guard let note else { return }
        panes.flash(note.text)
    }

    func closePopup(_ slot: String) {
        guard let store else { return }
        Task {
            if case .failure(let error) = await store.send(UIEvent(workspaceId: workspaceID, slot: slot, nodeId: "", action: "close")) {
                banner.show(error.message)
            }
        }
    }

    var ready: Bool {
        store?.selectedSection != nil
    }

    var launchSections: [LaunchSection] {
        launchRecord?.sections ?? []
    }

    func selectSection(_ section: String) {
        if let store, ready {
            store.selectedSection = section
            return
        }
        launchSection = section
        store?.show(section: section)
    }

    func adopt(_ client: CoreClient, _ settings: AppSettings, _ launchCache: LaunchCache) -> WorkspaceUIStore? {
        guard store == nil else { return nil }
        let store = WorkspaceUIStore(client: client, workspaceID: workspaceID, launchCache: launchCache, order: { [weak settings] in settings?.ordered($0) ?? $0 }, homeRoot: { [lookup] in lookup()?.folders.first?.path })
        if let launchSection { store.show(section: launchSection) }
        self.store = store
        panes.onSlot = { [weak store] slot in store?.rememberFocus(slot) }
        store.onNote = { [weak panes] text in panes?.flash(text) }
        store.onEnd = { [weak self] part in self?.endPart(part) }
        if let waitingTerminal {
            self.waitingTerminal = nil
            Task { _ = await store.newTerminal(waitingTerminal) }
        }
        return store
    }

    func requestTerminal(cwd: String) {
        let args = JSONValue.object(["cwd": .string(cwd)])
        guard let store else {
            waitingTerminal = args
            return
        }
        Task {
            if let failure = await store.newTerminal(args) { banner.show(failure.message) }
        }
    }

    func runNew(_ invocation: CommandInvocation?) {
        guard let invocation, let store else { return }
        Task {
            if let error = await store.runNew(invocation) { banner.show(error.message) }
        }
    }

    func show(_ invocation: CommandInvocation?) {
        guard let invocation, let store else { return }
        Task {
            if let error = await store.runShowing(invocation) { banner.show(error.message) }
        }
    }

    func run(_ invocation: CommandInvocation?) {
        guard let invocation, let store else { return }
        Task {
            if case .failure(let error) = await store.run(invocation) {
                banner.show(error.message)
            }
        }
    }

    func runConfirmed(_ id: String, commands: [Command]) {
        let message = commands.first { $0.id == id }?.confirm ?? ""
        guard !message.isEmpty else { return run(command: id) }
        Task {
            if await Confirmation.ask(message, action: "Run") { run(command: id) }
        }
    }

    private func run(command id: String) {
        guard id == NvimRestart.command, let store else { return run(CommandInvocation(id: id)) }
        let name = lookup()?.name ?? workspaceID
        let banner = banner
        Task {
            let outcome = await NvimRestart.run(workspace: name, run: { await store.run($0) }) { message in
                await Confirmation.ask(message, action: "Restart", destructive: true)
            }
            if case .failed(let message) = outcome { banner.show(message) }
        }
    }

    func closeTerminal(_ close: CommandInvocation, ending: (String, PartID)? = nil) {
        closeAsking(close, busy: TerminalsSection.busyCommand, message: TerminalsSection.busyMessage, ending: ending)
    }

    func closeAgent(_ close: CommandInvocation, ending: (String, PartID)? = nil) {
        closeAsking(close, busy: AgentsSection.busyCommand, message: AgentsSection.busyMessage, ending: ending)
    }

    func endPart(_ part: PartID? = nil) {
        guard let store else { return }
        if let part { store.change(ContainerRules.focus(store.container, part: part)) }
        guard let keys = store.container.active.keysPart else { return }
        guard let activity = keys.activity else { return flash(store.closePart()) }
        switch ActivityID.kind(of: activity) {
        case .terminal:
            guard let id = ActivityID.terminalID(of: activity) else { return }
            closeTerminal(TerminalsSection.close(id), ending: (activity, keys.id))
        case .session:
            guard let id = ActivityID.sessionID(of: activity) else { return }
            closeAgent(CommandInvocation(id: AgentsSection.closeCommand, args: .object(["session": .string(id)])), ending: (activity, keys.id))
        case .nvim:
            quitNvim(activity, part: keys.id)
        case .page:
            flash(store.closePart())
        }
    }

    func quitNvim(_ activity: String, part: PartID? = nil) {
        guard let store, let root = store.activities[activity]?.root ?? ActivityID.nvimRoot(of: activity) else { return }
        let banner = banner
        Task {
            let outcome = await NvimQuit.run(root: root, name: store.worktreeName(root), run: { await store.run($0) }) { message in
                switch await Confirmation.choose(message, detail: "Quit nvim?", actions: ["Save All and Quit", "Discard"], destructive: 1) {
                case 0: .save
                case 1: .discard
                default: .cancel
                }
            }
            switch outcome {
            case .quit: store.change(ContainerRules.ended(store.container, activity, in: part))
            case .failed(let message): banner.show(message)
            case .declined: break
            }
        }
    }

    private func closeAsking(_ close: CommandInvocation, busy: String, message: @escaping (JSONValue) -> String?, ending: (String, PartID)? = nil) {
        Task {
            guard await allowed(close.args, busy: busy, message: message, action: "Close") else { return }
            guard let ending, let store else { return run(close) }
            if case .failure(let error) = await store.run(close) { return banner.show(error.message) }
            store.change(ContainerRules.ended(store.container, ending.0, in: ending.1))
        }
    }

    private func allowed(_ args: JSONValue, busy: String, message: (JSONValue) -> String?, action: String) async -> Bool {
        guard let store else { return false }
        switch await store.run(CommandInvocation(id: busy, args: args)) {
        case .success(let result):
            guard let message = message(result) else { return true }
            return await Confirmation.ask(message.replacingOccurrences(of: "Close the terminal?", with: "\(action) the terminal?"), action: action)
        case .failure(let error):
            banner.show(error.message)
            return false
        }
    }

    func close() async {
        deck.closeAll()
        webDeck.closeAll()
        await store?.stop()
    }
}
