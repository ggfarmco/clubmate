import AppKit
import SwiftUI

import ClubmateDocument
import ClubmateKit

@main
struct ClubmateApp: App {
    private let fonts = BundledFonts.register()
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var app = AppModel()

    private let gallery = CommandLine.arguments.contains("--sdui-gallery")

    #if DEBUG
    private let devicesPreview = DevicesPreview.state

    private func preview(_ state: String) -> some View {
        DevicesPreviewView(state: state)
    }
    #else
    private let devicesPreview: String? = nil

    private func preview(_ state: String) -> some View {
        EmptyView()
    }
    #endif

    var body: some Scene {
        WindowGroup("Workspace", for: String.self) { $windowID in
            Group {
                if gallery {
                    GalleryView().eventBanner()
                } else if let state = devicesPreview {
                    preview(state)
                } else {
                    WorkspaceWindow(windowID: $windowID)
                }
            }
            .environment(app)
            .environment(app.windows)
            .environment(app.actions)
            .modifier(SettingsTheme(settings: app.settings))
        }
        .defaultSize(width: 1100, height: 700)
        .windowStyle(.hiddenTitleBar)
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
        if TestMode.current, UserDefaults.standard.volatileDomain(forName: UserDefaults.argumentDomain)["AppleInterfaceStyle"] as? String == "Dark" {
            NSApp.appearance = NSAppearance(named: .darkAqua)
        }
        if TestMode.current { TestHarness.shared.start() }
        InputLatency.start()
        closeKey.start()
        MenuExtraKeys.install()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        false
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        AppDelegate.willQuit?()
        return .terminateNow
    }

    @MainActor static var willQuit: (() -> Void)?
}

@MainActor
private final class CloseKeyOwner {
    static let terminalTitle = "Close Part"
    static let windowTitle = "Close Window"

    private var pending = false

    func start() {
        for name in [NSMenu.didAddItemNotification, NSMenu.didChangeItemNotification] {
            NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.schedule() }
            }
        }
        NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
            MainActor.assumeIsolated { self?.claim(event) }
            return event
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
            } else if [Self.terminalTitle, Self.windowTitle].contains(item.title), item.keyEquivalent != "w" {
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
    @FocusedValue(\.focusedPane) private var focusedPane

    private var store: WorkspaceUIStore? {
        session?.store
    }

    private var active: String? {
        windowID.flatMap(windows.window)?.active
    }

    private var welcome: Bool {
        windowID != nil && active == nil
    }

    private var recents: [Workspace] {
        Array(Workspace.recents(app.workspaceStore?.workspaces ?? [], hiddenBefore: app.settings.recentsClearedAt).prefix(10))
    }

    private var homeName: String {
        Workspace.home(in: app.workspaceStore?.workspaces ?? [])?.name ?? "Home"
    }

    private var activeIsHome: Bool {
        active.flatMap(app.workspace)?.home == true
    }

    var body: some Commands {
        CommandGroup(replacing: .appInfo) {
            Button("About Clubmate") { showAbout() }
            Button("Check for Updates…") { app.updates.check() }
                .disabled(!app.updates.canCheck)
            Button("Install “\(CommandLineTool.name(flavor: ClaudeConnector.bundleFlavor()))” Command…") { CLIInstaller.install() }
        }
        CommandGroup(after: .appSettings) {
            Button(app.awake.state?.mode == nil ? "Keep Mac Awake Until Turned Off" : "Turn Off Keep Awake") { Task { await app.awake.toggle() } }
                .keyboardShortcut(AppShortcuts.keepAwake)
                .disabled(app.awake.state == nil)
            Button("Pair iPhone or iPad…") { pairDevice() }
                .disabled(windowID == nil || !app.commands.contains { $0.id == PaletteAction.pairCommand })
        }
        CommandGroup(replacing: .newItem) {
            Button("New") { newItem() }
                .keyboardShortcut(AppShortcuts.new)
                .disabled(store == nil && !welcome)
            Button("New Home Terminal") { actions.newHomeTerminal(in: windowID) }
                .keyboardShortcut(AppShortcuts.newHomeTerminal)
            Button("Open Folder…") { actions.openFolder(in: windowID) }
                .keyboardShortcut(AppShortcuts.openFolder)
            Menu("Open Recent") {
                Button { actions.openHome(in: windowID) } label: {
                    Label(homeName, systemImage: "house")
                }
                .keyboardShortcut(AppShortcuts.openHome)
                Divider()
                ForEach(recents, id: \.id) { workspace in
                    Button(workspace.name) { windows.open(workspace.id, in: windowID) }
                }
                if !recents.isEmpty { Divider() }
                Button("Clear Menu") { app.settings.recentsClearedAt = Date() }
                    .disabled(recents.isEmpty)
            }
            Button("Open Doc…") { session?.chooseDoc() }
                .keyboardShortcut(AppShortcuts.openDoc)
                .disabled(session == nil || !app.commands.contains { $0.id == DocsPicker.listCommand })
            Button("Switch Popup Focus") { session?.switchPopupFocus() }
                .keyboardShortcut(AppShortcuts.switchPopupFocus)
                .disabled(store?.popup == nil)
            Divider()
            Button("Add Folder to Workspace…") { active.map(actions.addFolder) }
                .disabled(active == nil)
            Button("Rename Workspace…") { active.map(actions.rename) }
                .disabled(active == nil)
            Button("Close Workspace") { closeWorkspace() }
                .disabled(active == nil)
            Button("Remove Workspace…") { active.map(actions.remove) }
                .disabled(active == nil || activeIsHome)
            Divider()
            Button(endTitle) { closeSession() }
            .keyboardShortcut(AppShortcuts.closeSession)
            .disabled(store == nil)
            Button(session != nil ? CloseKeyOwner.terminalTitle : CloseKeyOwner.windowTitle) { closeTerminal() }
                .keyboardShortcut(AppShortcuts.close)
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
            Button("Scratch Pad") { session?.togglePad() }
                .keyboardShortcut(AppShortcuts.scratch)
                .disabled(store == nil)
            Divider()
            Button("New Tab") { session?.container(ContainerRules.newTab) }
                .keyboardShortcut(AppShortcuts.newTab)
                .disabled(store == nil)
            Button("Close Tab") { session?.closeTab() }
                .keyboardShortcut(AppShortcuts.closeTab)
                .disabled(store == nil)
            Button("Previous Tab") { session?.container { ContainerRules.stepTab($0, by: -1) } }
                .keyboardShortcut(AppShortcuts.previousTab)
                .disabled(store == nil)
            Button("Next Tab") { session?.container { ContainerRules.stepTab($0, by: 1) } }
                .keyboardShortcut(AppShortcuts.nextTab)
                .disabled(store == nil)
            Menu("Go to Tab") {
                ForEach(1..<10, id: \.self) { index in
                    Button(index == 9 ? "Last Tab" : "Tab \(index)") { session?.goToTab(index) }
                        .keyboardShortcut(AppShortcuts.goToTab, key: AppShortcuts.goToTab(index))
                        .disabled(store == nil)
                }
            }
            Button("Split Right") { session?.container { ContainerRules.split($0, .right) } }
                .keyboardShortcut(AppShortcuts.splitRight)
                .disabled(store == nil)
            Button("Split Down") { session?.container { ContainerRules.split($0, .down) } }
                .keyboardShortcut(AppShortcuts.splitDown)
                .disabled(store == nil)
            Button("Zoom Part") { session?.container(ContainerRules.zoom) }
                .keyboardShortcut(AppShortcuts.zoom)
                .disabled(store == nil || store?.narrow == true)
            Button("Part on the Left") { session?.walk(.left) }
                .keyboardShortcut(AppShortcuts.paneLeft)
                .disabled(store == nil)
            Button("Part on the Right") { session?.walk(.right) }
                .keyboardShortcut(AppShortcuts.paneRight)
                .disabled(store == nil)
            Button("Part Above") { session?.walk(.up) }
                .keyboardShortcut(AppShortcuts.partUp)
                .disabled(store == nil)
            Button("Part Below") { session?.walk(.down) }
                .keyboardShortcut(AppShortcuts.partDown)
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
            Button("\(Diagnostics.title)…") { app.collectDiagnostics() }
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
        if session.overlay == overlay, let window = NSApp.keyWindow, PaletteTextField.focusIfUnfocused(in: window) { return }
        session.toggle(overlay)
    }

    private var canStepSession: Bool {
        store != nil && AgentsSection.step(1, commands: app.commands) != nil
    }

    private var canJumpSession: Bool {
        store != nil && AgentsSection.jump(1, commands: app.commands) != nil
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
        let target = ShellRules.newTarget(place: store.place, picked: store.pickedPlugin)
        guard target == .session else { return session.run(.new(target, commands: app.commands)) }
        let args: JSONValue = store.container.active.keysPart?.activity.flatMap(store.root(of:)).map { .object(["worktree": .string($0)]) } ?? .null
        session.runNew(.new(section: AgentsSection.id, commands: app.commands, args: args))
    }

    private func closeWorkspace() {
        guard let windowID, let active else { return }
        windows.closeWorkspace(active, in: windowID)
    }

    private var endTitle: String {
        switch store?.container.active.keysPart?.activity.map(ActivityID.kind(of:)) {
        case .nvim: "Quit nvim"
        case .terminal: "Close Terminal"
        case .page: "Close Page"
        default: "Close Session"
        }
    }

    private func closeSession() {
        guard let session, let store else { return }
        let activity = store.container.active.keysPart?.activity
        switch activity.map(ActivityID.kind(of:)) {
        case .session:
            let inAside = focusedPane == AgentsSection.asideSlot || PaneMarker.holds(AgentsSection.asideSlot, NSApp.keyWindow?.firstResponder)
            if inAside, let aside = AgentsSection.close(sidebar: nil, aside: store.slot(AgentsSection.asideSlot)?.tree, inAside: true, commands: app.commands) { return session.closeAgent(aside) }
            guard app.commands.contains(where: { $0.id == AgentsSection.closeCommand }) else { return }
            session.endPart()
        case .page:
            if let close = CommandInvocation.close(section: activity.map(ActivityID.plugin(of:)), main: store.keysTree, commands: app.commands) { return session.run(close) }
            session.endPart()
        default:
            session.endPart()
        }
    }

    private func closeTerminal() {
        guard let session else {
            NSApp.keyWindow?.performClose(nil)
            return
        }
        if let store = session.store, store.asideShown, PaneMarker.holds(AgentsSection.asideSlot, NSApp.keyWindow?.firstResponder) {
            store.hideAside()
            return
        }
        _ = session.closeKey()
    }

    private func showAbout() {
        NSApplication.shared.orderFrontStandardAboutPanel(options: [.applicationVersion: Bundle.main.clubmateVersion, .version: ""])
    }

    private func show(_ resolve: (WorkspaceUIStore, [Command]) -> CommandInvocation?) {
        guard let session, let store else { return }
        session.show(resolve(store, app.commands))
    }

    private func run(_ resolve: (WorkspaceUIStore, [Command]) -> CommandInvocation?) {
        guard let session, let store else { return }
        session.run(resolve(store, app.commands))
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

extension WorkspaceUIStore {
    var keysTree: SDUINode? {
        container.active.keysPart?.activity.flatMap(viewSlot(of:)).flatMap { slot($0)?.tree }
    }
}
