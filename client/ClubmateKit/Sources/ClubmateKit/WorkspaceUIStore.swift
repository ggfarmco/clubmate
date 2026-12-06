import Foundation
import Observation

@MainActor
@Observable
public final class WorkspaceUIStore {
    public let workspaceID: String
    public let drafts = ComposerDrafts()
    public private(set) var sections: [SectionInfo] = []
    public private(set) var hostedSections: [SectionInfo] = []
    public private(set) var popupSlots: [String] = []
    private var popupSections: [SectionInfo] = []
    private var popupOrder: [String] = []
    public private(set) var connected = false
    public private(set) var failure: String?
    public private(set) var focusRequest: FocusRequest?
    private var launchSettled = false
    static let needsTopic = "ui.needs"
    public private(set) var sectionNeeds: [String: Int] = [:]
    public var selectedSection: String? {
        get { shell.pickedPlugin.isEmpty ? nil : shell.pickedPlugin }
        set {
            guard let newValue else { return }
            var next = shell
            if shell.pickedPlugin.isEmpty || SectionSidebar.shows(newValue, in: sections) { next.pickedPlugin = newValue }
            next.mainPlugin = newValue
            shell = next
        }
    }
    public var mainSection: String? {
        if scratchColumnRoot != nil { return CodeSection.id }
        let main = shell.mainPlugin
        return sections.contains { $0.id == main } ? main : selectedSection
    }
    public var shell = ShellState() {
        didSet {
            guard shell != oldValue else { return }
            if shell.pickedPlugin != oldValue.pickedPlugin || shell.screen != oldValue.screen { drawerOpen = false }
            if shell.keys != .sidebar {
                splitInFront = shell.keys == .split
            } else if shell.selected != oldValue.selected || shell.mainPlugin != oldValue.mainPlugin {
                splitInFront = false
            }
            sendScreen()
            guard !restoring else { return }
            saveShell(from: oldValue)
            if shell.pickedPlugin != oldValue.pickedPlugin, !shell.pickedPlugin.isEmpty { refocus(shell.pickedPlugin) }
            cacheLayout()
        }
    }
    public var scratch: [String: ScratchState] = [:] {
        didSet {
            guard scratch != oldValue else { return }
            sendScreen()
            guard !restoring else { return }
            for root in Set(scratch.keys).union(oldValue.keys) where scratch[root] != oldValue[root] {
                updateState(ShellKeys.scratch(root), scratch[root].flatMap { try? JSONValue.encoding($0) } ?? .null)
            }
        }
    }
    public var dock = DockState() {
        didSet {
            guard !restoring, dock != oldValue else { return }
            updateState(ShellKeys.dock, (try? JSONValue.encoding(dock)) ?? .null)
        }
    }
    public var selectedSession: String? { shell.selected }
    public private(set) var terminals: [TerminalInstance] = []
    public var terminalList: String?

    public var dockPlugins: [SectionInfo] {
        let plugins = DockModel.plugins(sections)
        return DockModel.sequence(dock.resolved(plugins.map(\.id))).compactMap { id in plugins.first { $0.id == id } }
    }

    public var dockKeys: [String: String] {
        DockModel.keys(dockPlugins.map(\.id))
    }
    public var sidebarWidth: Double? {
        didSet {
            guard !restoring, sidebarWidth != oldValue, let sidebarWidth else { return }
            updateState("sidebarWidth", .number(sidebarWidth))
            cacheLayout()
        }
    }
    public var sidebarHidden: [String: Bool] = [:] {
        didSet {
            guard !restoring, sidebarHidden != oldValue else { return }
            updateState("sidebarHidden", .object(sidebarHidden.mapValues { .bool($0) }))
            cacheLayout()
        }
    }
    public var chatHidden: [String: Bool] = [:] {
        didSet {
            guard !restoring, chatHidden != oldValue else { return }
            updateState("chatHidden", .object(chatHidden.mapValues { .bool($0) }))
            cacheLayout()
        }
    }
    public private(set) var chatHintShown = false
    public var narrow = false {
        didSet {
            guard narrow != oldValue else { return }
            if narrow {
                let keys = shell.keys
                apply(ShellRules.narrow(true, in: shell))
                if shell.keys != keys { focusFront() }
            } else if shell.screen == .main {
                drawerOpen = false
            }
            sendScreen()
        }
    }
    public private(set) var drawerOpen = false
    public private(set) var splitInFront = false
    public var chatWidth: Double? {
        didSet {
            guard !restoring, chatWidth != oldValue, let chatWidth else { return }
            updateState("chatWidth", .number(chatWidth))
            cacheLayout()
        }
    }
    public var asideWidth: Double? {
        didSet {
            guard !restoring, asideWidth != oldValue, let asideWidth else { return }
            updateState("asideWidth", .number(asideWidth))
        }
    }

    @ObservationIgnored private var client: CoreClient
    @ObservationIgnored private var subscription: String?
    @ObservationIgnored private var gate: CheckedContinuation<Void, Never>?
    @ObservationIgnored private var starting = false
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var epoch = 0
    @ObservationIgnored private var revs: [String: Int64] = [:]
    @ObservationIgnored private var cells: [String: SlotCell] = [:]
    @ObservationIgnored private var listener: Task<Void, Never>?
    @ObservationIgnored private var pluginWatch: Task<Void, Never>?
    @ObservationIgnored private var saving: Task<Void, Never>?
    @ObservationIgnored private var restoring = false
    @ObservationIgnored private var focusSerial = 0
    @ObservationIgnored private var focusedSlots: [String: String] = [:]
    @ObservationIgnored private var requestedSection: String?
    @ObservationIgnored private var legacyChat: LegacyChat?
    @ObservationIgnored private let order: @MainActor ([SectionInfo]) -> [SectionInfo]
    @ObservationIgnored private let launchCache: LaunchCache?
    @ObservationIgnored private let chatHint: ChatHint
    @ObservationIgnored private let homeRoot: @MainActor () -> String?
    @ObservationIgnored private var sentScreen: ShellScreenReport?
    @ObservationIgnored private var screenSending: Task<Void, Never>?
    @ObservationIgnored private var pendingTerminal: JSONValue?
    public let launchRecord: LaunchRecord?

    public init(
        client: CoreClient,
        workspaceID: String,
        legacyChat: LegacyChat? = nil,
        launchCache: LaunchCache? = nil,
        chatHint: ChatHint = ChatHint(),
        order: @escaping @MainActor ([SectionInfo]) -> [SectionInfo] = { $0 },
        homeRoot: @escaping @MainActor () -> String? = { nil }
    ) {
        self.chatHint = chatHint
        self.homeRoot = homeRoot
        self.client = client
        self.workspaceID = workspaceID
        self.legacyChat = legacyChat
        self.launchCache = workspaceID.isEmpty ? nil : launchCache
        launchRecord = workspaceID.isEmpty ? nil : launchCache?.record(workspaceID)
        self.order = order
        drafts.typingChanged = { [weak self] in self?.sendScreen() }
    }

    public func start() async throws {
        guard listener == nil else { return }
        let generation = self.generation
        let stream = client.subscribeNotifications()
        starting = true
        listener = Task { [weak self] in
            for await notification in stream {
                await self?.receive(notification, generation)
            }
            guard !Task.isCancelled else { return }
            self?.connected = false
        }
        let client = self.client
        pluginWatch = Task { [weak self] in
            guard let events = try? await client.busEvents(pattern: [Topic.pluginChanged, AgentsSection.successorTopic, TerminalsSection.instancesTopic, Self.needsTopic].joined(separator: ",")) else { return }
            for await event in events {
                switch event.topic {
                case AgentsSection.successorTopic: self?.successor(event.payload)
                case TerminalsSection.instancesTopic: self?.terminalsPublished(event.payload)
                case Self.needsTopic: self?.needsPublished(event.payload)
                default:
                    await self?.refreshSections(generation)
                    await self?.loadTerminals()
                }
            }
        }
        do {
            let sections = try await client.uiSections()
            guard generation == self.generation else { return }
            adopt(sections)
            let views = try await client.uiGet(workspaceID: workspaceID)
            guard generation == self.generation else { return }
            replace(with: views)
            let state = isAppScope ? nil : try await client.uiStateGet(workspaceID: workspaceID)
            guard generation == self.generation else { return }
            restore(from: state)
            let subscription = try await client.uiSubscribe(workspaceID: workspaceID)
            guard generation == self.generation else { return await discard(subscription) }
            self.subscription = subscription
        } catch {
            if generation == self.generation {
                halt()
                if (error as? ClubmateError)?.isTransient != true { failure = describe(error) }
            }
            throw error
        }
        connected = true
        failure = nil
        let firstStart = !launchSettled
        launchSettled = true
        applyRequestedSection()
        cacheLayout()
        sentScreen = nil
        sendScreen()
        openGate()
        if firstStart, !isAppScope, shell.screen == .scratch, let root = shell.scratchRoot {
            let start = CommandInvocation(id: RowSplit.nvimStartCommand, args: .object(["root": .string(root)]))
            Task { [weak self] in _ = await self?.run(start) }
        }
        guard !isAppScope else { return }
        let pending = pendingTerminal
        pendingTerminal = nil
        Task { [weak self] in
            await self?.loadNeeds()
            await self?.loadTerminals()
            if let pending { _ = await self?.newTerminal(pending) }
        }
    }

    private func adopt(_ sections: [SectionInfo]) {
        launchCache?.plugins(Set(sections.map(\.plugin)))
        let scoped = sections.filter { $0.scope == scope }
        let rail = SectionHosting.rail(scoped)
        let hosted = SectionHosting.hosted(scoped)
        if self.sections != rail { self.sections = rail }
        if hostedSections != hosted { hostedSections = hosted }
        popupSections = scoped.filter { !Popups.slots([$0]).isEmpty }
        let popups = Popups.slots(popupSections)
        if popupSlots != popups { popupSlots = popups }
        cacheLayout()
    }

    private func refreshSections(_ generation: Int) async {
        guard generation == self.generation, let sections = try? await client.uiSections(), generation == self.generation else { return }
        adopt(sections)
        guard connected, !self.sections.contains(where: { $0.id == selectedSection }) else { return }
        selectedSection = order(self.sections).first?.id
    }

    public func reloadSections() async {
        await refreshSections(generation)
    }

    public func show(section: String) {
        requestedSection = section
        if connected { applyRequestedSection() }
    }

    private func applyRequestedSection() {
        guard let requested = requestedSection else { return }
        requestedSection = nil
        select(requested)
    }

    public var popup: String? {
        let views = Dictionary(popupSlots.compactMap { name in slot(name).map { (name, $0) } }) { _, last in last }
        return Popups.current(views, order: popupOrder)
    }

    public func popupTitle(_ slot: String) -> String {
        popupSections.first { "\($0.id).\(Popups.name)" == slot }?.title ?? ""
    }

    public func slot(_ name: String) -> SlotView? {
        cell(name).view
    }

    public func hasSlot(_ name: String) -> Bool {
        cell(name).present
    }

    public func launchKind(_ name: String) -> PaneKind? {
        let cell = cell(name)
        guard !cell.present, !cell.seen, !launchSettled else { return nil }
        return launchRecord?.kinds[name]
    }

    public func surfaceSessionID(_ name: String) -> String? {
        let cell = cell(name)
        cell.track(.surface)
        return cell.surface
    }

    public func isOpen(_ name: String) -> Bool {
        cell(name).open
    }

    public func hasTextField(_ name: String) -> Bool {
        textFieldID(name) != nil
    }

    public func textFieldID(_ name: String) -> String? {
        let cell = cell(name)
        cell.track(.textField)
        return cell.textFieldID
    }

    public func hasComposer(_ name: String) -> Bool {
        let cell = cell(name)
        cell.track(.composer)
        return cell.hasComposer
    }

    public func firstTabs(_ name: String) -> SDUINode? {
        let cell = cell(name)
        cell.track(.tabs)
        return cell.tabs
    }

    private func cell(_ name: String) -> SlotCell {
        if let cell = cells[name] { return cell }
        let cell = SlotCell()
        cells[name] = cell
        return cell
    }

    public var allSections: [SectionInfo] {
        sections + hostedSections
    }

    @discardableResult
    public func select(_ section: String, slot: String = "") -> String {
        guard let target = SectionHosting.resolve(section, slot: slot, in: allSections) else { return slot }
        selectedSection = target.section
        return target.slot
    }

    public func reconnect(using client: CoreClient) async throws {
        await stop()
        self.client = client
        try await start()
    }

    func attach(_ client: CoreClient) async {
        do {
            try await reconnect(using: client)
        } catch {
            let generation = generation
            Task { [weak self] in await self?.heal(generation) }
        }
    }

    private static let firstRetry: Duration = .seconds(1)
    private static let longestRetry: Duration = .seconds(30)

    public func stop() async {
        epoch += 1
        if connected, !isAppScope { try? await client.uiScreenSet(ShellScreenReport(workspaceId: workspaceID)) }
        await settle()
    }

    private func settle() async {
        let subscription = self.subscription
        halt()
        if let subscription { await discard(subscription) }
        await saving?.value
    }

    public var sidebarSlot: String? {
        guard let selectedSection, SectionSidebar.shows(selectedSection, in: sections) else { return nil }
        guard sidebarDrawer ? drawerOpen : !isSidebarHidden(selectedSection) else { return nil }
        return "\(selectedSection).sidebar"
    }

    public var sidebarDrawer: Bool {
        narrow || shell.screen == .scratch || selectedSection.map(isSidebarHidden) == true
    }

    private var holdsSplitSession: Bool {
        if case .session = shell.split { true } else { false }
    }

    public var splitCovers: Bool {
        narrow && splitInFront && splitShown != nil
    }

    public func closeDrawer() {
        guard drawerOpen else { return }
        drawerOpen = false
        guard shell.screen == .main, shell.keys == .sidebar else { return }
        shell.keys = splitInFront && splitShown != nil ? .split : .main
        focusFront()
    }

    public func bring(_ slot: String) {
        guard shell.screen == .main, let pane = pane(of: slot), pane == .split || pane == .main && slot == mainSection.map({ "\($0).main" }) else { return }
        shell.keys = pane
    }

    public func stepPane(_ delta: Int) {
        let panes = shell.screen == .main && splitShown != nil ? [.main, .split] : shell.panes(columnShown: true)
        let before = shell.keys
        apply(ShellRules.stepPane(delta, panes: panes, in: shell))
        if shell.screen == .scratch, shell.keys != before { return focusScratch() }
        guard shell.screen == .main, shell.keys == .main || shell.keys == .split && before == .split else { return }
        focusFront()
    }

    private func focusScratch() {
        guard shell.keys == .scratchColumn || shell.keys == .scratchEditor else { return }
        let chat = ChatColumn.slot(for: CodeSection.id)
        focusSerial += 1
        focusRequest = FocusRequest(slot: shell.keys == .scratchColumn ? chat : "\(CodeSection.id).main", serial: focusSerial)
        guard shell.keys == .scratchColumn else { return }
        let event = UIEvent(workspaceId: workspaceID, slot: chat, nodeId: "panel", action: "open", value: .object(["focus": .bool(true)]))
        Task { [weak self] in _ = await self?.send(event) }
    }

    private func focusFront(node: String? = nil) {
        if shell.keys == .split, let split = splitShown {
            focusSerial += 1
            focusRequest = FocusRequest(slot: SplitLayout.slot(of: split), serial: focusSerial)
        } else if shell.keys == .main, let section = mainSection {
            focusSerial += 1
            focusRequest = FocusRequest(slot: "\(section).main", serial: focusSerial, node: node)
        }
    }

    public var togglesSidebar: Bool {
        guard let selectedSection, SectionSidebar.shows(selectedSection, in: sections) else { return false }
        return hasSlot("\(selectedSection).sidebar")
    }

    public var togglesChat: Bool {
        mainSection.map { hasSlot(ChatColumn.slot(for: $0)) } ?? false
    }

    public var columnShown: Bool {
        if columnTerminal != nil { return true }
        guard let mainSection else { return false }
        return togglesChat && !isChatHidden(mainSection)
    }

    public var boundSplit: SplitContent? {
        guard shell.screen == .main, shell.visibleSplit == nil, let parent = shell.mainSession, asideShown else { return nil }
        if GuideTour.isTour(slot(AgentsSection.asideSlot)?.tree) { return .tour(parent: parent) }
        if slot(AgentsSection.mainSlot)?.tree.hasAskDocument == true { return .askPage(parent: parent) }
        return .aside(parent: parent)
    }

    public var splitShown: SplitContent? {
        guard shell.screen == .main else { return nil }
        return shell.visibleSplit ?? boundSplit
    }

    public func pane(of slot: String) -> ShellPane? {
        if shell.screen == .main, case .page(let plugin) = shell.visibleSplit, plugin != shell.mainPlugin, slot.hasPrefix("\(plugin).main") { return .split }
        return ShellPane(slot: slot, screen: shell.screen)
    }

    public func worktreeName(_ root: String) -> String {
        AgentsSection.branch(of: root, sidebar: slot(AgentsSection.sidebarSlot)?.tree) ?? URL(fileURLWithPath: root).lastPathComponent
    }

    public func splitTitle(_ content: SplitContent) -> String {
        switch content {
        case .session(let id): AgentsSection.title(of: id, sidebar: slot(AgentsSection.sidebarSlot)?.tree) ?? id
        case .page(let plugin): allSections.first { $0.id == plugin }?.title ?? plugin
        case .terminal(let id): terminal(id)?.title ?? "Terminal"
        case .nvim(let root): "nvim · \(worktreeName(root))"
        case .aside, .tour, .askPage: ""
        }
    }

    public func hideSplit() {
        let held = shell.keys == .split
        if shell.visibleSplit != nil {
            apply(ShellRules.closeSplit(in: shell))
        } else {
            guard boundSplit != nil, let event = AgentsSection.hideAside(slot(AgentsSection.asideSlot)?.tree, workspace: workspaceID) else { return }
            if held { shell.keys = .main }
            Task { [weak self] in _ = await self?.send(event) }
        }
        if held { focusFront() }
    }

    public func put(_ content: SplitContent) {
        let change = ShellRules.put(content, in: shell)
        guard change.state != shell else { return }
        apply(change)
        guard case .nvim(let root) = content else { return }
        let start = CommandInvocation(id: RowSplit.nvimStartCommand, args: .object(["root": .string(root)]))
        Task { [weak self] in _ = await self?.run(start) }
    }

    private func successor(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == workspaceID, let old = payload["old"]?.stringValue, let new = payload["new"]?.stringValue else { return }
        let change = ShellRules.sessionGone(old, successor: new, in: shell)
        if change.state != shell { apply(change) }
    }

    public func splitRow(_ row: String, in plugin: String) {
        apply(ShellRules.select(row: row, plugin: plugin, option: true, root: scratchRoot(of: row, in: plugin), in: shell))
    }

    private func scratchRoot(of row: String, in plugin: String) -> String? {
        guard shell.screen == .scratch, plugin == AgentsSection.id else { return nil }
        return AgentsSection.worktree(of: row, sidebar: slot(AgentsSection.sidebarSlot)?.tree, home: homeRoot())
    }

    public func terminal(_ id: String) -> TerminalInstance? {
        terminals.first { $0.id == id }
    }

    public var columnTerminal: String? {
        scratchColumnRoot.flatMap { scratch[$0]?.shownTerminal }
    }

    public var shownTerminal: String? {
        shell.screen == .scratch ? columnTerminal : splitShown?.terminal
    }

    public var keysTerminal: String? {
        shell.keys == (shell.screen == .scratch ? .scratchColumn : .split) ? shownTerminal : nil
    }

    public func showTerminal(_ id: String) {
        if let root = scratchColumnRoot {
            setColumnTerminal(id, root: root)
        } else {
            guard shell.screen == .main else { return }
            if shell.mainPlugin == TerminalsSection.id { shell.mainPlugin = AgentsSection.id }
            put(.terminal(id))
        }
        focus(slot: SplitLayout.surfaceSlot)
    }

    public func revealTerminal(session: String) -> Bool {
        guard let terminal = terminals.first(where: { $0.session == session || $0.id == session }) else { return false }
        showTerminal(terminal.id)
        return true
    }

    public func splitTerminal(_ id: String) {
        if shell.screen == .scratch {
            var next = shell
            next.screen = .main
            next.keys = .main
            shell = next
        }
        showTerminal(id)
    }

    public func toggleTerminal(_ id: String, root: String) {
        let hides = shell.screen == .scratch
            ? columnTerminal == id
            : ShellRules.terminalKey(selectedRoot: root, terminal: id, narrow: narrow, in: shell).state.split == nil && shell.mainPlugin != TerminalsSection.id
        if hides { hideTerminal() } else { showTerminal(id) }
    }

    public func hideTerminal() {
        if let root = scratchColumnRoot {
            let held = shell.keys == .scratchColumn
            setColumnTerminal(nil, root: root)
            if held { focus(slot: "\(CodeSection.id).main") }
        } else {
            let held = shell.keys == .split
            hideSplit()
            if held, let main = mainSection { focus(slot: "\(main).main") }
        }
    }

    private func setColumnTerminal(_ id: String?, root: String) {
        let result = ShellRules.scratchTerminal(id, scratch: scratch[root] ?? ScratchState(), in: shell)
        scratch[root] = result.scratch
        apply(result.change)
    }

    public func newTerminal(_ args: JSONValue) async -> ClubmateError? {
        guard connected else {
            pendingTerminal = args
            return nil
        }
        switch await run(CommandInvocation(id: TerminalsSection.newCommand, args: args)) {
        case .success(let result):
            if let id = result["id"]?.stringValue { showTerminal(id) }
            return nil
        case .failure(let error):
            return error
        }
    }

    public func loadTerminals() async {
        guard case .success(let value) = await run(CommandInvocation(id: TerminalsSection.instancesCommand, args: .object([:]))),
              let list = TerminalInstances.list(value) else { return }
        let held = [shell.split?.terminal].compactMap { $0 } + scratch.values.compactMap(\.terminal)
        adopt(list, held: held)
    }

    private func needsPublished(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == workspaceID, let section = payload["section"]?.stringValue else { return }
        let count = Int(payload["count"]?.numberValue ?? 0)
        sectionNeeds[section] = count > 0 ? count : nil
    }

    private func loadNeeds() async {
        if let needs = try? await client.uiStateNeeds(workspaceID: workspaceID) { sectionNeeds = needs.filter { $0.value > 0 } }
    }

    private func terminalsPublished(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == workspaceID, let list = TerminalInstances.list(payload) else { return }
        adopt(list, held: [])
    }

    private func adopt(_ list: [TerminalInstance], held: [String]) {
        let gone = Set(terminals.map(\.id) + held).subtracting(list.map(\.id))
        if terminals != list { terminals = list }
        for id in gone { terminalGone(id) }
    }

    private func terminalGone(_ id: String) {
        for (root, state) in scratch where state.terminal == id {
            if root == scratchColumnRoot, state.shownTerminal == id { hideTerminal() }
            scratch[root]?.column = .chat
            scratch[root]?.terminal = nil
        }
        guard shell.split == .terminal(id) else { return }
        if shell.screen == .main {
            hideTerminal()
        } else {
            shell.split = nil
        }
    }

    public var asideShown: Bool {
        mainSection == AgentsSection.id && AgentsSection.showsAside(slot(AgentsSection.asideSlot)?.tree)
    }

    public var columnSlot: String? {
        columnShown ? mainSection.map(ChatColumn.slot) : nil
    }

    public func toggleSidebar() {
        guard let selectedSection, SectionSidebar.shows(selectedSection, in: sections) else { return }
        if narrow || shell.screen == .scratch {
            if drawerOpen { closeDrawer() } else { drawerOpen = true }
            return
        }
        drawerOpen = false
        if selectedSection == ChatHint.section { dismissChatHint() }
        setSidebarHidden(selectedSection, !isSidebarHidden(selectedSection))
    }

    public func dismissChatHint() {
        chatHintShown = false
        chatHint.finish()
    }

    public func hideChat() {
        guard let mainSection, togglesChat else { return }
        chatHintShown = false
        setChatHidden(mainSection, true)
    }

    public var scratchColumnRoot: String? {
        guard shell.screen == .scratch, let root = shell.scratchRoot, sections.contains(where: { $0.id == CodeSection.id }) else { return nil }
        return root
    }

    public var columnWidth: Double? {
        get { scratchColumnRoot.flatMap { scratch[$0]?.width } ?? chatWidth }
        set {
            guard let root = scratchColumnRoot else {
                chatWidth = newValue
                return
            }
            scratch[root, default: ScratchState()].width = newValue
        }
    }

    @discardableResult
    public func toggleChat() -> Task<Void, Never>? {
        guard let mainSection, togglesChat else { return nil }
        if scratchColumnRoot != nil { return stepScratchChat() }
        guard isChatHidden(mainSection) else {
            hideChat()
            return nil
        }
        setChatHidden(mainSection, false)
        chatHintShown = mainSection == ChatHint.section && chatHint.show()
        let event = UIEvent(workspaceId: workspaceID, slot: ChatColumn.slot(for: mainSection), nodeId: "panel", action: "open", value: .object(["focus": .bool(true)]))
        return Task { [weak self] in _ = await self?.send(event) }
    }

    private func stepScratchChat() -> Task<Void, Never>? {
        let covered = columnTerminal != nil
        if covered, let root = scratchColumnRoot { scratch[root]?.column = .chat }
        let step = ShellRules.scratchChat(hidden: covered || isChatHidden(CodeSection.id), in: shell)
        if step.show { setChatHidden(CodeSection.id, false) }
        shell.keys = step.keys
        let chat = ChatColumn.slot(for: CodeSection.id)
        focusSerial += 1
        focusRequest = FocusRequest(slot: step.keys == .scratchColumn ? chat : "\(CodeSection.id).main", serial: focusSerial)
        guard step.keys == .scratchColumn else { return nil }
        let event = UIEvent(workspaceId: workspaceID, slot: chat, nodeId: "panel", action: "open", value: .object(["focus": .bool(true)]))
        return Task { [weak self] in _ = await self?.send(event) }
    }

    public func revealSidebar(_ section: String) {
        if sidebarDrawer, section == selectedSection {
            drawerOpen = true
            return
        }
        setSidebarHidden(section, false)
    }

    public func revealChat(_ section: String) {
        setChatHidden(section, false)
    }

    private func isSidebarHidden(_ section: String) -> Bool {
        sidebarHidden[section] ?? false
    }

    private func setSidebarHidden(_ section: String, _ hidden: Bool) {
        sidebarHidden[section] = hidden ? true : nil
    }

    private func isChatHidden(_ section: String) -> Bool {
        if section == CodeSection.id, let root = scratchColumnRoot { return scratch[root]?.chatHidden ?? false }
        return chatHidden[section] ?? true
    }

    private func setChatHidden(_ section: String, _ hidden: Bool) {
        guard section == CodeSection.id, let root = scratchColumnRoot else {
            chatHidden[section] = hidden ? nil : false
            return
        }
        scratch[root, default: ScratchState()].chatHidden = hidden
    }

    public func send(_ event: UIEvent) async -> Result<JSONValue, ClubmateError> {
        await result { try await self.client.uiEvent(event) }
    }

    public func events(_ pattern: String) async -> AsyncStream<BusEvent>? {
        try? await client.busEvents(pattern: pattern)
    }

    public func run(_ invocation: CommandInvocation) async -> Result<JSONValue, ClubmateError> {
        await result { try await self.client.commandRun(id: invocation.id, workspaceID: self.workspaceID, args: invocation.args) }
    }

    private func result(_ call: () async throws -> JSONValue) async -> Result<JSONValue, ClubmateError> {
        do {
            return .success(try await call())
        } catch let error as ClubmateError {
            return .failure(error)
        } catch {
            return .failure(.protocolError("\(error)"))
        }
    }

    private func receive(_ notification: RPCNotification, _ generation: Int) async {
        guard generation == self.generation, !Task.isCancelled, UIMessage.carries(notification.method) else { return }
        if starting {
            await withCheckedContinuation { gate = $0 }
            guard generation == self.generation else { return }
        }
        guard notification.subscription == subscription else { return }
        let message = await UIMessage.decode(notification)
        guard generation == self.generation else { return }
        if route(message) { await recover() }
    }

    private func openGate() {
        starting = false
        gate?.resume()
        gate = nil
    }

    private func halt() {
        generation += 1
        listener?.cancel()
        listener = nil
        pluginWatch?.cancel()
        pluginWatch = nil
        subscription = nil
        connected = false
        openGate()
    }

    private func discard(_ subscription: String) async {
        try? await client.uiUnsubscribe(subscription)
    }

    private func route(_ message: UIMessage) -> Bool {
        switch message {
        case .focus(let params):
            focus(params)
            return false
        case .view(let params, let closed):
            guard params.subscription == subscription else { return false }
            if let update = params.view, !apply(update) { return true }
            return closed
        case .ignored:
            return false
        }
    }

    @ObservationIgnored public var takeOverBrowser: (@MainActor (String) -> Bool)?

    private func focus(slot: String) {
        focusSerial += 1
        focusRequest = FocusRequest(slot: slot, serial: focusSerial)
    }

    public func requestFocus(section: String, slot: String) {
        let slot = select(section, slot: slot)
        focusSerial += 1
        focusRequest = FocusRequest(slot: slot, serial: focusSerial)
    }

    public func rememberFocus(_ slot: String) {
        if let pane = pane(of: slot), pane != shell.keys { shell.keys = pane }
        guard let section = SectionHosting.section(ofSlot: slot, in: sections.map(\.id)) else { return }
        focusedSlots[section] = slot
    }

    private func refocus(_ section: String) {
        guard let slot = focusedSlots[section], refocusable(slot, in: section) else { return }
        focusSerial += 1
        focusRequest = FocusRequest(slot: slot, serial: focusSerial)
    }

    private func refocusable(_ slot: String, in section: String) -> Bool {
        if slot.hasPrefix("\(section).sidebar") { return !isSidebarHidden(section) }
        guard section == mainSection else { return false }
        if slot.hasPrefix(ChatColumn.slot(for: section)) { return !isChatHidden(section) }
        return true
    }

    private func focus(_ params: UIFocusNotification) {
        guard params.subscription == subscription else { return }
        if params.section == CodeSection.id, let root = params.root, !root.isEmpty { return showScratch(root, slot: params.slot) }
        if params.section == TerminalsSection.id {
            if params.slot == TerminalsSection.listSlot {
                terminalList = params.root
                return
            }
            if let node = params.node, !node.isEmpty, shell.screen == .scratch || shell.mainPlugin != TerminalsSection.id { return showTerminal(node) }
        }
        focus(section: params.section, slot: params.slot, field: params.field ?? false, node: params.section == TerminalsSection.id ? nil : params.node)
    }

    private func showScratch(_ root: String, slot: String) {
        var next = shell
        next.screen = .scratch
        next.scratchRoot = root
        next.keys = .scratchEditor
        if next.split == .nvim(root: root) { next.split = nil }
        shell = next
        focusSerial += 1
        focusRequest = FocusRequest(slot: slot.isEmpty ? "\(CodeSection.id).main" : slot, serial: focusSerial)
    }

    private func recover() async {
        let generation = self.generation
        let stale = subscription
        revs = [:]
        guard let subscription = try? await client.uiSubscribe(workspaceID: workspaceID) else {
            return lose(generation)
        }
        if let stale { await discard(stale) }
        let views = try? await client.uiGet(workspaceID: workspaceID)
        guard generation == self.generation, let views else {
            await discard(subscription)
            return lose(generation)
        }
        self.subscription = subscription
        replace(with: views)
    }

    private func lose(_ generation: Int) {
        guard generation == self.generation else { return }
        subscription = nil
        connected = false
        Task { [weak self] in await self?.heal(generation) }
    }

    private func heal(_ generation: Int) async {
        let client = self.client
        guard generation == self.generation, client.isAlive else { return }
        epoch += 1
        let epoch = epoch
        await settle()
        var delay = Self.firstRetry
        while epoch == self.epoch, client === self.client, client.isAlive {
            do {
                try await start()
                return
            } catch {
                guard epoch == self.epoch else { return }
                failure = describe(error)
            }
            try? await Task.sleep(for: delay)
            delay = min(delay * 2, Self.longestRetry)
        }
    }

    private var isAppScope: Bool { workspaceID.isEmpty }

    private var scope: String { isAppScope ? "app" : "workspace" }

    private func describe(_ error: any Error) -> String {
        (error as? ClubmateError)?.message ?? "\(error)"
    }

    private func replace(with views: [SlotView]) {
        let mine = Dictionary(views.filter { $0.workspaceId == workspaceID }.map { ($0.slot, $0) }) { _, last in last }
        for name in cells.keys where mine[name] == nil { cell(name).set(nil) }
        for (name, view) in mine { store(view, in: name) }
        revs = mine.mapValues(\.rev)
    }

    private func apply(_ update: SlotUpdate) -> Bool {
        guard update.workspaceId == workspaceID, update.rev > revs[update.slot] ?? 0 else { return true }
        guard let view = update.view(over: cells[update.slot]?.view) else { return false }
        revs[view.slot] = view.rev
        store(view, in: view.slot)
        return true
    }

    private func store(_ view: SlotView, in name: String) {
        if name == AgentsSection.sidebarSlot, let selected = AgentsSection.selected(sidebar: view.tree), selected != shell.selected { shell = ShellRules.selected(selected, in: shell) }
        let cell = cell(name)
        defer { if name == ChatColumn.slot(for: CodeSection.id), shell.screen == .scratch { sendScreen() } }
        if popupSlots.contains(name), Popups.isOpen(view), cell.view.map(Popups.isOpen) != true {
            popupOrder.removeAll { $0 == name }
            popupOrder.append(name)
        }
        cell.set(view)
        if name == AgentsSection.asideSlot || name == AgentsSection.mainSlot { sendScreen() }
        guard connected, let launchCache, PaneKind.caches(name) else { return }
        let kind = PaneKind.of(view.tree)
        if launchCache.record(workspaceID)?.kinds[name] != kind { launchCache.update(workspaceID) { $0.kinds[name] = kind } }
    }

    private func cacheLayout() {
        guard let launchCache, connected, !restoring else { return }
        let kinds = Dictionary(uniqueKeysWithValues: cells.compactMap { name, cell in
            cell.view.flatMap { PaneKind.caches(name) ? (name, PaneKind.of($0.tree)) : nil }
        })
        launchCache.update(workspaceID) { record in
            record.sections = sections.map { LaunchSection(id: $0.id, title: $0.title, icon: $0.icon, sidebar: $0.sidebar) }
            record.selected = selectedSection
            record.kinds = kinds
            record.sidebarHidden = sidebarHidden
            record.chatHidden = chatHidden
            record.sidebarWidth = sidebarWidth
            record.chatWidth = chatWidth
            var cached = shell
            cached.keys = .main
            cached.selected = nil
            record.shell = cached
            record.dock = dock
        }
    }

    private func restore(from state: JSONValue?) {
        let saved = state?.objectValue ?? [:]
        restoring = true
        let ordered = order(sections)
        selectedSection = (ordered.first(where: \.opensFirst) ?? ordered.first)?.id
        if let section = requestedSection ?? saved["section"]?.stringValue { select(section) }
        restoreShell(saved, order: ordered.map(\.id))
        sidebarWidth = saved["sidebarWidth"]?.numberValue
        sidebarHidden = saved["sidebarHidden"]?.objectValue?.compactMapValues(\.boolValue) ?? [:]
        chatHidden = saved["chatHidden"]?.objectValue?.compactMapValues(\.boolValue) ?? [:]
        chatWidth = saved["chatWidth"]?.numberValue
        asideWidth = saved["asideWidth"]?.numberValue
        let migrated = saved["chatHidden"] == nil ? sidebarHidden[CodeSection.id] : nil
        restoring = false
        if let migrated {
            sidebarHidden[CodeSection.id] = nil
            chatHidden[CodeSection.id] = migrated
        }
        adoptLegacyChat()
        migrateScratch(saved)
        if let selectedSection, saved["section"]?.stringValue != selectedSection { updateState("section", .string(selectedSection)) }
    }

    private func adoptLegacyChat() {
        guard let legacy = legacyChat else { return }
        legacyChat = nil
        if legacy.shown, chatHidden[CodeSection.id] == nil { revealChat(CodeSection.id) }
        if chatWidth == nil, let width = legacy.width { chatWidth = width }
    }

    @discardableResult
    public func apply(_ change: ShellChange) -> ShellNote? {
        let before = shell
        let bound = boundSplit
        shell = change.state
        if bound != nil, shell.visibleSplit != nil, shell.split != before.split, let event = AgentsSection.hideAside(slot(AgentsSection.asideSlot)?.tree, workspace: workspaceID) {
            Task { [weak self] in _ = await self?.send(event) }
        }
        if let select = change.select {
            let invocation = CommandInvocation(id: AgentsSection.selectCommand, args: .object(["session": .string(select)]))
            Task { [weak self] in _ = await self?.run(invocation) }
        }
        if shell.screen == .main, shell.keys == .split, before.keys != .split {
            if narrow { drawerOpen = false }
            focusFront()
        }
        if shell.keys == .sidebar, shell.pickedPlugin != before.pickedPlugin || before.keys != .sidebar {
            if sidebarDrawer { drawerOpen = true }
            if let section = selectedSection, SectionSidebar.shows(section, in: sections) {
                focusSerial += 1
                focusRequest = FocusRequest(slot: "\(section).sidebar", serial: focusSerial)
            }
        }
        return change.note
    }

    public func pickRow(_ row: String, in plugin: String) {
        var change = ShellRules.select(row: row, plugin: plugin, option: false, root: scratchRoot(of: row, in: plugin), in: shell)
        if plugin == AgentsSection.id {
            change.state.selected = shell.selected
            change.select = nil
        }
        let narrowPick = narrow && shell.screen == .main && !row.hasPrefix(SidebarDrawer.groupPrefix)
        let splitLeft = shell.keys == .split && change.state.split == nil
        if change.state.screen == shell.screen, !splitLeft, !narrowPick { change.state.keys = shell.keys }
        apply(change)
        guard narrowPick else { return }
        drawerOpen = false
        focusFront(node: plugin == AgentsSection.id && AgentsSection.isSession(row) ? row + "/composer" : nil)
    }

    public func takeOffer(session: String, offer: String, browser: Bool = false) async -> String? {
        if browser, takeOverBrowser?(session) != true { return OfferTaken.browserBusyNote }
        let invocation = CommandInvocation(id: AgentsSection.offerTakeCommand, args: .object(["session": .string(session), "offer": .string(offer)]))
        switch await run(invocation) {
        case .failure(let error):
            return error.message
        case .success(let value):
            guard let taken = try? value.decode(OfferTaken.self) else { return nil }
            guard let move = taken.move else { return taken.note }
            apply(ShellRules.offer(move, in: shell))
            if move.kind == .place, let section = move.section { focus(section: section, slot: move.slot ?? "", node: move.node) }
            return nil
        }
    }

    private func focus(section: String, slot: String, field: Bool = false, node: String? = nil) {
        let toSplitSession = slot == AgentsSection.splitSlot && shell.screen == .main && holdsSplitSession
        let slot = toSplitSession || shell.screen == .scratch && section == CodeSection.id ? slot : select(section, slot: slot)
        guard !slot.isEmpty else { return }
        if narrow || toSplitSession { bring(slot) }
        if let section = ChatColumn.section(ofSlot: slot) { revealChat(section) }
        focusSerial += 1
        focusRequest = FocusRequest(slot: slot, serial: focusSerial, field: field, node: node)
    }

    public var onScreen: [String] {
        screenReport.onScreen
    }

    var screenReport: ShellScreenReport {
        var report = shownReport
        if let keys = report.keys, keys.hasPrefix(ShellItem.session("")) {
            report.typing = drafts.typing(session: String(keys.dropFirst(ShellItem.session("").count)))
        }
        return report
    }

    private var shownReport: ShellScreenReport {
        var report = ShellScreenReport(workspaceId: workspaceID)
        let covered = splitCovers
        if shell.screen == .scratch, let root = shell.scratchRoot {
            let state = scratch[root] ?? ScratchState()
            report.onScreen.append("nvim:\(root)")
            report.scratchRoot = root
            if let main = shell.mainItem { report.behind.append(main) }
            if let split = splitShown { report.behind.append(split.item) }
            if state.column == .terminal, let terminal = state.terminal {
                report.onScreen.append(SplitContent.terminal(terminal).item)
            } else if !state.chatHidden, let session = AgentsSection.columnSession(slot(ChatColumn.slot(for: CodeSection.id))?.tree) {
                report.onScreen.append(ShellItem.session(session))
                report.scratchSession = session
            }
            report.keys = switch shell.keys {
            case .scratchColumn: report.onScreen.count > 1 ? report.onScreen[1] : nil
            case .sidebar: ShellItem.sidebar(shell.pickedPlugin)
            default: report.onScreen[0]
            }
            return report
        }
        if let main = shell.mainItem, !covered { report.onScreen.append(main) }
        if let split = splitShown {
            if !narrow || covered { report.onScreen.append(split.item) }
            report.split = split.item
        }
        if let root = shell.scratchRoot { report.behind.append("nvim:\(root)") }
        report.keys = switch shell.keys {
        case .sidebar: shell.pickedPlugin.isEmpty ? nil : ShellItem.sidebar(shell.pickedPlugin)
        case .split: report.split
        default: shell.mainItem
        }
        return report
    }

    private func sendScreen() {
        guard connected, !isAppScope else { return }
        let report = screenReport
        guard report != sentScreen else { return }
        sentScreen = report
        let previous = screenSending
        let client = client
        screenSending = Task {
            await previous?.value
            try? await client.uiScreenSet(report)
        }
    }

    public func screenSent() async {
        await screenSending?.value
    }

    private func saveShell(from old: ShellState) {
        if shell.screen != old.screen { updateState(ShellKeys.screen, .string(shell.screen.rawValue)) }
        if shell.split != old.split { updateState(ShellKeys.split, shell.split.flatMap { try? JSONValue.encoding($0) } ?? .null) }
        if shell.splitWidth != old.splitWidth { updateState(ShellKeys.splitWidth, shell.splitWidth.map(JSONValue.number) ?? .null) }
        if shell.pickedPlugin != old.pickedPlugin, !shell.pickedPlugin.isEmpty { updateState("section", .string(shell.pickedPlugin)) }
        let main = { (state: ShellState) in state.mainPlugin == state.pickedPlugin ? nil : state.mainPlugin }
        if main(shell) != main(old) { updateState(ShellKeys.mainPlugin, main(shell).map(JSONValue.string) ?? .null) }
        if shell.scratchRoot != old.scratchRoot { updateState(ShellKeys.scratchRoot, shell.scratchRoot.map(JSONValue.string) ?? .null) }
    }

    private func restoreShell(_ saved: [String: JSONValue], order: [String]) {
        shell.screen = saved[ShellKeys.screen]?.stringValue.flatMap(ShellScreen.init) ?? .main
        shell.split = try? saved[ShellKeys.split]?.decode(SplitContent.self)
        shell.splitWidth = saved[ShellKeys.splitWidth]?.numberValue
        if let main = saved[ShellKeys.mainPlugin]?.stringValue, sections.contains(where: { $0.id == main }) { shell.mainPlugin = main }
        shell.scratchRoot = saved[ShellKeys.scratchRoot]?.stringValue
        if shell.screen == .scratch, shell.scratchRoot == nil { shell.screen = .main }
        shell.keys = shell.screen == .scratch ? .scratchEditor : .main
        dock = (try? saved[ShellKeys.dock]?.decode(DockState.self)) ?? DockState(order: order)
        var scratch: [String: ScratchState] = [:]
        for (key, value) in saved where key.hasPrefix(ShellKeys.scratchPrefix) {
            if let state = try? value.decode(ScratchState.self) { scratch[String(key.dropFirst(ShellKeys.scratchPrefix.count))] = state }
        }
        self.scratch = scratch
    }

    private func migrateScratch(_ saved: [String: JSONValue]) {
        guard let root = homeRoot(), saved[ShellKeys.scratch(root)] == nil, let hidden = saved["chatHidden"]?.objectValue?[CodeSection.id]?.boolValue else { return }
        scratch[root, default: ScratchState()].chatHidden = hidden
    }

    private func updateState(_ key: String, _ value: JSONValue) {
        guard !isAppScope else { return }
        let previous = saving
        saving = Task {
            await previous?.value
            try? await client.uiStatePatch(workspaceID: workspaceID, key: key, value: value)
        }
    }
}

@MainActor
@Observable
private final class SlotCell {
    private(set) var view: SlotView?
    private(set) var present = false
    private(set) var open = false
    private(set) var surface: String?
    private(set) var textFieldID: String?
    private(set) var hasComposer = false
    private(set) var tabs: SDUINode?
    @ObservationIgnored private(set) var seen = false
    @ObservationIgnored private var tracked: Set<SlotFact> = []
    @ObservationIgnored private var tree: SDUINode?

    func set(_ view: SlotView?) {
        guard self.view != view else { return }
        self.view = view
        tree = view?.tree
        if view != nil { seen = true }
        if present != (view != nil) { present = view != nil }
        let open = view.map(Popups.isOpen) ?? false
        if self.open != open { self.open = open }
        refresh(tracked)
    }

    func track(_ fact: SlotFact) {
        guard tracked.insert(fact).inserted else { return }
        refresh([fact])
    }

    private func refresh(_ facts: Set<SlotFact>) {
        if facts.contains(.surface) {
            let surface = tree?.surfaceSessionID
            if self.surface != surface { self.surface = surface }
        }
        if facts.contains(.textField) {
            let textFieldID = tree?.firstTextFieldID
            if self.textFieldID != textFieldID { self.textFieldID = textFieldID }
        }
        if facts.contains(.composer) {
            let hasComposer = tree?.hasComposer ?? false
            if self.hasComposer != hasComposer { self.hasComposer = hasComposer }
        }
        if facts.contains(.tabs) {
            let tabs = tree?.firstTabs
            if self.tabs != tabs { self.tabs = tabs }
        }
    }
}

private enum SlotFact: Hashable {
    case surface
    case textField
    case composer
    case tabs
}

public enum ShellKeys {
    public static let screen = "screen"
    public static let split = "split"
    public static let splitWidth = "splitWidth"
    public static let mainPlugin = "mainPlugin"
    public static let scratchRoot = "scratchRoot"
    public static let dock = "dock"
    public static let scratchPrefix = "scratch/"

    public static func scratch(_ root: String) -> String {
        scratchPrefix + root
    }
}

public struct ShellScreenReport: Encodable, Equatable, Sendable {
    public let workspaceId: String
    public var onScreen: [String] = []
    public var behind: [String] = []
    public var keys: String?
    public var split: String?
    public var scratchRoot: String?
    public var scratchSession: String?
    public var typing = false

    public init(workspaceId: String) {
        self.workspaceId = workspaceId
    }
}

public struct FocusRequest: Equatable, Sendable {
    public let slot: String
    public let serial: Int
    public let field: Bool
    public let node: String?

    public init(slot: String, serial: Int, field: Bool = false, node: String? = nil) {
        self.slot = slot
        self.serial = serial
        self.field = field
        self.node = node
    }

    public static func matches(_ node: String?, target: String?) -> Bool {
        guard let target else { return true }
        guard let node else { return false }
        return node == target || node.hasPrefix(target + "/")
    }
}

private enum UIMessage: Sendable {
    case view(UINotification, closed: Bool)
    case focus(UIFocusNotification)
    case ignored

    static func carries(_ method: String) -> Bool {
        ["ui.focus", "ui.updated", "ui.closed"].contains(method)
    }

    @concurrent static func decode(_ notification: RPCNotification) async -> UIMessage {
        switch notification.method {
        case "ui.focus":
            return (try? notification.decodeParams(UIFocusNotification.self)).map { .focus($0) } ?? .ignored
        case "ui.updated", "ui.closed":
            return (try? notification.decodeParams(UINotification.self)).map { .view($0, closed: notification.method == "ui.closed") } ?? .ignored
        default:
            return .ignored
        }
    }
}

private struct UIFocusNotification: Decodable, Sendable {
    let subscription: String
    let section: String
    let slot: String
    let field: Bool?
    let node: String?
    let root: String?
}

private struct UINotification: Decodable, Sendable {
    let subscription: String
    let view: SlotUpdate?
}
