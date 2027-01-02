import AppKit
import Foundation
import Observation
import SwiftUI
import WebKit

import ClubmateClient
import ClubmateDocument
import ClubmateKit
import ClubmateShared

@MainActor
@Observable
final class AppModel {

    let supervisor: ConnectionSupervisor
    let hosts = HostRegistry(paths: ClubmatePaths.resolve())
    /// The core of this Mac. Settings, the browser, the voice and the devices use only this one.
    var client: ClientHost { hosts.local }
    let updates: Updates
    let settings = AppSettings(defaults: TestMode.defaults)
    let editors = EditorsModel()
    let reports = ReportModel()
    let linkPanel = LinkPanelModel()
    let screenshots = ScreenshotOffer()
    let settingsBanner = EventBanner()
    @ObservationIgnored private var endingCore = false
    let launchCache = LaunchCache(url: ClubmatePaths.resolve().state.appending(path: "launch-cache.json"), version: Bundle.main.clubmateVersion)
    private(set) var workspaceStore: WorkspacesStore?
    private(set) var commands: [Command] = []
    let settingsNavigator = SettingsNavigator(.initial)
    private(set) var settingsOpens = 0
    @ObservationIgnored private var settingsOpened = 0

    @ObservationIgnored private var openRequests: Task<Void, Never>?
    @ObservationIgnored private var gitChanges: Task<Void, Never>?
    @ObservationIgnored private var pluginChanges: Task<Void, Never>?
    @ObservationIgnored private var editorChanges: Task<Void, Never>?
    @ObservationIgnored private var browserClosing: [Task<Void, Never>] = []
    @ObservationIgnored private var usageChanges: Task<Void, Never>?
    @ObservationIgnored private var awakeChanges: Task<Void, Never>?
    @ObservationIgnored private var setupChanges: Task<Void, Never>?
    @ObservationIgnored private var remoteChanges: Task<Void, Never>?
    @ObservationIgnored private var computerChanges: Task<Void, Never>?
    @ObservationIgnored private var voiceChanges: Task<Void, Never>?
    @ObservationIgnored private var voiceConversationChanges: Task<Void, Never>?
    @ObservationIgnored private var voiceSettingsChanges: Task<Void, Never>?
    private var launchWorkspace = launchWorkspaceID(CommandLine.arguments)
    @ObservationIgnored private var presence: [String: WorkspacePresence] = [:]

    @ObservationIgnored private(set) lazy var sessions: SessionRegistry = SessionRegistry(supervisor: supervisor, settings: settings, launchCache: launchCache, takeOverBrowser: { [weak self] owner in self?.takeOverBrowser(owner) ?? false }, openPluginSettings: { [weak self] plugin in self?.showSettings(of: plugin) }, decideIn: { [weak self] workspace in self?.focus.decide(in: workspace) }, openMoved: { [weak self] workspace, place, restored in self?.focus.open(place, in: workspace, restored: restored) }, voiceSounds: { [weak self] in self?.voiceSettings.sounds ?? true }, screens: { [hosts] in hosts.screens($0) }, remote: { [hosts] in hosts.host($0)?.core }) { [weak self] id in
        self?.workspace(id)
    }

    private func showSettings(of plugin: String) {
        showSettings(SettingsRequest(argument: plugin))
    }

    private func showSettings(_ request: SettingsRequest) {
        settingsNavigator.show(request)
        settingsOpens += 1
    }

    /// A link that started the app asks before the first window is there.
    func takesSettings() -> Bool {
        defer { settingsOpened = settingsOpens }
        return settingsOpened != settingsOpens
    }

    func showSettings(ofWorkspace id: String) {
        showSettings(SettingsRequest(workspace: WorkspaceSettingsPlace(id)))
    }

    func showSettings(foldersOf id: String) {
        showSettings(SettingsRequest(workspace: .folders(of: id)))
    }

    private func takeOverBrowser(_ owner: String) -> Bool {
        agentBrowser?.takeOver(owner: owner) ?? false
    }

    @ObservationIgnored private(set) lazy var windows: WindowRouter = WindowRouter(
        sessions: sessions,
        opened: { [weak self] workspaces in self?.notifications.keepOpen(workspaces) },
        touched: { [weak self] workspaceID in self?.touch(workspaceID) },
        focused: { [weak self] in self?.notifications.focusChanged() }
    )

    @ObservationIgnored private lazy var focus: NotificationFocus = NotificationFocus(
        windows: windows,
        sessions: sessions,
        openSettings: { [weak self] request in self?.showSettings(request) },
        ask: { [weak self] workspace, text in self?.actions.ask(text, in: workspace) }
    )

    /// Brings the window of the workspace to the front with a question to this person.
    func showQuestion(_ id: String, in workspace: String) { focus.reveal(workspace, session: id, owner: nil) }

    @ObservationIgnored private lazy var voiceHotkeys = VoiceHotkeys(
        press: { [weak self] in self?.voicePress() ?? .pass },
        dictation: { [weak self] in self?.sessions.all.lazy.map(\.voice).first { $0.takesDictationCancel } },
        conversation: { [weak self] in
            guard let self, voiceSettings.isOn else { return nil }
            return conversationVoice
        },
        toggle: { [weak self] in
            guard let self, voiceSettings.talks else { return false }
            toggleVoiceMode()
            return true
        }
    )

    @ObservationIgnored private(set) lazy var actions: WorkspaceActions = WorkspaceActions(supervisor: supervisor, windows: windows, sessions: sessions) { [weak self] id in
        self?.workspace(id)
    }

    @ObservationIgnored private(set) lazy var remoteDevices = makeRemoteDevices()
    @ObservationIgnored private(set) lazy var connecting = makeConnecting()

    @ObservationIgnored private(set) lazy var voiceSettings = VoiceSettingsModel { [weak self] invocation in
        await self?.run(invocation, in: "") ?? .failure(.notRunning)
    }

    @ObservationIgnored private(set) lazy var awake = KeepAwakeModel { [weak self] invocation in
        await self?.run(invocation, in: "") ?? .failure(.notRunning)
    }

    @ObservationIgnored private(set) lazy var setup = AgentSetupModel { [weak self] invocation in
        await self?.run(invocation, in: "") ?? .failure(.notRunning)
    }

    @ObservationIgnored private lazy var spelling = SpellingGuard(settings: settings)
    @ObservationIgnored private lazy var caretInk = CaretInk()
    @ObservationIgnored private(set) lazy var notifications = Notifications(
        store: ClubmatePaths.resolve().state.appending(path: "notifications.json"),
        run: { [weak self] workspace, invocation in
            await self?.run(invocation, in: workspace) ?? .failure(.notRunning)
        },
        focus: { [weak self] in self?.focus.current ?? HubFocus(appActive: false, workspace: nil) },
        workspaces: { [weak self] in self?.windows.openWorkspaces ?? [] },
        known: { [weak self] computer in Set((computer.map { id in self?.hosts.remotes.first { $0.remote == id }?.workspaces ?? [] } ?? self?.workspaceStore?.workspaces ?? []).map(\.id)) },
        workspaceName: { [weak self] workspace in self?.placeName(workspace) },
        reveal: { [weak self] workspace, session, owner, open, address in self?.focus.reveal(workspace, session: session, owner: owner, open: open, address: address, beside: true) }
    )

    @ObservationIgnored private lazy var browserHost = BrowserWindowHost(
        theme: { [weak self] in GhosttyApp.shared.theme.interface(family: self?.settings.interfaceFontFamily ?? FontFamily.terminal, fallback: self?.settings.interfaceFallbackFamily ?? "", size: self?.settings.interfaceFontSize ?? 12) },
        title: { [weak self] owner in await self?.sessionTitle(owner) }
    )

    @ObservationIgnored private var agentBrowser: AgentBrowser?

    private var browser: AgentBrowser {
        if let agentBrowser { return agentBrowser }
        let browser = AgentBrowser(
            host: browserHost,
            dataStore: { workspace in
                WKWebsiteDataStore(forIdentifier: Self.browserStoreID(workspace))
            },
            userAgent: BrowserWindowHost.userAgent(),
            screenshots: FileManager.default.temporaryDirectory.appending(path: "clubmate-browser"),
            removeDataStore: { workspace in
                try? await WKWebsiteDataStore.remove(forIdentifier: Self.browserStoreID(workspace))
            }
        )
        agentBrowser = browser
        return browser
    }

    private static func browserStoreID(_ workspace: String) -> UUID {
        AgentBrowser.dataStoreID(base: BrowserWindowHost.dataStoreID(flavor: ClubmatePaths.resolve().flavor), workspace: workspace)
    }

    var phase: ConnectionSupervisor.Phase { supervisor.phase }

    init() {
        let link = ModelLink()
        supervisor = ConnectionSupervisor(connect: { try await link.connect() }, stores: { link.model?.sessions.localStores ?? [] }, browser: true)
        updates = Updates(supervisor: supervisor)
        link.model = self
        hosts.wire = { [weak self] in self?.wire($0) }
        hosts.gone = { [weak self] in self?.lost($0) }
        wire(client)
        hosts.sync()
        trackClient()
        trackTheme()
        screenshots.came = { [weak self] in self?.offerScreenshot($0) }
        trackWorkspaces()
        windows.syncSessions()
        _ = notifications
        _ = spelling
        DictationBubble.shared.settings = settings
        voiceHotkeys.install()
        Task { try? await AgentBrowser.removeSharedStore(base: BrowserWindowHost.dataStoreID(flavor: ClubmatePaths.resolve().flavor)) }
        AppDelegate.willQuit = { [weak self] in self?.terminating() }
        AppDelegate.openInvitation = { [weak self] in self?.openInvitation($0) }
        NotificationCenter.default.addObserver(forName: NSApplication.willTerminateNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.terminating() }
        }
        NotificationCenter.default.addObserver(forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.conversationVoice?.appActivity(true)
                guard let setup = self?.setup else { return }
                Task { await setup.load(check: true) }
            }
        }
        NotificationCenter.default.addObserver(forName: NSApplication.didResignActiveNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.conversationVoice?.appActivity(false) }
        }
    }

    /// Gives a computer its way to the windows. Each closure gets the key of a workspace.
    private func wire(_ host: ClientHost) {
        host.run = { [weak self, key = host.key("")] in await self?.run($0, in: key) ?? .failure(.notRunning) }
        host.banner = { [weak self] in NSApp.keyWindow?.isSettings == true ? self?.settingsBanner : self?.sessions.existing($0)?.banner }
        host.store = { [weak self] workspace in
            guard let store = self?.sessions.existing(workspace)?.store else { return nil }
            if store.waitingRows == nil {
                store.waitingRows = { [weak self] in self?.notifications.hub.rows.filter { $0.workspace == workspace } ?? [] }
            }
            return store
        }
        host.stray = { [weak self] text in
            guard let self, let session = windows.activeWorkspace.flatMap(sessions.existing) else { return }
            session.capture.prompt.hold(text)
            session.banner.show("What you typed is in Quick Session")
        }
        host.inbox = { [weak self, remote = host.remote] in self?.notifications.subscribe($0, queue: $1, of: remote) }
        host.showInbox = { [weak self] workspace in
            guard let windows = self?.windows, let id = windows.keyWindowID,
                  windows.window(id)?.active == workspace, windows.inboxWindow != id else { return }
            windows.toggleInbox(in: id)
        }
        host.isFront = { [weak self] in self?.windows.isActive($0) ?? false }
        host.onNav = { [weak self, weak host] ref, node in
            if let self, let host { follow(ref, node: node, on: host) }
        }
        guard let computer = host.remote, let core = host.core else { return }
        host.onCatalog = { [weak self] in self?.sessions.adopt(core, of: computer) }
        host.onList = { [weak self, weak host] in
            if let self, let host { listed(host) }
        }
        host.onNotice = { [weak self] in self?.notifications.heard($0, on: computer) }
        host.connection.setConfirmationHandler { [weak self, weak host] params in
            let name = await host?.name ?? computer
            return try await ConfirmRequest.answer(params, from: name) { await self?.approve($0, $1) ?? false }
        }
    }

    /// The live list of another computer: only it says that a workspace of that computer is gone.
    private func listed(_ host: ClientHost) {
        guard let computer = host.remote else { return }
        let present = Set(host.workspaces.map(\.id))
        notifications.keep(present, on: computer)
        observe(present, on: computer)
        cacheNames(host.workspaces)
        screenshots.watch(clubmateCheckout != nil)
    }

    private func lost(_ computers: Set<String>) {
        computers.forEach(notifications.forget)
        windows.forget(windows.openWorkspaces.filter { WorkspaceKey($0).computer.map(computers.contains) == true })
    }

    func terminating() {
        windows.terminating()
        notifications.flush()
        launchCache.flush()
        hosts.shelf.flush()
        SpeedRun.end()
    }

    static func launchWorkspaceID(_ arguments: [String]) -> String? {
        guard let index = arguments.firstIndex(of: "--open-workspace"), arguments.indices.contains(index + 1) else { return nil }
        return arguments[index + 1]
    }

    func launch(_ openWindow: OpenWindowAction) {
        windows.launch(openWindow)
        supervisor.start()
        hosts.start()
        adoptTerminalSettings()
    }

    private func adoptTerminalSettings() {
        let ghostty = GhosttyApp.shared
        if let size = settings.takeLegacyTerminalFontSize(), GhosttyConfigText([ghostty.configText]).last("font-size") == nil {
            ghostty.setConfig("font-size", Self.points(size))
        }
        Task {
            try? await Task.sleep(for: .seconds(1))
            offerGhosttyImport()
        }
    }

    private func offerGhosttyImport() {
        let ghostty = GhosttyApp.shared
        guard !settings.ghosttyImportOffered, !ghostty.imported, let source = GhosttyConfigReader.systemConfig, !TestMode.current else { return }
        settings.ghosttyImportOffered = true
        let alert = NSAlert()
        alert.messageText = "Bring your Ghostty settings into Clubmate?"
        alert.informativeText = "Clubmate's terminals no longer read \(source.path(percentEncoded: false).replacingOccurrences(of: NSHomeDirectory(), with: "~")). Import copies your font, keys and other options into Clubmate's own config; colours stay on the Clubmate theme. Settings › Code and terminal can do it later too."
        alert.addButton(withTitle: "Import")
        alert.addButton(withTitle: "Not Now")
        NSApp.activate()
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        do {
            try ghostty.importSystemConfig()
        } catch {
            AppAlert.warning("Import failed: \(error.localizedDescription)")
        }
    }

    static func points(_ size: Double) -> String {
        String(format: "%g", size)
    }

    func retry() {
        guard client.connection.failure == .coreSilent, let launcher = Self.launcher else { return reopen() }
        guard !endingCore else { return }
        endingCore = true
        Task {
            do {
                try await launcher.stopSilent(paths: ClubmatePaths.resolve())
            } catch {
                clientLog.error("cannot end a core that does not answer: \(error)")
            }
            endingCore = false
            reopen()
        }
    }

    /// Dials again only the computer of this workspace.
    func retry(_ workspace: String) {
        guard let host = hosts.host(workspace), host.remote != nil else { return retry() }
        host.retry()
    }

    private func reopen() {
        supervisor.retry()
        client.retry()
    }

    var canShowLinkPanel: Bool { windows.hasWindow }

    /// `entry` is the id of a queued action: the panel opens on that one.
    func showLinkPanel(_ kind: LinkPanelModel.Kind, entry: String? = nil, in window: String?) {
        guard let window = window ?? windows.keyWindowID ?? windows.firstWindow else { return }
        windows.host(window)?.makeKeyAndOrderFront(nil)
        linkPanel.show(kind, entry: entry, in: window)
    }

    func reportProblem(_ text: String, in window: String) -> String? {
        guard let core = supervisor.client, client.connection.status.state == .online else { return client.connection.status.blocked("report") }
        let active = windows.window(window)?.active ?? ""
        let banner = sessions.existing(active)?.banner
        // The report goes out from this Mac, which knows only its own workspaces.
        let workspace = Self.here(active)
        linkPanel.close()
        Task {
            do {
                _ = try await core.call(method: "report.send", params: .object(["workspaceId": .string(workspace), "text": .string(text)]), timeout: .seconds(11 * 60))
            } catch {
                banner?.show((error as? ClubmateError)?.message ?? "\(error)")
            }
        }
        return nil
    }

    func showLog() {
        guard !TestMode.current else { return }
        NSWorkspace.shared.open(ClubmatePaths.resolve().state.appending(path: "core.log"))
    }

    var startWait: StartupWait {
        supervisor.client != nil && phase == .ready ? .workspace : .core
    }

    var startFailure: String? {
        if case .failed(let message) = phase { return message }
        if workspaceStore == nil, client.connection.failure == .coreSilent { return client.connection.words?.detail }
        return nil
    }

    private var conversationVoice: VoiceController? {
        sessions.all.lazy.map(\.voice).first { $0.ownsConversation }
    }

    func voicePress() -> VoiceHotkeys.Press {
        if windows.activeWorkspace.map({ WorkspaceKey($0).isLocal }) == false, conversationVoice == nil { return .pass }
        let session = windows.activeWorkspace.flatMap(sessions.existing)
        if let running = sessions.all.lazy.map(\.voice).first(where: { $0.active && $0.dictating }) { return .talk(running) }
        if let voice = session?.voice, voice.active, !voice.inConversation { return .talk(voice) }
        let field = FocusedField(in: NSApp.keyWindow)
        let target = field.target(in: session)
        let voice = target.isField || session?.voice.active == true ? session?.voice : conversationVoice ?? session?.voice
        switch target.press(voiceOn: target.isField ? voiceSettings.isOn : voiceSettings.talks, workspace: voice != nil) {
        case .pass: return .pass
        case .talk: return voice.map(VoiceHotkeys.Press.talk) ?? .pass
        case .swallow(let note):
            if let note { DictationBubble.shared.show(.note(note), over: field.window) { field.frame } }
            return .swallow
        }
    }

    func voiceClick(_ voice: VoiceController, mic: RowMenuAnchor) {
        switch voicePress() {
        case .swallow: return
        case .pass where voiceSettings.dictationOnly:
            DictationBubble.shared.show(.note(DictationTarget.fieldNote), over: mic.view?.window) { mic.view.flatMap { FocusedField.screen($0.bounds, of: $0) } }
        case .pass, .talk: voice.press(at: ProcessInfo.processInfo.systemUptime)
        }
    }

    func toggleVoiceMode() {
        guard let workspace = windows.activeWorkspace, let session = sessions.existing(workspace) else { return }
        guard WorkspaceKey(workspace).isLocal else { return session.banner.show("Voice works only in a workspace of this Mac") }
        let viewed = session.agentSessionInView
        Task {
            if let error = await session.voice.toggleConversation(session: viewed) { session.banner.show(error) }
        }
    }

    func revealSession(_ session: String, in workspace: String) {
        focus.reveal(workspace, session: session, owner: nil)
    }

    func openPage(_ target: PageTarget) {
        focus.reveal(target.workspace, session: nil, owner: nil, open: target.open)
    }

    private func follow(_ ref: ScreenRef, node: String?, on host: ClientHost) {
        let workspace = host.key(ref.workspace.workspace)
        // The core has checked the caller and delivered this navigation to this device.
        // App settings have no workspace store to mark as active.
        if host.remote == nil, workspace.isEmpty, ["secrets.settings", "secrets.edit"].contains(ref.route),
           let screens = client.screens(""), screens.ref == ref.workspace {
            screens.openSettings(ref, plugin: "secrets")
            showSettings(of: "secrets")
            return
        }
        if host.remote == nil, ref.route == ScreenRoute.review, let owner = windows.activeWorkspace {
            client.screens("")?.openReview(ref, in: owner)
            return
        }
        if let screens = host.screens(ref.workspace.workspace), screens.behaviour(ref).copies { return screens.openDoc(ref) }
        guard SectionRoute.panes.contains(ref.route) || sessions.existing(workspace)?.store?.userActed == true else {
            clientLog.notice("\(ref.route) came with no act of the user: the page stays")
            return
        }
        if ref.route == ScreenRoute.trigger {
            return focus.open(.trigger(ref.params[ScreenRoute.id] ?? ""), in: workspace, restored: false)
        }
        if ref.route == TerminalsSection.listSlot, let root = ref.params["root"], !root.isEmpty {
            sessions.existing(workspace)?.store?.terminalList = root
            return
        }
        if SectionRoute.of(ScreenRoute.section(ref.route)) != nil {
            host.screens(ref.workspace.workspace)?.push(ref)
            if let node, let store = sessions.existing(workspace)?.store { store.focus(slot: store.mainFocus, node: node) }
            return
        }
        guard let page = WorkspacePage(section: ScreenRoute.section(ref.route)) else {
            clientLog.notice("no Mac page draws \(ref.route)")
            return
        }
        host.screens(ref.workspace.workspace)?.push(ref)
        focus.open(.settings(page, row: page == .cron ? ref.params[ScreenRoute.id] : nil), in: workspace, restored: false)
    }

    private func touch(_ workspaceID: String) {
        notifications.focusChanged()
        let key = WorkspaceKey(workspaceID)
        guard let client = key.isLocal ? supervisor.client : hosts.host(workspaceID)?.core else { return }
        Task {
            try? await client.touchWorkspace(key.workspace)
            if key.isLocal { try? await workspaceStore?.load() }
        }
    }

    var terminalFontSize: Double {
        GhosttyApp.shared.configFontSize
    }

    func stepFont(_ delta: Double, panes: PaneFocus?, store: WindowShell?) {
        guard let pane = fontPane(panes, store) else {
            GhosttyApp.shared.setConfig("font-size", Self.points(AppSettings.fontSteps(current: terminalFontSize, delta: delta, range: AppSettings.terminalFontRange)))
            return
        }
        settings.stepPaneFont(pane, by: delta)
    }

    func resetFont(panes: PaneFocus?, store: WindowShell?) {
        guard let pane = fontPane(panes, store) else {
            GhosttyApp.shared.setConfig("font-size", nil)
            return
        }
        settings.resetPaneFont(pane)
    }

    private func fontPane(_ panes: PaneFocus?, _ store: WindowShell?) -> String? {
        guard let slot = panes?.fontSlot, let store else { return nil }
        return PaneFont.key(slot: slot, composer: store.hasComposer(slot))
    }

    func run(_ invocation: CommandInvocation, in workspace: String) async -> Result<JSONValue, ClubmateError> {
        let key = WorkspaceKey(workspace)
        guard let client = key.isLocal ? supervisor.client : hosts.host(workspace)?.core else { return .failure(.notRunning) }
        do {
            return .success(try await client.commandRun(id: invocation.id, workspaceID: key.workspace, args: invocation.args))
        } catch let error as ClubmateError {
            return .failure(error)
        } catch {
            return .failure(.protocolError("\(error)"))
        }
    }

    private var defaultWorkspace: String? {
        windows.activeWorkspace.flatMap { WorkspaceKey($0).isLocal ? $0 : nil } ?? workspaceStore?.workspaces.first?.id
    }

    /// The id for a call to the core of this Mac: it knows no workspace of another computer.
    static func here(_ workspace: String) -> String {
        WorkspaceKey(workspace).isLocal ? workspace : ""
    }

    /// The workspaces of all computers. Those of a computer that is offline are from its last list.
    var workspaces: [Workspace] {
        (workspaceStore?.workspaces ?? []) + hosts.remotes.flatMap(\.workspaces)
    }

    /// Where a screenshot of Clubmate goes: the workspace in use when it has a checkout, else another one of this Mac. The file goes to another computer only from a workspace of that computer.
    private var clubmateCheckout: (workspace: String, folder: String)? {
        let ids = [windows.activeWorkspace].compactMap(\.self) + (windows.openWorkspaces.sorted() + workspaces.map(\.id)).filter { WorkspaceKey($0).isLocal }
        for id in ids {
            let folders = workspace(id)?.folders.filter { !$0.missing }.map(\.path) ?? []
            if let folder = ClubmateCheckout.folder(in: folders) { return (id, folder) }
        }
        return nil
    }

    /// Fixed when the offer is made, so the file goes where the bar says.
    func offerScreenshot(_ file: URL) {
        guard let checkout = clubmateCheckout else { return }
        screenshots.offer(ScreenshotOffer.Shot(file: file, workspace: checkout.workspace, folder: checkout.folder, place: placeName(checkout.workspace) ?? "Clubmate"))
    }

    func sendScreenshot(_ shot: ScreenshotOffer.Shot) {
        screenshots.dismiss()
        windows.open(shot.workspace)
        sessions.existing(shot.workspace)?.newSession(with: shot.file, root: shot.folder)
    }

    func workspace(_ id: String) -> Workspace? {
        (WorkspaceKey(id).isLocal ? workspaceStore?.workspaces : hosts.host(id)?.workspaces)?.first { $0.id == id }
    }

    func commands(in workspace: String?) -> [Command] {
        guard let workspace, let host = hosts.host(workspace), host.remote != nil else { return commands }
        return host.commands(in: workspace)
    }

    /// The computer of a workspace. Nil on this Mac.
    func computer(of workspace: String) -> PlaceComputer? {
        guard !WorkspaceKey(workspace).isLocal, let host = hosts.host(workspace) else { return nil }
        return PlaceComputer(name: host.name, symbol: host.symbol)
    }

    /// Two computers can have workspaces with the same name, so the name of the other one stands beside it.
    func placeName(_ id: String) -> String? {
        workspace(id).map { workspace in [workspace.name, computer(of: id)?.name].compactMap(\.self).joined(separator: PlaceComputer.separator) }
    }

    func newFolders(_ id: String) -> [Workspace.Folder] {
        WorkspaceKey(id).isLocal ? workspace(id)?.folders.filter { !$0.seen } ?? [] : []
    }

    func markFoldersSeen(_ id: String) {
        guard let client = supervisor.client, WorkspaceKey(id).isLocal else { return }
        let folders = newFolders(id)
        Task {
            for folder in folders {
                try? await client.markFolderSeen(id, path: folder.path)
            }
        }
    }

    private static var launcher: CoreLauncher? {
        Bundle.main.resourceURL.map { CoreLauncher(cliPath: $0.appending(path: "bin/clubmate"), bundledVersion: Bundle.main.clubmateVersion, bundle: Bundle.main.bundleURL) }
    }

    fileprivate func connect() async throws -> CoreClient {
        guard let launcher = Self.launcher else {
            throw ClubmateError.coreStartFailed("bundled clubmate CLI not found")
        }
        let paths = ClubmatePaths.resolve()
        let client = try await SpeedRun.connecting {
            let started = try await launcher.ensureRunning(paths: paths)
            return (try await CoreClient.signedIn(paths: paths, build: Bundle.main.clubmateVersion), started)
        }
        client.confirmHandler = { [weak self] request, expiry in await self?.approve(request, expiry) ?? false }
        client.reportHandler = { [weak self] request, expiry in await self?.report(request, expiry) ?? .unanswered(request, reason: ReportReply.noWindow) }
        client.browserHandler = { [weak self] call in
            guard let self else { throw ClubmateError.notRunning }
            return try await self.browser.handle(call)
        }
        client.boardHandler = { request in
            do {
                let url = URL(fileURLWithPath: request.path)
                let image = try await BoardRenderer.shared.render(file: url, root: URL(fileURLWithPath: request.root, isDirectory: true), width: request.width, height: request.height, maxBytes: request.maxBytes)
                return BoardRenderReply(png: image.png, width: image.width, height: image.height, broken: image.broken)
            } catch let error as BoardError {
                throw BoardRenderError(message: error.description)
            } catch {
                throw BoardRenderError(message: "the page could not be drawn: \(error.localizedDescription)")
            }
        }
        if TestMode.current {
            client.snapshotHandler = { try await TestHarness.shared.snapshot($0) }
            client.presentHandler = { try TestHarness.shared.present($0) }
            client.keyHandler = { try await TestHarness.shared.key($0) }
            client.pointerHandler = { try await TestHarness.shared.pointer($0) }
            client.latencyHandler = { _ in InputLatency.take() }
            try await TestHarness.shared.holdStart(client)
        }
        do {
            let commands = try await client.commandList()
            let store = WorkspacesStore(client: client)
            try await store.start()
            await workspaceStore?.stop()
            workspaceStore = store
            self.commands = commands
            listen(client)
            windows.restore(store.workspaces) { hosts.knows($0) }
            if let id = launchWorkspace {
                launchWorkspace = nil
                windows.open(id)
            }
            return client
        } catch {
            await client.close()
            throw error
        }
    }

    private func approve(_ request: ConfirmRequest, _ expiry: ConfirmExpiry) async -> Bool {
        if TestMode.current, !TestHarness.approvals { return false }
        let window = windows.attentionWindow.map { $0.attachedSheet?.identifier == ReportSheet.windowID ? $0.attachedSheet ?? $0 : $0 }
        let attention = NSApp.requestUserAttention(.criticalRequest)
        defer { NSApp.cancelUserAttentionRequest(attention) }
        let font = GhosttyApp.shared.theme.nsMono(size: settings.interfaceFontSize, bold: false)
        return await Confirmation.ask(request, font: font, window: window, expiry: expiry)
    }

    private func trackWorkspaces() {
        guard let listed = withObservationTracking({ workspaceStore?.workspaces }, onChange: { [weak self] in
            Task { @MainActor in self?.trackWorkspaces() }
        }) else { return }
        let present = Set(listed.map(\.id))
        notifications.keep(present)
        launchCache.recentCount = min(Workspace.recents(listed).count, WelcomeView.recentPlaceholders)
        cacheNames(listed)
        observe(present, on: nil)
        screenshots.watch(clubmateCheckout != nil)
    }

    /// Closes the open workspaces that the list of their own computer has lost.
    private func observe(_ present: Set<String>, on computer: String?) {
        let workspaces = windows.openWorkspaces
        presence = presence.filter { workspaces.contains($0.key) }
        let gone = workspaces.filter { WorkspaceKey($0).computer == computer && presence[$0, default: WorkspacePresence()].observe(present.contains($0)) }
        guard !gone.isEmpty else { return }
        windows.forget(gone)
    }

    private func cacheNames(_ listed: [Workspace]) {
        for workspace in listed where windows.openWorkspaces.contains(workspace.id) {
            launchCache.update(workspace.id) { $0.name = workspace.name }
        }
    }

    private func trackClient() {
        guard let client = withObservationTracking({ supervisor.client }, onChange: { [weak self] in
            Task { @MainActor in self?.trackClient() }
        }) else { return }
        self.client.hurry()
        sessions.adopt(client)
        notifications.adopt(client)
    }

    private func trackTheme() {
        _ = withObservationTracking({ GhosttyApp.shared.theme }, onChange: { [weak self] in
            Task { @MainActor in self?.trackTheme() }
        })
        caretInk.refresh()
    }

    private func listen(_ client: CoreClient) {
        openRequests?.cancel()
        let requests = client.workspaceOpenRequests()
        openRequests = Task { [weak self] in
            for await id in requests {
                self?.windows.open(id)
            }
        }
        gitChanges?.cancel()
        gitChanges = Task { [weak self] in
            await WorktreeModel.follow(client) { event in
                guard let session = self?.sessions.existing(event.workspace) else { return }
                Task { await session.worktrees.receive(event) }
            }
        }
        usageChanges?.cancel()
        usageChanges = Task { [weak self] in
            guard let usage = self?.client.usage else { return }
            await usage.follow(client)
        }
        awakeChanges?.cancel()
        awakeChanges = Task { [weak self] in
            guard let awake = self?.awake else { return }
            await awake.follow(client)
        }
        setupChanges?.cancel()
        setupChanges = Task { [weak self] in
            guard let setup = self?.setup else { return }
            await setup.follow(client)
        }
        remoteChanges?.cancel()
        remoteChanges = Task { [weak self] in
            guard let remote = self?.remoteDevices else { return }
            await remote.follow(client)
        }
        computerChanges?.cancel()
        computerChanges = Task { [weak self] in
            guard let remote = self?.remoteDevices else { return }
            for await id in Observations({ remote.pairReady ? remote.status?.computer?.id : nil }) {
                if let id { self?.hosts.local.proved(id) }
            }
        }
        voiceSettingsChanges?.cancel()
        voiceSettingsChanges = Task { [weak self] in
            guard let voiceSettings = self?.voiceSettings else { return }
            await voiceSettings.follow(client)
        }
        voiceChanges?.cancel()
        voiceChanges = Task { [weak self] in
            guard let events = try? await client.busEvents(pattern: VoiceController.changedTopic) else { return }
            for await event in events {
                self?.sessions.all.forEach { $0.voice.busEvent(event) }
            }
        }
        voiceConversationChanges?.cancel()
        voiceConversationChanges = Task { [weak self] in
            guard let events = try? await client.busEvents(pattern: VoiceController.conversationTopic) else { return }
            for session in self?.sessions.all ?? [] { await session.voice.loadConversation(connect: true) }
            for await event in events {
                self?.sessions.all.forEach { $0.voice.conversationEvent(event) }
            }
        }
        editorChanges?.cancel()
        editorChanges = Task { [weak self] in
            await self?.editors.follow(client)
        }
        pluginChanges?.cancel()
        pluginChanges = Task { [weak self] in
            guard let events = try? await client.busEvents(pattern: Topic.pluginChanged) else { return }
            await self?.reloadCommands(client)
            for await _ in events {
                await self?.reloadCommands(client)
                await self?.client.usage.load()
                await self?.awake.load()
                await self?.remoteDevices.load()
                await self?.voiceSettings.load()
            }
        }
        browserClosing.forEach { $0.cancel() }
        browserClosing = [Topic.agentsChanged, Topic.sessionRemoved, Topic.workspaceDeleted].map { topic in
            Task { [weak self] in
                guard let events = try? await client.busEvents(pattern: topic) else { return }
                for await event in events {
                    if let owner = AgentBrowser.owner(closedBy: event) { self?.agentBrowser?.close(owner: owner) }
                    if let workspace = AgentBrowser.workspace(deletedBy: event) {
                        CaptureDraftStore(defaults: TestMode.defaults, workspace: workspace).remove()
                        await self?.agentBrowser?.remove(workspace: workspace)
                    }
                }
            }
        }
    }

    private func sessionTitle(_ owner: String) async -> String? {
        for workspace in windows.openWorkspaces where WorkspaceKey(workspace).isLocal {
            guard case .success(let sessions) = await run(CommandInvocation(id: "agents.sessions"), in: workspace) else { continue }
            if let title = sessions.arrayValue?.first(where: { $0["id"]?.stringValue == owner })?["title"]?.stringValue { return title }
        }
        return nil
    }

    private func makeConnecting() -> Connecting {
        #if DEBUG
        if let state = TestHarness.remoteFixture { return DevicesPreview.connecting(state) }
        #endif
        return Connecting(source: hosts.connections)
    }

    func showConnections() {
        showSettings(SettingsRequest(.phone))
    }

    /// A link that was clicked shows its review. Only the button connects.
    private func openInvitation(_ link: String) {
        showConnections()
        connecting.open(link)
    }

    private func makeRemoteDevices() -> RemoteDevicesModel {
        #if DEBUG
        if let state = TestHarness.remoteFixture { return DevicesPreview.model(state) }
        #endif
        return RemoteDevicesModel(
            run: { [weak self] invocation in
                await self?.run(invocation, in: self?.defaultWorkspace ?? "") ?? .failure(.notRunning)
            },
            confirm: { ask in await Confirmation.ask(ask.message, detail: ask.detail, action: ask.action, destructive: ask.destructive) }
        )
    }

    private func reloadCommands(_ client: CoreClient) async {
        guard let commands = try? await client.commandList(), !Task.isCancelled, commands != self.commands else { return }
        self.commands = commands
    }
}

@MainActor
private final class ModelLink {
    weak var model: AppModel?

    func connect() async throws -> CoreClient {
        guard let model else { throw ClubmateError.notRunning }
        return try await model.connect()
    }
}

extension Bundle {
    var clubmateVersion: String {
        BuildInfo.display(
            version: infoDictionary?["CFBundleShortVersionString"] as? String ?? "",
            commit: infoDictionary?["ClubmateCommit"] as? String ?? ""
        )
    }
}
