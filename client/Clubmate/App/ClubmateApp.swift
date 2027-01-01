import AppKit
import SwiftUI

import ClubmateDocument
import ClubmateClient
import ClubmateKit

@main
enum Launch {
    static func main() {
        let process = ProcessInfo.processInfo
        if AgentLaunch.refused(env: process.environment, parent: getppid(), testMode: TestMode.current) {
            let cli = Bundle.main.resourceURL?.appending(path: "bin/clubmate").path(percentEncoded: false) ?? "clubmate"
            FileHandle.standardError.write(Data((AgentLaunch.hint(cli: cli) + "\n").utf8))
            exit(EX_USAGE)
        }
        ClubmateApp.main()
    }
}

struct ClubmateApp: App {
    private let fonts = BundledFonts.register()
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var app = AppModel()

    var body: some Scene {
        WindowGroup("Workspace", for: String.self) { $windowID in
            AppWindowRoot(app: app, windowID: $windowID)
        }
        .defaultSize(width: 1100, height: 700)
        .windowStyle(.hiddenTitleBar)
        .handlesExternalEvents(matching: app.windows.launched ? [] : ["*"])
        .commands { WorkspaceCommands(app: app, windows: app.windows, actions: app.actions) }

        Settings {
            SettingsView(settings: app.settings)
                .environment(app)
                .modifier(SettingsTheme(settings: app.settings))
        }
    }
}

struct SettingsTheme: ViewModifier {
    let settings: AppSettings

    func body(content: Content) -> some View {
        content.environment(\.theme, GhosttyApp.shared.theme.interface(family: settings.interfaceFontFamily, fallback: settings.interfaceFallbackFamily, size: settings.interfaceFontSize))
    }
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    private let closeKey = CloseKeyOwner()

    func applicationDidFinishLaunching(_ notification: Notification) {
        if TestMode.current, let style = UserDefaults.standard.volatileDomain(forName: UserDefaults.argumentDomain)["AppleInterfaceStyle"] as? String {
            NSApp.appearance = NSAppearance(named: style == "Dark" ? .darkAqua : .aqua)
        }
        AppRun.start()
        if TestMode.current { TestHarness.shared.start() }
        SpeedRun.start()
        InputLatency.start()
        WindowFrameCleanup.start()
        closeKey.start()
        MenuExtraKeys.install()
    }

    func applicationWillTerminate(_ notification: Notification) {
        AppRun.end()
    }

    func application(_ application: NSApplication, open urls: [URL]) {
        if let invitation = urls.lazy.compactMap(PairingLink.invitation(in:)).first {
            AppDelegate.openInvitation?(invitation)
        }
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        false
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        AppDelegate.willQuit?()
        return .terminateNow
    }

    @MainActor static var willQuit: (() -> Void)?
    @MainActor static var openInvitation: ((String) -> Void)?
}

@MainActor
private final class CloseKeyOwner {
    static let paneTitle = "Close Pane"
    static let windowTitle = "Close Window"

    private var pending = false

    func start() {
        for name in [NSMenu.didAddItemNotification, NSMenu.didChangeItemNotification] {
            NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.schedule() }
            }
        }
        _ = LocalEvents.monitor(.keyDown) { [weak self] event in
            self?.claim(event)
            return false
        }
        schedule()
    }

    private func claim(_ event: NSEvent) {
        guard event.modifierFlags.intersection([.command, .control, .option, .shift]) == .command, event.keyCode == 13 || event.charactersIgnoringModifiers == "w" else { return }
        for menu in NSApp.mainMenu?.items.compactMap(\.submenu) ?? [] {
            menu.delegate?.menuNeedsUpdate?(menu)
            menu.update()
        }
        apply()
    }

    private func schedule() {
        guard !pending else { return }
        pending = true
        DispatchQueue.main.async { [weak self] in
            self?.pending = false
            self?.apply()
        }
    }

    private func apply() {
        for item in NSApp.mainMenu?.items.compactMap(\.submenu).flatMap(\.items) ?? [] where item.keyEquivalentModifierMask == .command {
            if item.action == #selector(NSWindow.performClose(_:)), item.keyEquivalent == "w" {
                item.keyEquivalent = ""
            } else if [Self.paneTitle, Self.windowTitle].contains(item.title), item.keyEquivalent != "w" {
                item.keyEquivalent = "w"
            }
        }
    }
}

private struct WorkspaceCommands: Commands {
    let app: AppModel
    let windows: WindowRouter
    let actions: WorkspaceActions

    @FocusedValue(\.workspaceSession) private var session
    @FocusedValue(\.workspaceWindowID) private var windowID

    private var store: WindowShell? {
        session?.store
    }

    private var active: String? {
        windowID.flatMap(windows.window)?.active
    }

    private var welcome: Bool {
        windowID != nil && active == nil
    }

    private var recents: [Workspace] {
        Array(Workspace.recents(app.workspaces, hiddenBefore: app.settings.recentsClearedAt).prefix(10))
    }

    private var homeName: String {
        Workspace.home(in: app.workspaceStore?.workspaces ?? [])?.name ?? "Home"
    }

    /// The folders and the name of a workspace change on its own computer.
    private var activeIsHere: Bool {
        active.map { WorkspaceKey($0).isLocal } ?? false
    }

    private var activeIsHome: Bool {
        active.flatMap(app.workspace)?.home == true
    }

    var body: some Commands {
        CommandGroup(replacing: .appInfo) {
            Button("About Clubmate") { showAbout() }
            Button("Check for Updates") { app.updates.check() }
                .disabled(!app.updates.canCheck)
            Button("Install “\(CommandLineTool.name(flavor: CommandLineTool.bundleFlavor()))” Command") { CLIInstaller.install() }
        }
        CommandGroup(after: .appSettings) {
            Button(app.awake.state?.mode == nil ? "Keep Mac Awake Until Turned Off" : "Turn Off Keep Awake") { Task { await app.awake.toggle() } }
                .keyboardShortcut(AppShortcuts.keepAwake)
                .disabled(app.awake.state == nil)
            Button("Pair iPhone or iPad") { pairDevice() }
                .disabled(windowID == nil || !app.commands.contains { $0.id == PaletteAction.pairCommand })
        }
        CommandGroup(replacing: .newItem) {
            Button("New") { newItem() }
                .keyboardShortcut(AppShortcuts.new)
                .disabled(store == nil && !welcome)
            Button("Quick Session") { shortcut(.capture) }
                .keyboardShortcut(AppShortcuts.capture)
                .disabled(session == nil)
            Button("New Home Terminal") { actions.newHomeTerminal(in: windowID) }
                .keyboardShortcut(AppShortcuts.newHomeTerminal)
            Button("Open Folder") { actions.openFolder(in: windowID) }
                .keyboardShortcut(AppShortcuts.openFolder)
            Menu("Open Recent") {
                Button { actions.openHome(in: windowID) } label: {
                    Label(homeName, systemImage: "house")
                }
                .keyboardShortcut(AppShortcuts.openHome)
                Divider()
                ForEach(recents, id: \.id) { workspace in
                    Button { windows.open(workspace.id, in: windowID) } label: {
                        if let computer = app.computer(of: workspace.id) {
                            Label(app.placeName(workspace.id) ?? workspace.name, systemImage: computer.symbol)
                        } else {
                            Text(workspace.name)
                        }
                    }
                }
                if !recents.isEmpty { Divider() }
                Button("Clear Menu") { app.settings.recentsClearedAt = Date() }
                    .disabled(recents.isEmpty)
            }
            Button("Open Doc") { session?.chooseDoc() }
                .keyboardShortcut(AppShortcuts.openDoc)
                .disabled(session == nil || !app.commands(in: active).contains { $0.id == DocsPicker.listCommand })
            Button("Switch Popup Focus") { session?.switchPopupFocus() }
                .keyboardShortcut(AppShortcuts.switchPopupFocus)
                .disabled(session?.popup == nil)
            Divider()
            Button("Add Folder to Workspace") { active.map(actions.addFolder) }
                .disabled(!activeIsHere)
            Button("Rename Workspace") { active.map(actions.rename) }
                .disabled(!activeIsHere)
            Button("Close Workspace") { closeWorkspace() }
                .disabled(active == nil)
            Button("Remove Workspace") { active.map(actions.remove) }
                .disabled(!activeIsHere || activeIsHome)
            Divider()
            Button(ending?.title ?? "Close Session") { [session, ending] in ending.map { session?.end($0) } }
                .keyboardShortcut(AppShortcuts.closeSession)
                .disabled(ending == nil)
            Button(session != nil ? CloseKeyOwner.paneTitle : CloseKeyOwner.windowTitle) { closePane() }
                .keyboardShortcut(AppShortcuts.close)
            if session != nil {
                Button(CloseKeyOwner.windowTitle) { NSApp.keyWindow?.performClose(nil) }
                    .keyboardShortcut(AppShortcuts.closeWindow)
            }
        }
        CommandGroup(replacing: .printItem) {}
        CommandGroup(before: .toolbar) {
            Button("Command Palette") { shortcut(.palette) }
                .keyboardShortcut(AppShortcuts.palette)
                .disabled(session == nil)
            Button("Toggle Chat") { store?.toggleChat() }
                .keyboardShortcut(AppShortcuts.toggleChat)
                .disabled(store == nil)
            Button("Toggle Sidebar") { Motion.disclose { store?.toggleSidebar() } }
                .keyboardShortcut(AppShortcuts.toggleSidebar)
                .disabled(store == nil)
            Button("Session and Editor") { store?.toggleCode() }
                .keyboardShortcut(AppShortcuts.scratch)
                .disabled(store == nil)
            Divider()
            Button("Pane on the Left") { store?.walk(-1, side: app.settings.sidebarSide) }
                .keyboardShortcut(AppShortcuts.paneLeft)
                .disabled(store == nil)
            Button("Pane on the Right") { store?.walk(1, side: app.settings.sidebarSide) }
                .keyboardShortcut(AppShortcuts.paneRight)
                .disabled(store == nil)
            Divider()
            Button("Terminal") { session?.toggleTerminal() }
                .keyboardShortcut(AppShortcuts.terminal)
                .disabled(store == nil)
            Button("New Terminal in Worktree") { session?.newWorktreeTerminal() }
                .keyboardShortcut(AppShortcuts.secondTerminal)
                .disabled(store == nil)
            Button("Pane Keys") { session?.panes.keysShown.toggle() }
                .keyboardShortcut(AppShortcuts.keys)
                .disabled(store == nil)
            Divider()
            Button("Increase Font Size") { app.stepFont(1, panes: session?.panes, store: store) }
                .keyboardShortcut(AppShortcuts.fontIncrease)
            Button("Decrease Font Size") { app.stepFont(-1, panes: session?.panes, store: store) }
                .keyboardShortcut(AppShortcuts.fontDecrease)
            Button("Reset Font Size") { app.resetFont(panes: session?.panes, store: store) }
                .keyboardShortcut(AppShortcuts.fontReset)
        }
        CommandGroup(after: .windowArrangement) {
            Button("Next Workspace") { windowID.map(windows.next) }
                .keyboardShortcut(AppShortcuts.nextWorkspace)
                .disabled(!canSwitchWorkspace)
            Button("Previous Workspace") { windowID.map(windows.previous) }
                .keyboardShortcut(AppShortcuts.previousWorkspace)
                .disabled(!canSwitchWorkspace)
            Button("Next Session") { show { AgentsSection.step(1, commands: $1) } }
                .keyboardShortcut(AppShortcuts.nextSession)
                .disabled(!canStepSession)
            Button("Previous Session") { show { AgentsSection.step(-1, commands: $1) } }
                .keyboardShortcut(AppShortcuts.previousSession)
                .disabled(!canStepSession)
            Button("Next Session That Needs You") { show { AgentsSection.needs(1, commands: $1) } }
                .keyboardShortcut(AppShortcuts.nextNeeds)
                .disabled(!canJumpSession)
            Button("Previous Session That Needs You") { show { AgentsSection.needs(-1, commands: $1) } }
                .keyboardShortcut(AppShortcuts.previousNeeds)
                .disabled(!canJumpSession)
            Button("Answer What Needs You") { show { AgentsSection.decide(commands: $1) } }
                .keyboardShortcut(AppShortcuts.decide)
                .disabled(!canJumpSession)
            Button("Open Items Queue") { show { AgentsSection.openToggle(commands: $1) } }
                .keyboardShortcut(AppShortcuts.openItems)
                .disabled(!canJumpSession)
            Menu("Go to Session") {
                ForEach(1..<10, id: \.self) { index in
                    Button("Session \(index)") { show { AgentsSection.jump(index, commands: $1) } }
                        .keyboardShortcut(AppShortcuts.jumpSession, key: AppShortcuts.jumpSession(index))
                        .disabled(!canJumpSession)
                }
            }
            Button("Workspace Switcher") { windowID.map(windows.toggleSwitcher) }
                .keyboardShortcut(AppShortcuts.workspaceSwitcher)
                .disabled(windowID == nil)
            Button("Notifications") { windowID.map(windows.toggleInbox) }
                .keyboardShortcut(AppShortcuts.notifications)
                .disabled(windowID == nil)
        }
        CommandGroup(after: .help) {
            Button("Check connection") { app.showLinkPanel(.check, in: windowID) }
                .disabled(!app.canShowLinkPanel)
            Button(Diagnostics.title) { app.collectDiagnostics() }
            if app.startFailure != nil {
                Button("Retry Core") { app.retry() }
                    .keyboardShortcut(AppShortcuts.retry)
            }
        }
        CommandMenu("Dock") {
            ForEach(1..<10, id: \.self) { index in
                Button(sectionTitle(index)) { session?.pickDock(index, plugins: dockPlugins.map(\.id)) }
                    .keyboardShortcut(AppShortcuts.dockSlot, key: AppShortcuts.dockSlot(index))
                    .disabled(section(index) == nil)
            }
        }
    }

    private func shortcut(_ overlay: WorkspaceOverlay) {
        guard let session else { return }
        if session.overlay == overlay, let window = NSApp.keyWindow, OverlayFocus.focusIfUnfocused(in: window) { return }
        if overlay == .capture, session.overlay != .capture, !session.startsHere(.session, commands: app.commands(in: active)) { return }
        session.toggle(overlay)
    }

    private var canStepSession: Bool {
        store != nil && AgentsSection.step(1, commands: app.commands(in: active)) != nil
    }

    private var canJumpSession: Bool {
        store != nil && AgentsSection.jump(1, commands: app.commands(in: active)) != nil
    }

    private var canSwitchWorkspace: Bool {
        (windowID.flatMap(windows.window)?.workspaces.count ?? 0) > 1
    }

    private func pairDevice() {
        guard let windowID else { return }
        Task { await app.remoteDevices.pair(in: windowID) }
    }

    private func newItem() {
        guard store != nil else { return actions.newHomeTerminal(in: windowID) }
        guard let session, let store else { return }
        session.new(store.newTarget, commands: app.commands(in: active))
    }

    private func closeWorkspace() {
        guard let windowID, let active else { return }
        windows.closeWorkspace(active, in: windowID)
    }

    private var ending: WorkspaceSession.Ending? {
        session?.ending(commands: app.commands(in: active))
    }

    private func closePane() {
        guard let session else {
            NSApp.keyWindow?.performClose(nil)
            return
        }
        session.closeKey()
    }

    private func showAbout() {
        NSApplication.shared.orderFrontStandardAboutPanel(options: [.applicationVersion: Bundle.main.clubmateVersion, .version: ""])
    }

    private func show(_ resolve: (WindowShell, [Command]) -> CommandInvocation?) {
        guard let session, let store else { return }
        session.show(resolve(store, app.commands(in: active)))
    }

    private func run(_ resolve: (WindowShell, [Command]) -> CommandInvocation?) {
        guard let session, let store else { return }
        session.run(resolve(store, app.commands(in: active)))
    }

    private var dockPlugins: [LaunchSection] {
        guard let session else { return [] }
        guard session.ready, let store = session.store else { return app.settings.ordered(session.launchSections).filter { $0.sidebar && $0.id != TerminalsSection.id } }
        return store.dockPlugins.map { LaunchSection(id: $0.id, title: $0.title, icon: $0.icon) }
    }

    private func section(_ index: Int) -> LaunchSection? {
        let plugins = dockPlugins
        return plugins.indices.contains(index - 1) ? plugins[index - 1] : nil
    }

    private func sectionTitle(_ index: Int) -> String {
        section(index)?.title ?? "Plugin \(index)"
    }
}

extension WindowShell {
    var mainTree: SDUINode? {
        activity.flatMap(viewSlot(of:)).flatMap { slot($0)?.tree }
    }
}

enum WindowFrameCleanup {
    static let groupType = WindowGroup<PresentedWindowContent<String, AppWindowRoot>>.self

    static func start() {
        let prefix = WindowFrameDefaults.currentPrefix(groupType: groupType)
        Task.detached(priority: .utility) {
            WindowFrameDefaults.removeStale(currentPrefix: prefix)
        }
    }
}
