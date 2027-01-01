import AppKit
import Foundation
import Observation

import ClubmateClient
import ClubmateDocument
import ClubmateKit

enum WorkspaceOverlay: Equatable {
    case palette
    case pickFile
    case picker
    case capture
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
    let panes = PaneFocus()
    let banner = EventBanner()
    var overlay: WorkspaceOverlay? {
        didSet {
            if overlay == .palette, oldValue != .palette { Speed.begin(.palette) { .bare } }
            if overlay != .capture, oldValue == .capture { capture.closed() }
        }
    }
    private(set) var picker: PickerRequest?
    private(set) var filePicker: FilePickerModel?
    var thumbnail: NSImage?
    @ObservationIgnored private var waitingTerminal: JSONValue?
    @ObservationIgnored var focusSettled: (@MainActor () -> Bool)?
    @ObservationIgnored private var fieldReturn: Task<Void, Never>?
    var popupPoppedOut = false
    var popupHidden = false
    private(set) var popupFocusRequest = 0
    @ObservationIgnored var popupHost: PopupWindowHost?
    let popupZoom = DocumentZoom()
    let popupFind = DocumentFind()
    let popupThreads = DocumentThreads()
    let mainFind = DocumentFind()
    private(set) var store: WindowShell?
    let launchRecord: LaunchRecord?
    private(set) var launchSection: String?
    @ObservationIgnored private let lookup: @MainActor () -> Workspace?
    @ObservationIgnored private let lookupScreens: @MainActor () -> WorkspaceScreens?
    @ObservationIgnored private let voiceSounds: @MainActor () -> Bool
    @ObservationIgnored private(set) lazy var worktrees = WorktreeModel(
        run: storeRun,
        confirm: { prompt in await Confirmation.ask(prompt.title, detail: prompt.detail, action: prompt.button, destructive: true) },
        report: { [weak self] message in self?.banner.show(message) }
    )

    @ObservationIgnored private let voiceEngine = VoiceEngine()
    @ObservationIgnored private(set) lazy var voice: VoiceController = VoiceController(
        run: storeRun,
        source: VoiceCapture(shared: voiceEngine),
        workspace: workspaceID,
        sink: VoicePlayer(shared: voiceEngine),
        devices: VoiceDeviceWatcher(),
        sound: VoiceSounds.play,
        soundsOn: { [weak self] in self?.voiceSounds() ?? true },
        appActive: { NSApplication.shared.isActive },
        fields: DictationDesk(session: self),
        pointer: { [weak self] in
            guard let self, let store else { return VoicePointer(section: "") }
            let section = store.front
            let page = SectionRoute.of(section).flatMap { screens?.seat($0.main).drawn?.ref }
            return .mac(section: section, drawn: page.map { PageRoute($0.route, $0.params) })
        }
    )

    @ObservationIgnored private(set) lazy var capture: CaptureField = CaptureField(
        prompt: QuickPrompt(
            store: CaptureDraftStore(defaults: TestMode.defaults, workspace: workspaceID),
            caller: CaptureCaller(
                run: storeRun,
                connected: { [weak self] in self?.store?.connected == true },
                worktree: { [weak self] in self?.store.flatMap { store in store.activity.flatMap(store.root(of:)) } }
            ),
            screen: QuickPromptScreen(
                open: { [weak self] in self?.openQuick($0) },
                shows: { [weak self] in self?.store?.activity == ActivityID.session($0) },
                fieldShown: { [weak self] in self.map { $0.overlay == .capture || $0.fieldReturn != nil || $0.store?.showsStart == true } ?? false },
                returned: { [weak self] in self?.returnField(here: $0, reason: $1) },
                reveal: { [weak self] in self?.revealQuick($0) }
            ),
            queue: QuickQueue(
                refused: { [weak self] in self?.refusedQuick ?? [] },
                drop: { [weak self] in
                    guard let screens = self?.screens else { throw CancellationError() }
                    try await screens.queue.dismiss($0)
                }
            )
        ),
        voice: voice
    )

    /// The starts from the quick field that this computer refused and the queue still keeps.
    private var refusedQuick: [QuickRefusal] {
        guard let screens else { return [] }
        let computer = screens.status().computer
        return screens.queue.entries(in: screens.ref).filter { $0.state == .refused }.compactMap { action in
            QuickRefusal(id: action.id, session: action.object, text: action.typed ?? "", reason: OutboxWords.row(action, computer: computer, online: true, now: Date()).line)
        }
    }

    /// The first pass is at launch: a stop of the app can leave a refused text in the queue.
    private func watchQuick() {
        Task { [weak self] in
            for await ids in Observations({ [weak self] in self?.refusedQuick.map(\.id) ?? [] }) where !ids.isEmpty {
                await self?.capture.prompt.reconcile()
            }
        }
    }

    var isLocal: Bool { WorkspaceKey(workspaceID).isLocal }

    /// False in a workspace of another computer, with the reason on the screen.
    func worksHere(_ what: String) -> Bool {
        if !isLocal { banner.show(ClubmateError.onlyHere(what).message) }
        return isLocal
    }

    private static let focusPoll = Duration.milliseconds(50)
    private static let focusPolls = 10

    func quickField() {
        if let store, store.showsStart { return store.focus(.main) }
        overlay = .capture
    }

    private func openQuick(_ session: String) -> OpeningSession? {
        endFieldReturn()
        close(.capture)
        store?.markUser()
        return store?.openNewSession(id: session)
    }

    private func returnField(here: Bool, reason: String) {
        guard here else {
            if overlay != .capture { banner.show(reason) }
            return
        }
        guard store?.showsStart != true else { return }
        endFieldReturn()
        fieldReturn = Task { [weak self] in
            for _ in 0..<Self.focusPolls {
                try? await Task.sleep(for: Self.focusPoll)
                guard !Task.isCancelled else { return }
                if let self, focusSettled?() != false, deck.wanted == nil { break }
            }
            guard let self else { return }
            fieldReturn = nil
            if overlay == nil { quickField() }
        }
    }

    private func revealQuick(_ session: String) {
        endFieldReturn()
        close(.capture)
        store?.markUser()
        store?.showSession(session)
        openSession(session)
    }

    private func endFieldReturn() {
        fieldReturn?.cancel()
        fieldReturn = nil
    }

    static let revealCommand = "agents.reveal"

    init(workspaceID: String, launchRecord: LaunchRecord? = nil, voiceSounds: @escaping @MainActor () -> Bool = { true }, screens: @escaping @MainActor () -> WorkspaceScreens? = { nil }, workspace: @escaping @MainActor () -> Workspace?) {
        self.workspaceID = workspaceID
        lookupScreens = screens
        self.voiceSounds = voiceSounds
        self.launchRecord = launchRecord
        lookup = workspace
    }

    func newWorktree(chooseFolder: Bool) {
        guard worksHere("Worktrees") else { return }
        let groups = worktrees.groups
        Task {
            var repo: String?
            if chooseFolder, groups.count > 1 {
                guard let index = await ChoicePrompt.ask("New Worktree in", options: groups.map(\.name), action: "Continue") else { return }
                repo = groups[index].repo
            }
            guard let branch = await TextPrompt.ask("New Worktree", text: "", action: "Create") else { return }
            await openWorktree { await $0.create(branch, repo: repo) }
        }
    }

    func newWorktree(repo: String) {
        guard worksHere("Worktrees") else { return }
        Task {
            guard let branch = await TextPrompt.ask("New Worktree", text: "", action: "Create") else { return }
            await openWorktree { await $0.create(branch, repo: repo) }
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
            self?.openDoc(item.id)
        }
    }

    func openDoc(_ path: String) {
        guard let store else { return }
        if !isLocal, let screens {
            store.markUser()
            screens.openDoc(screens.screen(ScreenRoute.doc, ["path": path]))
            return store.recordDoc(path)
        }
        Task {
            if let error = await store.openDoc(path) { banner.show(error.commandText) }
        }
    }

    func chooseWorktreeToRemove() {
        guard worksHere("Worktrees") else { return }
        Task {
            await worktrees.menuOpened()
            let trees = worktrees.linked
            guard !trees.isEmpty, let index = await ChoicePrompt.ask("Remove Worktree", options: trees.map(worktrees.label), action: "Continue") else { return }
            await worktrees.remove(repo: trees[index].repo, path: trees[index].path)
        }
    }

    func removeWorktree(_ tree: Worktree) {
        guard worksHere("Worktrees"), !refusesOffline("remove the worktree") else { return }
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
        guard action == .newSession || worksHere("Folders") else { return }
        switch action {
        case .cleanUp: askToCleanUp(path)
        case .addRepos: askToAddRepos(path)
        case .remove: askToRemoveFolder(path)
        case .reveal: NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: path)])
        case .editor: store?.openEditor(path)
        case .terminal:
            guard let store else { return }
            Task { await startTerminal(path, store) }
        case .newSession:
            guard let screens else { return }
            screens.push(screens.screen(ScreenRoute.newSession, ["root": path]))
        }
    }

    func chooseBranch(repo: String?) {
        guard worksHere("Branches") else { return }
        Task {
            await worktrees.menuOpened()
            let title = repo.map { "Switch \(URL(fileURLWithPath: $0).lastPathComponent) to branch" } ?? "Switch branch"
            openPicker(title, source: worktrees.branchSource(repo: repo)) { [weak self] item in
                if let branch = self?.worktrees.branch(item) { self?.switchBranch(branch) }
            }
        }
    }

    func switchBranch(_ branch: Branch) {
        let root = worktrees.root(of: branch.repo, shown: shownCheckout, kept: screens?.place.current?.roots[branch.repo])
        Task { await openWorktree { await $0.switchBranch(branch, at: root) } }
    }

    /// The checkout of the terminal or the session on the screen.
    var shownCheckout: String? {
        guard isLocal, let store, let root = store.activity.flatMap(store.root(of:)) else { return nil }
        return worktrees.checkout(holding: root)
    }

    func keepsRoot(_ checkout: String) {
        let rows = worktrees.rows(at: checkout)
        screens?.edit { place in
            for row in rows { place.setRoot(row.path, of: row.repo) }
        }
    }

    /// Opens the worktree that the work ends with in the editor of the user. A user who went to another place while git worked stays there.
    private func openWorktree(_ work: (WorktreeModel) async -> Worktree?) async {
        let from = store?.activity
        guard let tree = await work(worktrees) else { return }
        keepsRoot(tree.path)
        guard let store, store.activity == from,
              EditorState.opensWorktrees(await store.run(CommandInvocation(id: EditorState.stateCommand))),
              store.activity == from else { return }
        store.openEditor(tree.root)
    }

    func openSession(_ id: String) {
        guard isLocal else { return }
        let run = storeRun
        let banner = banner
        Task {
            if case .failure(let failure) = await run(CommandInvocation(id: Self.revealCommand, args: .object(["session": .string(id)]))) {
                banner.show(failure.commandText)
            }
        }
    }


    func pickFile(_ target: @escaping @MainActor (String) -> Void) {
        filePicker?.cancel()
        filePicker = FilePickerModel(run: storeRun, dismiss: { [weak self] in self?.close(.pickFile) }, pick: target)
        overlay = .pickFile
    }

    func toggle(_ overlay: WorkspaceOverlay) {
        if overlay == .capture, self.overlay != .capture { return quickField() }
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

    func pickDock(_ index: Int, plugins: [String]) {
        guard let store, ready else {
            if plugins.indices.contains(index - 1) { selectSection(plugins[index - 1]) }
            return
        }
        store.pickDock(index)
    }

    func closeKey() {
        guard let store else { return }
        switch store.place {
        case .sidebar: break
        case .column: if store.asideShown { store.hideAside() } else { store.hideChat() }
        case .main:
            if let id = store.keysTerminal { closeTerminal(id) }
        }
    }

    func toggleTerminal() {
        guard worksHere("Terminals"), let store else { return }
        switch ScreenRules.terminal(store.screens, root: store.keysRoot, terminals: store.terminals) {
        case .back(let plugin): store.pick(plugin)
        case .refused(let note): flash(note)
        case .start(let root): Task { await startTerminal(root, store) }
        case .show(let terminal):
            store.showTerminal(terminal.id)
            if terminal.exited { Task { await restartTerminal(terminal.id) } }
        }
    }

    func newWorktreeTerminal() {
        guard let store else { return }
        guard let root = store.keysRoot else { return flash(.noWorktree) }
        Task { await startTerminal(root, store) }
    }

    private func startTerminal(_ root: String, _ store: WindowShell) async {
        if let failure = await store.newTerminal(.object(["root": .string(root)])) { banner.show(failure.commandText) }
    }

    func restartTerminal(_ id: String) async {
        guard let store else { return }
        if case .failure(let failure) = await store.run(CommandInvocation(id: TerminalsSection.restartCommand, args: .object(["id": .string(id)]))) {
            banner.show(failure.commandText)
        }
        await store.loadTerminals()
    }

    func askToRestartTerminal(_ id: String) {
        guard !refusesOffline("restart the terminal") else { return }
        Task {
            guard await allowed(TerminalsSection.asking(id, restart: true), question: { TerminalsSection.question($0, action: "Restart") }) else { return }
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

    private func flash(_ note: ScreenNote) {
        flash(note.text)
    }

    func flash(_ text: String) {
        panes.flash(text)
    }

    var screens: WorkspaceScreens? { lookupScreens() }

    var popup: String? { screens?.doc == nil ? nil : ScreenSlot.doc }

    func popupTree(_ slot: String) -> SDUINode? { screens?.seat(slot).drawn?.tree }

    func closePopup() {
        screens?.closeDoc()
    }

    var ready: Bool {
        store?.selectedSection != nil
    }

    var speedContent: SpeedTrace.Content {
        guard ready, let store else { return .waiting }
        return store.showsContent.map { $0 ? .ready : .waiting } ?? .bare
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

    func adopt(_ client: CoreClient, _ settings: AppSettings, _ launchCache: LaunchCache) -> WindowShell? {
        guard store == nil else { return nil }
        let store = WindowShell(client: client, workspaceID: workspaceID, launchCache: launchCache, order: { [weak settings] in settings?.ordered($0) ?? $0 }, homeRoot: { [lookup] in lookup()?.folders.first?.path })
        if let launchSection { store.show(section: launchSection) }
        self.store = store
        screens?.attach()
        watchQuick()
        panes.onSlot = { [weak store] slot in store?.rememberFocus(slot) }
        deck.takesKeys = { [weak store] slot in store?.givesKeys(to: slot) ?? true }
        deck.focusSerial = { [weak store] in store?.focusRequest?.serial ?? 0 }
        store.onNote = { [weak panes] text in panes?.flash(text) }
        store.onFailure = { [weak banner] text in banner?.show(text) }
        if let waitingTerminal {
            self.waitingTerminal = nil
            Task { _ = await store.newTerminal(waitingTerminal) }
        }
        return store
    }

    func requestTerminal(cwd: String) {
        guard worksHere("Terminals") else { return }
        let args = JSONValue.object(["cwd": .string(cwd)])
        guard let store else {
            waitingTerminal = args
            return
        }
        Task {
            if let failure = await store.newTerminal(args) { banner.show(failure.commandText) }
        }
    }

    /// On this Mac the user is the owner. Another computer can give them fewer rights.
    func offersNew(_ target: ShellNew, commands: [Command]) -> Bool {
        isLocal || CommandInvocation.offersNew(target, commands: commands)
    }

    /// False with the reason on the screen.
    func startsHere(_ target: ShellNew, commands: [Command]) -> Bool {
        let offers = offersNew(target, commands: commands)
        if !offers {
            // A new page opens in the editor of its computer, so no right helps here.
            banner.show(target == .plugin(RoutedSlots.wiki) ? ClubmateError.onlyHere("New pages").message : "Your access here does not include this. Ask an owner of the workspace.")
        }
        return offers
    }

    func new(_ target: ShellNew, commands: [Command]) {
        guard let store else { return }
        guard startsHere(target, commands: commands) else { return }
        switch target {
        case .plugin(FactorySection.id):
            let page = store.activity.flatMap(PageAddress.route(of:))
            guard page?.params["board"] == nil, store.slot(FactorySection.sidebarSlot)?.tree.node(type: "button", id: FactorySection.newCardNode) != nil else {
                return store.show(FactorySection.newCard(on: store.activity))
            }
            return send("tap", to: FactorySection.sidebarSlot, node: FactorySection.newCardNode)
        case .plugin(RoutedSlots.wiki): return send("newPage", to: "wiki.sidebar", node: "new")
        case .plugin(let plugin): return run(.new(target, commands: commands) ?? CommandInvocation(id: "\(plugin).new"))
        case .session: break
        }
        let root = store.newSessionRoot
        // Another computer starts a session only from this form.
        if !isLocal || screens?.status().blocked("start a session") != nil, screens?.openForm(ScreenRoute.newSession, root.map { ["root": $0] } ?? [:]) == true { return }
        let args: JSONValue = root.map { .object(["worktree": .string($0)]) } ?? .null
        runNew(.new(section: AgentsSection.id, commands: commands, args: args))
    }

    /// Opens the form of a new session with this text in it. What the user typed there before stays.
    func newSession(draft: String) {
        newSession { page, field in
            let typed = field.string("text") ?? ""
            page.set("start", .string(typed.isEmpty ? draft : typed + "\n\n" + draft))
        }
    }

    /// The file goes up first, so the form never sends a message without it.
    func newSession(with file: URL, root: String) {
        guard let screens else { return banner.show("Can't open the new session form") }
        Task {
            do {
                let sent = try await ComposerUpload.send(file, over: screens.client) { banner.show("\(file.lastPathComponent) waits for the connection.") }
                newSession(["root": root]) { page, field in
                    let editor = ComposerModel()
                    editor.files = field.props["draftFiles"]?.arrayValue ?? []
                    page.attach(sent, to: editor, node: "start")
                }
            } catch {
                banner.show("Could not attach \(file.lastPathComponent). \(UploadError.reason(error, lost: "The connection was lost."))")
            }
        }
    }

    private func newSession(_ params: [String: String] = [:], fill: @escaping (ScreenModel, SDUINode) -> Void) {
        guard let screens, screens.openForm(ScreenRoute.newSession, params) else { return banner.show("Can't open the new session form") }
        let ref = screens.screen(ScreenRoute.newSession, params), page = screens.client.open(ref)
        Task {
            defer { screens.client.close(ref) }
            for await (tree, status) in Observations({ (page.tree, page.status) }) {
                if let field = tree?.node("start") { return fill(page, field) }
                if status != .loading { return }
            }
        }
    }

    func send(_ action: String, to slot: String, node: String? = nil, value: JSONValue = .null) {
        guard let store else { return }
        Task {
            let event = UIEvent(workspaceId: store.workspaceID, slot: slot, nodeId: node ?? action, action: action, value: value)
            if case .failure(let error) = await store.send(event) { banner.show(error.commandText) }
        }
    }

    func runNew(_ invocation: CommandInvocation?) {
        guard let invocation, let store else { return }
        let token = Speed.hand()
        Task {
            if let error = await store.runNew(invocation, from: token) { banner.show(error.commandText) }
        }
    }

    func show(_ invocation: CommandInvocation?) {
        guard let invocation, let store else { return }
        let token = Speed.hand()
        Task {
            if let error = await store.runShowing(invocation, from: token) { banner.show(error.commandText) }
        }
    }

    func run(_ invocation: CommandInvocation?) {
        guard let invocation, let store else { return }
        store.markUser()
        if store.navigateAgents(invocation) { return }
        if let screens {
            switch invocation.id {
            case "agents.cleanup-sheet":
                let root = invocation.args["folder"]?.stringValue
                screens.push(screens.screen("agents.cleanup", root.map { ["root": $0] } ?? [:]))
                return
            case "agents.folder-sheet", "agents.repos-sheet":
                guard let path = invocation.args["path"]?.stringValue else { return }
                let repos = invocation.id == "agents.repos-sheet"
                screens.push(screens.screen(repos ? "agents.repos" : "agents.folders", [repos ? "request" : "root": path]))
                return
            default: break
            }
        }
        if invocation.args == .null, screens?.openForm(invocation.id) == true { return }
        Task {
            if case .failure(let error) = await store.run(invocation) {
                banner.show(error.commandText)
            }
        }
    }

    func runConfirmed(_ id: String, commands: [Command]) {
        guard let store else { return }
        switch SectionCommand(id, store: store, screens: screens, confirm: commands.first { $0.id == id }?.confirm) {
        case .refused(let note): flash(note)
        case .closeTerminal(let id): closeTerminal(id)
        case .run(let invocation, nil): run(invocation)
        case .run(let invocation, let question?):
            Task {
                if await Confirmation.ask(question, action: "Run") { run(invocation) }
            }
        }
    }

    /// A thing that ends never waits for the line: it would end later, when the user no longer looks.
    private func refusesOffline(_ verb: String) -> Bool {
        guard let refusal = screens?.status().blocked(verb) else { return false }
        banner.show(refusal)
        return true
    }

    func closeTerminal(_ id: String) {
        guard !refusesOffline("close the terminal") else { return }
        closeAsking(TerminalsSection.close(id), asking: TerminalsSection.asking(id)) { TerminalsSection.question($0, action: "Close") }
    }

    func closeAgent(_ session: String, then: (@MainActor () -> Void)? = nil) {
        guard let store else { return }
        let args: JSONValue = .object(["session": .string(session)])
        Task {
            if case .success(let reply) = await store.run(CommandInvocation(id: AgentsSection.discardCommand, args: args)), reply["deleted"]?.boolValue == true {
                then?()
                return
            }
            closeAsking(CommandInvocation(id: AgentsSection.closeCommand, args: args), asking: CommandInvocation(id: AgentsSection.busyCommand, args: args), question: { reply in
                AgentsSection.busyMessage(reply).map { CloseQuestion(title: $0, action: "Close") }
            }, then: then)
        }
    }

    enum Ending: Equatable {
        case session(String)
        case column(String, slot: String)
        case terminal(String)
        case page(CommandInvocation)

        var title: String {
            switch self {
            case .session, .column: "Close Session"
            case .terminal: "Close Terminal"
            case .page: "Close Page"
            }
        }
    }

    var agentSessionInView: String? {
        guard let store else { return nil }
        if store.place == .column, let slot = store.columnSlot, let session = AgentsSection.shownSession(store.slot(slot)?.tree) { return session }
        if let activity = store.activity, ActivityID.kind(of: activity) == .session, let session = ActivityID.sessionID(of: activity) { return session }
        return AgentsSection.shownSession(store.slot(AgentsSection.mainSlot)?.tree)
    }

    func ending(commands: [Command]) -> Ending? {
        // Another computer closes a session from the menu of its row, which asks first.
        guard let store, isLocal else { return nil }
        switch store.place {
        case .sidebar:
            return nil
        case .column:
            guard let slot = store.columnSlot, let session = AgentsSection.shownSession(store.slot(slot)?.tree) else { return nil }
            return .column(session, slot: slot)
        case .main:
            guard let activity = store.activity else { return nil }
            switch ActivityID.kind(of: activity) {
            case .session: return ActivityID.sessionID(of: activity).map(Ending.session)
            case .terminal: return ActivityID.terminalID(of: activity).map(Ending.terminal)
            case .page: return CommandInvocation.close(section: ActivityID.plugin(of: activity), main: store.mainTree, commands: commands).map(Ending.page)
            }
        }
    }

    func end(_ ending: Ending) {
        switch ending {
        case .session(let id): closeAgent(id)
        case .column(let id, let slot):
            closeAgent(id) { [store, workspaceID] in
                guard let store, ChatColumn.section(ofSlot: slot) != nil else { return }
                Task { _ = await store.send(UIEvent(workspaceId: workspaceID, slot: slot, nodeId: "panel", action: "chatBack")) }
            }
        case .terminal(let id): closeTerminal(id)
        case .page(let close): run(close)
        }
    }

    private func closeAsking(_ close: CommandInvocation, asking: CommandInvocation, question: @escaping (JSONValue) -> CloseQuestion?, then: (@MainActor () -> Void)? = nil) {
        Task {
            guard await allowed(asking, question: question), let store else { return }
            if case .failure(let error) = await store.run(close) { return banner.show(error.commandText) }
            then?()
        }
    }

    private func allowed(_ asking: CommandInvocation, question: (JSONValue) -> CloseQuestion?) async -> Bool {
        guard let store else { return false }
        switch await store.run(asking) {
        case .success(let result):
            guard let question = question(result) else { return true }
            return await Confirmation.ask(question.title, detail: question.text, files: question.files ?? [], action: question.button, destructive: question.loses)
        case .failure(let error):
            banner.show(error.commandText)
            return false
        }
    }

    func close() async {
        deck.closeAll()
        await store?.stop()
    }
}
