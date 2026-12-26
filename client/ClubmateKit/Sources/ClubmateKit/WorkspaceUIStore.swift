import CoreGraphics
import Foundation
import Observation

@MainActor
@Observable
public final class WorkspaceUIStore {
    public let workspaceID: String
    public let drafts = ComposerDrafts()
    @ObservationIgnored private var refusedDraft: (slot: String, text: String)?
    public private(set) var sections: [SectionInfo] = []
    public private(set) var hostedSections: [SectionInfo] = []
    public private(set) var popupSlots: [String] = []
    private var popupSections: [SectionInfo] = []
    private var plugins: Set<String> = []
    private var popupOrder: [String] = []
    public private(set) var connected = false
    public private(set) var failure: String?
    public private(set) var focusRequest: FocusRequest?
    private var launchSettled = false
    static let needsTopic = "ui.needs"
    public static let activitiesTopic = "activities"
    public private(set) var sectionNeeds: [String: Int] = [:]
    public var selectedSection: String? {
        get { screens.tree.isEmpty ? nil : screens.tree }
        set { if let newValue, newValue != screens.tree || newValue != screens.front { pick(newValue, focus: false) } }
    }
    public var front: String {
        screens.front
    }
    public var screens = Screens() {
        didSet {
            guard screens != oldValue else { return }
            if screens.front != oldValue.front { sheetOpen = false }
            if screens.tree != oldValue.tree, !sidebarDrawer { drawerOpen = false }
            sendScreen()
            routed?.screensChanged()
            guard !restoring else { return }
            if screens.tree != oldValue.tree { updateState("section", .string(screens.tree)) }
            saveScreens()
            cacheLayout()
        }
    }
    public private(set) var pendingSessions: Set<String> = []
    private var openedSessions: Set<String> = []
    @ObservationIgnored public var onNote: ((String) -> Void)?
    public var dock = DockState() {
        didSet {
            guard !restoring, dock != oldValue else { return }
            updateState(ShellKeys.dock, (try? JSONValue.encoding(dock)) ?? .null)
        }
    }
    public internal(set) var recents = RecentThings() {
        didSet {
            guard !restoring, recents != oldValue else { return }
            updateState(Self.recentsKey, (try? JSONValue.encoding(recents.items)) ?? .null)
        }
    }
    public internal(set) var recentCommands: [String] = [] {
        didSet {
            guard !restoring, recentCommands != oldValue else { return }
            updateState(Self.recentCommandsKey, .array(recentCommands.map(JSONValue.string)))
        }
    }
    @ObservationIgnored public private(set) lazy var paletteNames = makePaletteNames()
    public private(set) var activities: [String: Activity] = [:]
    public var watchedPages: Set<WorkspacePage> = [] {
        didSet { if watchedPages != oldValue { sendScreen() } }
    }
    public private(set) var terminals: [TerminalInstance] = []
    public private(set) var nvims: [NvimInstance]?
    public var terminalList: String?
    @ObservationIgnored private var restoredNvim: String?
    @ObservationIgnored var restoredAddress: String?

    public var dockPlugins: [SectionInfo] {
        let plugins = DockModel.plugins(sections)
        return DockModel.sequence(dock.resolved(plugins.map(\.id))).compactMap { id in plugins.first { $0.id == id } }
    }

    public var dockKeys: [String: String] {
        DockModel.keys(dockPlugins.map(\.id))
    }
    public var needsPassed = false
    public var sidebarWidth: Double? {
        didSet {
            guard !restoring, sidebarWidth != oldValue, let sidebarWidth else { return }
            updateState("sidebarWidth", .number(sidebarWidth))
            cacheLayout()
        }
    }
    public var hiddenSidebars: [String: Bool] = [:] {
        didSet {
            guard !restoring, hiddenSidebars != oldValue else { return }
            updateState("sidebarHidden", .object(hiddenSidebars.mapValues { .bool($0) }))
            cacheLayout()
        }
    }

    public var sidebarHidden: Bool {
        get { selectedSection.map(isSidebarHidden) ?? false }
        set { if let selectedSection { hiddenSidebars[selectedSection] = newValue ? true : nil } }
    }

    public func isSidebarHidden(_ plugin: String) -> Bool {
        hiddenSidebars[plugin] ?? false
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
            if !narrow { drawerOpen = false }
            if place == .main { focusPlace() }
            sendScreen()
        }
    }
    public private(set) var drawerOpen = false
    public private(set) var sheetOpen = false
    public var columnFits = true {
        didSet {
            guard columnFits != oldValue else { return }
            sheetOpen = false
        }
    }
    public var chatWidth: Double? {
        didSet {
            guard !restoring, chatWidth != oldValue, let chatWidth else { return }
            updateState("chatWidth", .number(chatWidth))
            cacheLayout()
        }
    }
    public var factoryChatWidth: Double? {
        didSet {
            guard !restoring, factoryChatWidth != oldValue, let factoryChatWidth else { return }
            updateState("factoryChatWidth", .number(factoryChatWidth))
            cacheLayout()
        }
    }
    public var asideWidth: Double? {
        didSet {
            guard !restoring, asideWidth != oldValue, let asideWidth else { return }
            updateState("asideWidth", .number(asideWidth))
        }
    }

    public var routed: (any RoutedSections)? {
        didSet { if routed !== oldValue { routed?.screensChanged() } }
    }
    @ObservationIgnored private var client: CoreClient
    @ObservationIgnored private var subscription: String?
    @ObservationIgnored private var gate: CheckedContinuation<Void, Never>?
    @ObservationIgnored private var starting = false
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var epoch = 0
    @ObservationIgnored private var revs: [String: Int64] = [:]
    @ObservationIgnored private var cells: [String: SlotCell] = [:]
    @ObservationIgnored private var kept = SlotViewCache()
    @ObservationIgnored public let transcripts = TranscriptStores()
    @ObservationIgnored private var listener: Task<Void, Never>?
    @ObservationIgnored private var pluginWatch: Task<Void, Never>?
    @ObservationIgnored private var saving: Task<Void, Never>?
    @ObservationIgnored var restoring = false
    @ObservationIgnored private var focusSerial = 0
    @ObservationIgnored private var focusedSlots: [String: String] = [:]
    @ObservationIgnored private var requestedSection: String?
    @ObservationIgnored private var published: [String: Set<String>] = [:]
    @ObservationIgnored private var wantedSlot: FocusRequest?
    @ObservationIgnored private var wantedAt: ContinuousClock.Instant?
    @ObservationIgnored private var userAt: ContinuousClock.Instant?
    static let launch = UUID().uuidString
    static let userWindow = Duration.seconds(2)
    static let wantedWindow = Duration.seconds(3)
    @ObservationIgnored private let order: @MainActor ([SectionInfo]) -> [SectionInfo]
    @ObservationIgnored private let launchCache: LaunchCache?
    @ObservationIgnored private let chatHint: ChatHint
    @ObservationIgnored let homeRoot: @MainActor () -> String?
    @ObservationIgnored private var sentScreen: ShellScreenReport?
    @ObservationIgnored private var screenSending: Task<Void, Never>?
    @ObservationIgnored private var pendingTerminal: JSONValue?
    @ObservationIgnored private var columnPick: ColumnPick?
    @ObservationIgnored private var speedTarget: SpeedTarget?
    @ObservationIgnored private var speedFrom = SpeedFrom.pass
    public let launchRecord: LaunchRecord?

    public init(
        client: CoreClient,
        workspaceID: String,
        launchCache: LaunchCache? = nil,
        chatHint: ChatHint = ChatHint(),
        order: @escaping @MainActor ([SectionInfo]) -> [SectionInfo] = { $0 },
        homeRoot: @escaping @MainActor () -> String? = { nil }
    ) {
        self.chatHint = chatHint
        self.homeRoot = homeRoot
        self.client = client
        self.workspaceID = workspaceID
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
            guard let events = try? await client.busEvents(pattern: [Topic.pluginChanged, AgentsSection.successorTopic, TerminalsSection.instancesTopic, Self.needsTopic, Self.activitiesTopic, NvimInstances.topic, NvimInstances.closedTopic, TerminalsSection.closedTopic, Self.docShownTopic].joined(separator: ",")) else { return }
            for await event in events {
                switch event.topic {
                case AgentsSection.successorTopic: self?.successor(event.payload)
                case TerminalsSection.instancesTopic: self?.terminalsPublished(event.payload)
                case Self.needsTopic: self?.needsPublished(event.payload)
                case Self.activitiesTopic: self?.activitiesPublished(event.payload)
                case NvimInstances.topic: self?.nvimsPublished(event)
                case NvimInstances.closedTopic: self?.nvimClosed(event.payload)
                case TerminalsSection.closedTopic: self?.terminalClosed(event.payload)
                case Self.docShownTopic: self?.docShown(event.payload)
                default:
                    await self?.refreshSections(generation)
                    await self?.loadTerminals()
                    await self?.loadNvims()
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
        launchSettled = true
        applyRequestedSection()
        cacheLayout()
        sentScreen = nil
        sendScreen()
        openGate()
        guard !isAppScope else { return }
        let pending = pendingTerminal
        pendingTerminal = nil
        Task { [weak self] in
            await self?.loadNeeds()
            await self?.loadActivities()
            self?.openRestored()
            await self?.loadTerminals()
            await self?.loadNvims()
            self?.refreshPaletteNames()
            if let pending { _ = await self?.newTerminal(pending) }
        }
    }

    func adopt(_ sections: [SectionInfo]) {
        launchCache?.plugins(Set(sections.map(\.plugin)))
        let scoped = sections.filter { $0.scope == scope }
        let rail = SectionHosting.rail(scoped)
        let hosted = SectionHosting.hosted(scoped)
        if self.sections != rail { self.sections = rail }
        if hostedSections != hosted { hostedSections = hosted }
        plugins = Set(scoped.map(\.plugin))
        popupSections = scoped.filter { !Popups.slots([$0]).isEmpty }
        let popups = Popups.slots(popupSections)
        if popupSlots != popups { popupSlots = popups }
        cacheLayout()
    }

    private func refreshSections(_ generation: Int) async {
        guard generation == self.generation, let sections = try? await client.uiSections(), generation == self.generation else { return }
        let before = Set(allSections.map(\.id))
        adopt(sections)
        let first = home
        guard connected, !first.isEmpty else { return }
        let gone = before.subtracting(allSections.map(\.id))
        if gone.contains(screens.front) {
            change(ScreenRules.pick(screens, plugin: first, hasTree: SectionSidebar.shows(first, in: self.sections), treeHidden: narrow || isSidebarHidden(first)), focus: false, records: false)
        } else if gone.contains(screens.tree) {
            screens.tree = first
        }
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
        guard RoutedSlots.seat(name) == nil else { return routed?.view(name) }
        guard name == RoutedSlots.chat, let routed, let view = cell(name).view else { return cell(name).view }
        return routed.chat(view)
    }

    public func hasSlot(_ name: String) -> Bool {
        RoutedSlots.seat(name) == nil ? cell(name).present : routed?.hasView(name) == true
    }

    public func launchKind(_ name: String) -> PaneKind? {
        if let seat = RoutedSlots.seat(name) { return launchSettled || hasSlot(name) ? nil : launchRecord?.kinds[seat] }
        let cell = cell(name)
        guard !cell.present, !cell.seen, !launchSettled else { return nil }
        return launchRecord?.kinds[name]
    }

    public func surfaceSessionID(_ name: String) -> String? {
        if RoutedSlots.seat(name) != nil { return nil }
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
        if RoutedSlots.seat(name) != nil { return slot(name)?.tree.firstTextFieldID }
        let cell = cell(name)
        cell.track(.textField)
        return cell.textFieldID
    }

    public func hasComposer(_ name: String) -> Bool {
        if RoutedSlots.seat(name) != nil { return false }
        let cell = cell(name)
        cell.track(.composer)
        return cell.hasComposer
    }

    public func firstTabs(_ name: String) -> SDUINode? {
        if RoutedSlots.seat(name) != nil { return slot(name)?.tree.firstTabs }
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
        if moved(section) { return slot }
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
        guard sidebarDrawer ? drawerOpen : !sidebarHidden else { return nil }
        return "\(selectedSection).sidebar"
    }

    public var sidebarDrawer: Bool {
        narrow || (selectedSection != nil && sidebarHidden)
    }

    public func closeDrawer() {
        guard drawerOpen else { return }
        let held = place == .sidebar
        drawerOpen = false
        if held { focus(.main) }
    }

    public var togglesSidebar: Bool {
        guard let selectedSection, SectionSidebar.shows(selectedSection, in: sections) else { return false }
        return hasSlot("\(selectedSection).sidebar")
    }

    public func worktreeName(_ root: String) -> String {
        AgentsSection.branch(of: root, sidebar: slot(AgentsSection.sidebarSlot)?.tree) ?? URL(fileURLWithPath: root).lastPathComponent
    }

    public func terminal(_ id: String) -> TerminalInstance? {
        terminals.first { $0.id == id }
    }

    public var keysTerminal: String? {
        place == .main ? activity.flatMap(ActivityID.terminalID(of:)) : nil
    }

    public func shown(terminal id: String) -> Bool {
        activity == ActivityID.terminal(id)
    }

    public func showTerminal(_ id: String) {
        change(ScreenRules.show(screens, activity: ActivityID.terminal(terminals.first { $0.session == id }?.id ?? id)))
    }

    public func revealTerminal(session: String) -> Bool {
        guard let terminal = terminals.first(where: { $0.session == session || $0.id == session }) else { return false }
        showTerminal(terminal.id)
        return true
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
        adopt(list)
    }

    public func loadNvims() async {
        guard sections.contains(where: { $0.id == CodeSection.id }) else { return }
        let value = await run(CommandInvocation(id: NvimInstances.command, args: .object([:])))
        guard case .success(let list) = value else { return }
        adopt(NvimInstances.list(list))
    }

    private func nvimsPublished(_ event: BusEvent) {
        guard event.workspace.isEmpty || event.workspace == workspaceID else { return }
        adopt(NvimInstances.list(event.payload))
    }

    private func adopt(_ list: [NvimInstance]) {
        if nvims != list { nvims = list }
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
        adopt(list)
    }

    private func adopt(_ list: [TerminalInstance]) {
        if terminals != list { terminals = list }
    }

    private func loadActivities() async {
        guard let lists = try? await client.activitiesList(workspaceID: workspaceID) else { return }
        for list in lists { adopt(list) }
    }

    private func activitiesPublished(_ payload: JSONValue) {
        guard let list = try? payload.decode(Activities.self), list.workspace == workspaceID else { return }
        adopt(list)
    }

    func adopt(_ list: Activities) {
        let ids = Set(list.list.map(\.id))
        let gone = (published[list.plugin] ?? []).subtracting(ids)
        published[list.plugin] = ids
        var known = activities
        for id in gone { known[id] = nil }
        for activity in list.list { known[activity.id] = activity }
        if known != activities { activities = known }
        leave(gone)
    }

    private func dropDeleted(_ view: String) {
        guard let shown = screens.shown[AgentsSection.id], let session = ActivityID.sessionID(of: shown), viewSlot(of: shown) == view, !openedSessions.contains(session) else { return }
        leave([shown])
    }

    private func leave(_ gone: Set<String>) {
        let next = gone.reduce(screens, ScreenRules.gone)
        guard next != screens else { return }
        let held = place
        screens = next
        if place != held { focusPlace() }
    }

    public var asideShown: Bool {
        guard front == AgentsSection.id, let activity, askDocShown || ActivityID.kind(of: activity) == .session else { return false }
        return AgentsSection.showsAside(slot(AgentsSection.asideSlot)?.tree)
    }

    public var askDocShown: Bool {
        activity.flatMap(ActivityID.askSession(of:)) != nil
    }

    public func hideAside() {
        guard let event = AgentsSection.hideAside(slot(AgentsSection.asideSlot)?.tree, workspace: workspaceID) else { return }
        Task { [weak self] in _ = await self?.send(event) }
        focus(.main)
    }

    public func toggleSidebar() {
        guard let selectedSection, SectionSidebar.shows(selectedSection, in: sections) else { return }
        if narrow {
            if drawerOpen { closeDrawer() } else { drawerOpen = true }
            return
        }
        drawerOpen = false
        if selectedSection == ChatHint.section { dismissChatHint() }
        sidebarHidden.toggle()
    }

    public func dismissChatHint() {
        chatHintShown = false
        chatHint.finish()
    }

    public var chatSlot: String? {
        guard front != AgentsSection.id, front != CodeSection.id || screens.nvimRoot != nil else { return nil }
        let slot = ChatColumn.slot(for: front)
        guard hasSlot(slot), !ChatColumn.hides(front, tree: self.slot(slot)?.tree) else { return nil }
        return slot
    }

    public var chatShown: Bool {
        chatSlot != nil && (columnFits ? !isChatHidden(front) : sheetOpen)
    }

    public var voiceColumnShown = false

    public var columnSlot: String? {
        if voiceColumnShown { return nil }
        if asideShown { return AgentsSection.asideSlot }
        return chatShown ? chatSlot : nil
    }

    public var columnSession: String? {
        if let columnPick, columnPick.root == screens.nvimRoot { return columnPick.session }
        return AgentsSection.shownSession(slot(ChatColumn.slot(for: CodeSection.id))?.tree)
    }

    public var chatHoldsKeys: Bool {
        place == .column && chatSlot != nil
    }

    public func fitColumn(_ fits: Bool, resized: Bool) {
        let held = resized && front == FactorySection.id && chatHoldsKeys
        columnFits = fits
        if held, !fits { sheetOpen = true }
    }

    public func hideChat() {
        guard chatShown else { return }
        let held = place == .column
        leaveVisit()
        chatHintShown = false
        if columnFits { setChatHidden(front, true) } else { sheetOpen = false }
        if held { focus(.main) }
    }

    @discardableResult
    public func toggleChat() -> Task<Void, Never>? {
        guard !chatShown else {
            if !leaveVisit() { hideChat() }
            return nil
        }
        return showChat()
    }

    @discardableResult
    public func showChat() -> Task<Void, Never>? {
        guard let slot = chatSlot else { return nil }
        leaveVisit()
        revealChat(front)
        chatHintShown = front == ChatHint.section && chatHint.show()
        if front == FactorySection.id {
            focus(.column)
            return nil
        }
        screens.place = .column
        return openChat(slot, ["focus": .bool(true)])
    }

    private func openChat(_ slot: String, _ value: [String: JSONValue]) -> Task<Void, Never> {
        let event = UIEvent(workspaceId: workspaceID, slot: slot, nodeId: "panel", action: "open", value: .object(value))
        return Task { [weak self] in _ = await self?.send(event) }
    }

    public func revealSidebar(_ section: String) {
        guard section == selectedSection else { return }
        if sidebarDrawer {
            drawerOpen = true
            return
        }
        sidebarHidden = false
    }

    public func revealChat(_ section: String) {
        if columnFits || section != front { setChatHidden(section, false) } else { sheetOpen = true }
    }

    private func isChatHidden(_ section: String) -> Bool {
        chatHidden[section] ?? ChatColumn.hiddenAtFirst(section)
    }

    private func setChatHidden(_ section: String, _ hidden: Bool) {
        chatHidden[section] = hidden == ChatColumn.hiddenAtFirst(section) ? nil : hidden
    }

    public func markUser() {
        userAt = ContinuousClock.now
    }

    public var userActed: Bool {
        userAt.map { ContinuousClock.now - $0 < Self.userWindow } ?? false
    }

    public func send(_ event: UIEvent) async -> Result<JSONValue, ClubmateError> {
        markUser()
        if RoutedSlots.seat(event.slot) != nil {
            guard let routed else { return .failure(.notRunning) }
            routed.send(event)
            return .success(.null)
        }
        var event = event
        let chat = event.slot == RoutedSlots.chat ? routed : nil
        if let chat {
            guard let own = chat.chat(event) else { return .success(.null) }
            event = own
        }
        if event.action == AgentsSection.refusedAction { refusedDraft = nil }
        let reply = await result { [event] in try await self.client.uiEvent(event) }
        if event.action == "send", case .success = reply { chat?.chatSent() }
        if case .success(let value) = reply { follow(value) }
        return reply
    }

    public func follow(_ reply: JSONValue) {
        if let note = reply["note"]?.stringValue, !note.isEmpty { onNote?(note) }
        if let plugin = reply["open"]?["settings"]?.stringValue, !plugin.isEmpty { openPluginSettings?(plugin) }
        if reply["open"]?["page"]?.stringValue == AgentsSection.decideLocal, let workspace = reply["open"]?["workspace"]?.stringValue, !workspace.isEmpty { decideIn?(workspace) }
        guard let session = reply["take"]?["session"]?.stringValue, let offer = reply["take"]?["offer"]?.stringValue else { return }
        Task { [weak self] in
            if let note = await self?.takeOffer(session: session, offer: offer, browser: true) { self?.onNote?(note) }
        }
    }

    public func events(_ pattern: String) async -> AsyncStream<BusEvent>? {
        try? await client.busEvents(pattern: pattern)
    }

    public func run(_ invocation: CommandInvocation) async -> Result<JSONValue, ClubmateError> {
        await result { try await self.client.commandRun(id: invocation.id, workspaceID: self.workspaceID, args: invocation.args) }
    }

    func names(_ kind: PaletteKind) async throws -> [PaletteThing] {
        try await client.paletteNames(kind, workspaceID: workspaceID)
    }

    var paletteKinds: Set<PaletteKind> {
        Set(PaletteKind.allCases.filter { plugins.contains($0.plugin) })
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
        if let hold = TestMode.slotHold, case .view(let params, _) = message, let slot = params.view?.slot, SlotViewCache.keeps(slot), params.view?.removed != true {
            try? await Task.sleep(for: .seconds(hold))
        }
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
    @ObservationIgnored public var openPluginSettings: (@MainActor (String) -> Void)?
    @ObservationIgnored public var decideIn: (@MainActor (String) -> Void)?
    @ObservationIgnored public var openMoved: (@MainActor (_ place: MovedPlace, _ restored: Bool) -> Void)?

    private func stays(_ address: String) -> Bool {
        address.hasPrefix(AgentsSection.id + ":") && [.needsYou, .running].contains(activities[address]?.state)
    }

    private func moved(_ address: String, row: String? = nil) -> Bool {
        guard let place = MovedPlaces.place(of: address, row: row), !stays(address) else { return false }
        if place == .agents { pick(home) } else { openMoved?(place, false) }
        return true
    }

    private func openRestored() {
        guard let address = restoredAddress, let place = MovedPlaces.place(of: address) else { return }
        restoredAddress = nil
        if stays(address) { return change(ScreenRules.show(screens, activity: address), focus: false) }
        if place != .agents { openMoved?(place, true) }
    }

    private var home: String {
        let stay = order(sections).filter { MovedPlaces.place(of: $0.id) == nil }
        return (stay.first(where: \.opensFirst) ?? stay.first)?.id ?? ""
    }

    public func focus(slot: String, node: String? = nil, field: Bool = false) {
        focusSerial += 1
        focusRequest = FocusRequest(slot: slot, serial: focusSerial, field: field, node: node)
    }

    public func requestFocus(section: String, slot: String) {
        markUser()
        focus(section: section, slot: slot)
    }

    public func showRow(_ row: String, in section: String) {
        if moved(section, row: row) { return }
        let slot = "\(section).sidebar"
        func holds(_ items: [SDUITreeItem]) -> Bool { items.contains { $0.id == row || holds($0.shownChildren) } }
        let shown = holds(self.slot(slot)?.tree.firstNode(type: "tree")?.treeItems() ?? [])
        selectedSection = section
        revealSidebar(section)
        focus(slot: slot, node: shown ? row : nil)
    }

    public func rememberFocus(_ slot: String) {
        if let focused = place(of: slot) {
            wantedSlot = nil
            screens.place = focused
        }
        guard let section = SectionHosting.section(ofSlot: slot, in: sections.map(\.id)) else { return }
        focusedSlots[section] = slot
    }

    public func place(of slot: String) -> Place? {
        let base = slot.hasSuffix(".field") ? String(slot.dropLast(".field".count)) : slot
        func inside(_ outer: String?) -> Bool {
            outer.map { base == $0 || base.hasPrefix($0 + "/") || base.hasPrefix($0 + ".") } ?? false
        }
        if inside("\(screens.tree).sidebar") { return .sidebar }
        if inside(columnSlot) { return .column }
        if inside(mainFocus) || inside("\(front).main") { return .main }
        return nil
    }

    public func givesKeys(to slot: String) -> Bool {
        place(of: slot).map { $0 == place } ?? true
    }

    private func focus(_ params: UIFocusNotification) {
        guard params.subscription == subscription else { return }
        if params.direct == true { markUser() }
        if params.section == CodeSection.id, let root = params.root, !root.isEmpty { return openNvim(root) }
        if params.section == TerminalsSection.id, let node = params.node, !node.isEmpty { return showTerminal(node) }
        focus(section: params.section, slot: params.slot, field: params.field ?? false, node: params.section == TerminalsSection.id ? nil : params.node)
    }

    public func openNvim(_ root: String) {
        change(ScreenRules.show(screens, activity: ActivityID.nvim(root: root)))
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

    var isAppScope: Bool { workspaceID.isEmpty }

    private var scope: String { isAppScope ? "app" : "workspace" }

    private func describe(_ error: any Error) -> String {
        (error as? ClubmateError)?.message ?? "\(error)"
    }

    func replace(with views: [SlotView]) {
        let mine = Dictionary(views.filter { $0.workspaceId == workspaceID }.map { ($0.slot, $0) }) { _, last in last }
        for name in cells.keys where mine[name] == nil { drop(name) }
        for (name, view) in mine { store(view, in: name) }
        revs = mine.mapValues(\.rev)
    }

    private func apply(_ update: SlotUpdate) -> Bool {
        guard update.workspaceId == workspaceID, update.rev > revs[update.slot] ?? 0 else { return true }
        let state = TranscriptSignposts.signposter.beginInterval("slot.apply")
        defer { TranscriptSignposts.signposter.endInterval("slot.apply", state) }
        if update.removed == true {
            revs[update.slot] = update.rev
            drop(update.slot)
            return true
        }
        guard let view = update.view(over: cells[update.slot]?.view) else { return false }
        revs[view.slot] = view.rev
        store(view, in: view.slot)
        return true
    }

    private func drop(_ name: String) {
        guard SlotViewCache.keeps(name), let view = cells[name]?.view else {
            cells[name]?.set(nil)
            return
        }
        guard !kept.holds(name) else { return }
        kept.keep(name)
        let tree = view.tree
        Task { [weak self] in
            let bytes = await Self.bytes(of: tree)
            guard let self else { return }
            for old in self.kept.cost(name, bytes: bytes) {
                self.cells[old]?.set(nil)
                self.transcripts.drop(Self.transcript(ofSlot: old))
            }
        }
    }

    @concurrent private static func bytes(of tree: SDUINode) async -> Int {
        tree.approximateBytes
    }

    static func transcript(ofSlot name: String) -> String {
        name.dropFirst(AgentsSection.sessionViewPrefix.count) + "/transcript"
    }

    private func store(_ view: SlotView, in name: String) {
        let cell = cell(name)
        kept.fresh(name)
        if popupSlots.contains(name), Popups.isOpen(view), cell.view.map(Popups.isOpen) != true {
            popupOrder.removeAll { $0 == name }
            popupOrder.append(name)
        }
        cell.set(view)
        if name == ChatColumn.slot(for: CodeSection.id) { settleColumn(view.tree) }
        if view.tree.type == "empty", view.tree.string("text")?.isEmpty != false { dropDeleted(name) }
        Interactions.mark("slot " + name)
        Interactions.changed()
        if name == AgentsSection.asideSlot || name == AgentsSection.mainSlot { sendScreen() }
        guard connected, let launchCache, PaneKind.caches(name) else { return }
        let kind = PaneKind.of(view.tree)
        if launchCache.record(workspaceID)?.kinds[name] != kind { launchCache.update(workspaceID) { $0.kinds[name] = kind } }
    }

    public func cacheLayout() {
        guard let launchCache, connected, !restoring else { return }
        var kinds = Dictionary(uniqueKeysWithValues: cells.compactMap { name, cell in
            cell.view.flatMap { PaneKind.caches(name) ? (name, PaneKind.of($0.tree)) : nil }
        })
        for slot in RoutedSlots.kept { kinds[slot] = routed?.view(slot).map { PaneKind.of($0.tree) } ?? launchCache.record(workspaceID)?.kinds[slot] }
        launchCache.update(workspaceID) { record in
            record.sections = sections.map { LaunchSection(id: $0.id, title: $0.title, icon: $0.icon, sidebar: $0.sidebar) }
            record.selected = selectedSection
            record.kinds = kinds
            record.hidden = nil
            record.hiddenSidebars = hiddenSidebars
            record.chatHidden = chatHidden
            record.sidebarWidth = sidebarWidth
            record.chatWidth = chatWidth
            record.factoryChatWidth = factoryChatWidth
            record.screens = screens
            record.dock = dock
        }
    }

    private func restore(from state: JSONValue?) {
        let saved = state?.objectValue ?? [:]
        restoring = true
        let ordered = order(sections)
        dock = (try? saved[ShellKeys.dock]?.decode(DockState.self)) ?? DockState(order: DockModel.plugins(ordered).map(\.id))
        restoreScreens(from: saved, first: home)
        if let requestedSection { select(requestedSection) }
        restoredNvim = front == CodeSection.id ? screens.nvimRoot : nil
        sidebarWidth = saved["sidebarWidth"]?.numberValue
        hiddenSidebars = Self.hiddenSidebars(saved["sidebarHidden"], picked: screens.tree)
        chatHidden = saved["chatHidden"]?.objectValue?.compactMapValues(\.boolValue) ?? [:]
        chatWidth = saved["chatWidth"]?.numberValue
        factoryChatWidth = saved["factoryChatWidth"]?.numberValue
        asideWidth = saved["asideWidth"]?.numberValue
        restoreRecents(from: saved)
        restoring = false
    }

    static func hiddenSidebars(_ saved: JSONValue?, picked: String) -> [String: Bool] {
        if let flag = saved?.boolValue { return flag ? [picked: true] : [:] }
        return (saved?.objectValue ?? [:]).compactMapValues { $0.boolValue == true ? true : nil }
    }

    public func startedRestored(_ root: String) -> Bool {
        guard restoredNvim == root else { return false }
        restoredNvim = nil
        return true
    }

    public var activity: String? {
        if let shown = screens.activity { return shown }
        switch front {
        case "", CodeSection.id, TerminalsSection.id: return nil
        case AgentsSection.id:
            let selected = AgentsSection.selected(sidebar: slot(AgentsSection.sidebarSlot)?.tree)
            return selected.flatMap { AgentsSection.isSession($0) ? ActivityID.session($0) : nil } ?? ActivityID.main(front)
        default: return home(of: front).map { front + ":" + $0 } ?? ActivityID.main(front)
        }
    }

    private func home(of section: String) -> String? {
        guard let info = allSections.first(where: { $0.id == section }), info.views, let home = info.home, !home.isEmpty else { return nil }
        guard let open = home.firstIndex(of: "{"), let close = home.lastIndex(of: "}"), open < close else { return home }
        let tree = String(home[home.index(after: open)..<close])
        guard let picked = slot(section + ".sidebar")?.tree.node(type: "tree", id: tree)?.string("selected"), !picked.isEmpty else { return nil }
        return home[..<open] + picked + home[home.index(after: close)...]
    }

    public var place: Place {
        switch screens.place {
        case .sidebar where sidebarSlot == nil: .main
        case .column where columnSlot == nil: .main
        case let place: place
        }
    }

    public func pick(_ plugin: String, focus moves: Bool = true, drawer: Bool = false) {
        if moved(plugin) { return }
        let hasTree = SectionSidebar.shows(plugin, in: sections)
        change(ScreenRules.pick(screens, plugin: plugin, hasTree: hasTree, treeHidden: (narrow || isSidebarHidden(plugin)) && !(drawer && drawerOpen)), focus: moves, drawer: drawer)
    }

    public func change(_ next: Screens, focus moves: Bool = true, drawer: Bool = false, records: Bool = true) {
        if next != screens {
            let left = records ? activity : nil
            let before = screens, session = lastSession
            screens = next
            if records { record(left: left, came: activity) }
            Interactions.mark("screen")
            measure(from: before, session: session)
        }
        if !drawer { drawerOpen = false }
        if moves { focusPlace() }
    }

    private enum SpeedFrom {
        case pass
        case handed(SpeedInput.Token?, jump: Bool)
    }

    private struct SpeedTarget: Equatable {
        let front: String
        var shown: String?
    }

    public var showsContent: Bool? {
        activity.flatMap(viewSlot(of:)).map(hasSlot)
    }

    private var lastSession: String? {
        screens.shown[AgentsSection.id].flatMap(ActivityID.sessionID(of:)) ?? AgentsSection.selected(sidebar: slot(AgentsSection.sidebarSlot)?.tree)
    }

    private func measure(from before: Screens, session: String?) {
        guard let open = opened(from: before, session: session) else { return }
        let target = SpeedTarget(front: front, shown: screens.activity)
        let state: @MainActor () -> SpeedTrace.Content = { [weak self] in
            guard let self, self.speedTarget == SpeedTarget(front: self.front, shown: self.screens.activity) else { return .gone }
            return self.showsContent.map { $0 ? .ready : .waiting } ?? .bare
        }
        switch speedFrom {
        case .pass: Speed.begin(open, state: state)
        case .handed(let token?, _): Speed.begin(open, from: token, state: state)
        case .handed(nil, _): return
        }
        speedTarget = target
    }

    private func opened(from before: Screens, session: String?) -> SpeedOpen? {
        if front == AgentsSection.id, let shown = screens.activity.flatMap(ActivityID.sessionID(of:)), shown != session {
            if pendingSessions.contains(shown) { return .sessionNew }
            if case .handed(_, jump: true) = speedFrom { return .sessionJump }
            return .sessionSwitch
        }
        let open = SpeedOpen(section: front)
        return SpeedOpen(section: before.front) == open ? nil : open
    }

    func measured<Value>(from token: SpeedInput.Token?, jump: Bool = false, _ change: () -> Value) -> Value {
        speedFrom = .handed(token, jump: jump)
        defer { speedFrom = .pass }
        return change()
    }

    func succeed(_ old: String, by new: String) {
        screens = ScreenRules.successor(screens, old: old, new: new)
        recents.replace(ActivityID.session(old), with: ActivityID.session(new))
        if speedTarget?.shown == ActivityID.session(old) { speedTarget?.shown = ActivityID.session(new) }
    }

    public func focus(_ place: Place) {
        if place == .sidebar { return focusSidebar() }
        screens.place = place
        focusPlace()
    }

    public func focusPlace() {
        switch place {
        case .sidebar:
            let sidebar = "\(screens.tree).sidebar"
            focus(slot: focusedSlots[screens.tree].flatMap { $0.hasPrefix(sidebar) ? $0 : nil } ?? sidebar)
        case .main: focus(slot: mainFocus)
        case .column: if let columnSlot { focus(slot: columnSlot) }
        }
    }

    public var mainFocus: String {
        guard let activity else { return "screen/" + front }
        return viewSlot(of: activity) ?? "screen/" + activity
    }

    public func viewSlot(of activity: String) -> String? {
        let kind = ActivityID.kind(of: activity)
        guard kind != .nvim, kind != .terminal else { return nil }
        let plugin = ActivityID.plugin(of: activity)
        let local = ActivityID.local(of: activity)
        if local != ActivityID.mainLocal, allSections.contains(where: { $0.id == plugin && $0.views }) { return "\(plugin).view/\(local)" }
        return "\(plugin).main"
    }

    public func title(of activity: String) -> String {
        if let root = ActivityID.nvimRoot(of: activity) { return "nvim · \(worktreeName(root))" }
        if let known = activities[activity]?.title, !known.isEmpty { return known }
        switch ActivityID.kind(of: activity) {
        case .session:
            let id = ActivityID.sessionID(of: activity) ?? ""
            if pendingSessions.contains(id) { return "New session" }
            return AgentsSection.title(of: id, sidebar: slot(AgentsSection.sidebarSlot)?.tree) ?? id
        case .nvim: return "nvim"
        case .terminal: return ActivityID.terminalID(of: activity).flatMap(terminal)?.title ?? "Terminal"
        case .page:
            let plugin = ActivityID.plugin(of: activity)
            return allSections.first { $0.id == plugin }?.title ?? plugin
        }
    }

    public func root(of activity: String) -> String? {
        if let root = ActivityID.nvimRoot(of: activity) { return root }
        if let id = ActivityID.terminalID(of: activity), let root = terminal(id)?.root { return root }
        if let root = activities[activity]?.root, !root.isEmpty { return root }
        guard let session = ActivityID.sessionID(of: activity) else { return nil }
        return AgentsSection.worktree(of: session, sidebar: slot(AgentsSection.sidebarSlot)?.tree, home: homeRoot())
    }

    public var keysRoot: String? {
        activity.flatMap(root(of:)) ?? homeRoot()
    }

    public func pickRow(_ row: String, in plugin: String, activity: String? = nil, step: Bool = false) {
        if activity == AgentsSection.decidePage { return decide() }
        let target = activity ?? (plugin == AgentsSection.id && AgentsSection.isSession(row) ? ActivityID.session(row) : ActivityID.main(plugin))
        let moves = ActivityID.kind(of: target) != .page || narrow && !row.hasPrefix(SidebarDrawer.groupPrefix)
        change(ScreenRules.show(screens, activity: target, at: moves ? .main : place), focus: moves, drawer: !moves, records: !step)
    }

    public func showSession(_ session: String) {
        change(ScreenRules.show(screens, activity: ActivityID.session(session)))
    }

    public func toggleCode() {
        let root = [AgentsSection.id, TerminalsSection.id].contains(front) ? activity.flatMap(root(of:)) : nil
        switch ScreenRules.code(screens, root: root, chat: columnSession) {
        case .failure(let note):
            onNote?(note.text)
        case .success(.agents):
            pick(AgentsSection.id)
        case .success(.session(let session)):
            showSession(session)
            send(select: session)
        case .success(.nvim(let root)):
            let session = activity.flatMap(ActivityID.sessionID(of:))
            show(ActivityID.nvim(root: root))
            if let session { pickColumn(session, root: root, focus: false) }
        }
    }

    public func showNeed(_ session: String) {
        guard !showNeedBeside(session) else { return }
        showSession(session)
        send(select: session)
    }

    public func showNeedBeside(_ session: String) -> Bool {
        let activity = ActivityID.session(session)
        guard activities[activity]?.ask != true, let root = screens.nvimRoot else { return false }
        let next = ScreenRules.needs(screens, session: session, root: self.root(of: activity))
        guard next.front == CodeSection.id else { return false }
        revealChat(CodeSection.id)
        change(next)
        pickColumn(session, root: root, focus: true)
        return true
    }

    private func pickColumn(_ session: String, root: String, focus: Bool) {
        let pick = ColumnPick(root: root, session: session)
        columnPick = pick
        sendScreen()
        let event = UIEvent(workspaceId: workspaceID, slot: ChatColumn.slot(for: CodeSection.id), nodeId: "panel", action: "open", value: .object([
            "root": .string(root), "session": .string(session), "focus": .bool(focus),
        ]))
        Task { [weak self] in
            let result = await self?.send(event)
            guard let self, self.columnPick == pick else { return }
            if case .failure = result { self.columnPick = nil } else { self.columnPick?.answered = true }
        }
    }

    private func settleColumn(_ tree: SDUINode) {
        guard let pick = columnPick, pick.answered || AgentsSection.shownSession(tree) == pick.session else { return }
        columnPick = nil
    }

    func send(select row: String) {
        let event = UIEvent(workspaceId: workspaceID, slot: AgentsSection.sidebarSlot, nodeId: "sessions", action: "select", value: .string(row))
        Task { [weak self] in _ = await self?.send(event) }
    }

    public func showCard(_ card: String) {
        change(ScreenRules.show(screens, activity: RecentThings.cardPrefix + card))
    }

    @discardableResult
    private func leaveVisit() -> Bool {
        guard let activity, CardVisit.shown(in: activity) else { return false }
        change(ScreenRules.show(screens, activity: CardVisit.without(activity), at: place), focus: false)
        return true
    }

    public func showPage(_ open: NotifyOpen) {
        markUser()
        if moved(open.activity) { return }
        change(ScreenRules.show(screens, activity: open.activity))
    }

    public func decide() {
        Task { [weak self] in
            if let error = await self?.openDecisions() { self?.onNote?(error.message) }
        }
    }

    public func openDecisions() async -> ClubmateError? {
        markUser()
        let from = screens.deciding ? "" : activity.map(title(of:)) ?? ""
        switch await run(CommandInvocation(id: AgentsSection.decideCommand, args: .object(["from": .string(from)]))) {
        case .failure(let error): return error
        case .success: change(screens.decide(seen: activity))
        }
        return nil
    }

    public func leaveDecisions() {
        guard screens.deciding else { return }
        markUser()
        guard let held = screens.decided() else { return change(ScreenRules.gone(screens, AgentsSection.decidePage)) }
        change(held)
    }

    public func showNeedsRow(_ row: String) {
        guard let session = RowSplit.session(row) else {
            send(select: row)
            return showAgentsRow(row)
        }
        showNeed(session)
    }

    public func runShowing(_ invocation: CommandInvocation, from token: SpeedInput.Token? = nil) async -> ClubmateError? {
        if invocation.id == AgentsSection.decideCommand { return await openDecisions() }
        markUser()
        switch await run(invocation) {
        case .failure(let error):
            return error
        case .success(let reply):
            show(reply, of: invocation.id, from: token)
            return nil
        }
    }

    func show(_ reply: JSONValue, of command: String, from token: SpeedInput.Token?) {
        if let session = reply["session"]?.stringValue, !session.isEmpty {
            measured(from: token, jump: true) {
                if command == AgentsSection.needsCommand { showNeed(session) } else { showSession(session) }
            }
        } else if let card = reply["card"]?.stringValue, !card.isEmpty {
            measured(from: nil) { showCard(card) }
        } else if let plugin = reply["settings"]?.stringValue, !plugin.isEmpty {
            openPluginSettings?(plugin)
        } else if let page = reply["page"]?.stringValue, !page.isEmpty {
            measured(from: nil) { showPage(page) }
            if command == AgentsSection.needsCommand { send(select: page) }
        }
    }

    public func runNew(_ invocation: CommandInvocation, draft: String = "", from token: SpeedInput.Token? = nil) async -> ClubmateError? {
        let opening = measured(from: token) { openNewSession() }
        if !draft.isEmpty { drafts.seed(draft, session: opening.session) }
        var args = invocation.args.objectValue ?? [:]
        args["session"] = .string(opening.session)
        switch await run(CommandInvocation(id: invocation.id, args: .object(args))) {
        case .failure(let error):
            opening.done(false)
            return error
        case .success(let reply):
            if let session = reply["session"]?.stringValue, !session.isEmpty, session != opening.session {
                succeed(opening.session, by: session)
            }
            let waiting = activity == ActivityID.session(opening.session)
            let kept = reply["kept"]?.boolValue == true
            opening.done(!kept)
            if let page = reply["page"]?.stringValue, !page.isEmpty {
                let typed = kept ? drafts.take(session: opening.session) : ""
                if !typed.isEmpty { refusedDraft = (AgentsSection.pageViewPrefix + page, typed) }
                if waiting { showPage(page) }
            }
            return nil
        }
    }

    public func openNewSession(from slot: String) -> OpeningSession {
        let refused = refusedDraft.flatMap { $0.slot == slot ? $0 : nil }
        let opening = openNewSession()
        guard let refused else { return opening }
        drafts.seed(refused.text, session: opening.session)
        return OpeningSession(session: opening.session) { [weak self] created in
            opening.done(created)
            guard !created, let self else { return }
            refusedDraft = (slot, drafts.take(session: opening.session))
        }
    }

    public func openNewSession(id session: String = AgentSessionID.make()) -> OpeningSession {
        refusedDraft = nil
        let before = screens
        pendingSessions.insert(session)
        openedSessions.insert(session)
        showSession(session)
        let opened = screens
        return OpeningSession(session: session) { [weak self] created in
            guard let self else { return }
            self.pendingSessions.remove(session)
            guard !created else { return }
            if self.screens == opened {
                self.change(before)
            } else {
                self.screens = ScreenRules.gone(self.screens, ActivityID.session(session))
            }
            self.recents.remove(ActivityID.session(session))
        }
    }

    public func showAgentsRow(_ row: String) {
        let id = row.hasPrefix(RowSplit.mirrorPrefix) ? String(row.dropFirst(RowSplit.mirrorPrefix.count)) : row
        if AgentsSection.isSession(id) {
            showSession(id)
        } else if ["run:", "graph:", "gate:"].contains(where: id.hasPrefix) {
            showPage(id)
        }
    }

    private func showPage(_ page: String) {
        let activity = AgentsSection.id + ":page/" + page
        if moved(activity) { return }
        change(ScreenRules.show(screens, activity: activity))
    }

    public func show(_ activity: String) {
        if moved(activity) { return }
        let state = activities[activity]?.state
        change(ScreenRules.show(screens, activity: activity))
        if state == .notStarted || state == .exited { start(activity) }
    }

    private func start(_ activity: String) {
        let invocation: CommandInvocation
        if let root = ActivityID.nvimRoot(of: activity) {
            invocation = CommandInvocation(id: RowSplit.nvimStartCommand, args: .object(["root": .string(root)]))
        } else if let id = ActivityID.terminalID(of: activity), activities[activity]?.state == .exited {
            invocation = CommandInvocation(id: TerminalsSection.restartCommand, args: .object(["id": .string(id)]))
        } else {
            return
        }
        Task { [weak self] in _ = await self?.run(invocation) }
    }

    public func pickDock(_ index: Int) {
        guard let picked = ShellRules.pickPlugin(index: index, dock: DockState(order: dockPlugins.map(\.id))) else { return }
        pickDock(picked)
    }

    public func pickDock(_ plugin: String) {
        if plugin == front, sidebarDrawer, drawerOpen { return closeDrawer() }
        pick(plugin, drawer: true)
    }

    public func walk(_ delta: Int, side: SidebarSide = .left) {
        let sidebar = SectionSidebar.shows(screens.tree, in: sections)
        guard let target = ScreenRules.step(place, by: delta, sidebar: sidebar, column: columnSlot != nil, side: side) else { return }
        drawerOpen = false
        focus(target)
    }

    public func focusSidebar() {
        guard let section = selectedSection, SectionSidebar.shows(section, in: sections) else { return }
        if sidebarDrawer { drawerOpen = true }
        screens.place = .sidebar
        focusPlace()
    }

    private func nvimClosed(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == workspaceID, let closed = payload["activity"]?.stringValue, closed == activity, place == .main else { return }
        focusPlace()
    }

    private func terminalClosed(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == workspaceID, let closed = payload["activity"]?.stringValue, let plugin = ScreenRules.closed(screens, activity: closed) else { return }
        pick(plugin)
    }

    private func successor(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == workspaceID, let old = payload["old"]?.stringValue, let new = payload["new"]?.stringValue else { return }
        succeed(old, by: new)
    }

    public func takeOffer(session: String, offer: String, browser: Bool = false) async -> String? {
        markUser()
        if browser, takeOverBrowser?(session) != true { return OfferTaken.browserBusyNote }
        let invocation = CommandInvocation(id: AgentsSection.offerTakeCommand, args: .object(["session": .string(session), "offer": .string(offer)]))
        switch await run(invocation) {
        case .failure(let error):
            return error.message
        case .success(let value):
            guard let taken = try? value.decode(OfferTaken.self) else { return nil }
            guard let move = taken.move else { return taken.note }
            switch move.kind {
            case .scratch:
                if let root = move.root { openNvim(root) }
            case .terminal:
                if let terminal = move.terminal { showTerminal(terminal) }
            case .place:
                guard let section = move.section else { break }
                focus(section: section, slot: move.slot ?? "", node: move.node)
            case .browser:
                break
            case .settings:
                if let plugin = move.plugin { openPluginSettings?(plugin) }
            }
            return nil
        }
    }

    private func focus(section: String, slot: String, field: Bool = false, node: String? = nil) {
        let address = Self.activity(ofSlot: slot) ?? section
        if MovedPlaces.place(of: address) != nil, !stays(address), address != activity {
            if userActed { _ = moved(address, row: node) }
            return
        }
        guard let target = SectionHosting.resolve(section, slot: slot.isEmpty ? "\(section).main" : slot, in: allSections) else { return }
        let request = FocusRequest(slot: target.slot, serial: 0, field: field, node: node)
        let chat = ChatColumn.section(ofSlot: target.slot)
        if userActed, let next = bringing(target, chat: chat != nil) {
            change(next, focus: false)
            if activity.map(CardVisit.shown) == true { revealChat(front) }
        }
        if chat == FactorySection.id, chat == front, !chatShown {
            if userActed { claim(FocusRequest(slot: "\(front).main", serial: 0), at: .main) }
            return
        }
        if let chat, chat == front { revealChat(chat) }
        let column = chat == front || front == AgentsSection.id && target.slot == AgentsSection.asideSlot
        guard let place = column ? .column : place(of: target.slot) else {
            wantedSlot = request
            wantedAt = ContinuousClock.now
            return
        }
        claim(request, at: place)
    }

    private func bringing(_ target: SectionTarget, chat: Bool) -> Screens? {
        if target.slot.hasSuffix("." + Popups.name) { return nil }
        if let activity = Self.activity(ofSlot: target.slot) { return ScreenRules.show(screens, activity: activity) }
        let hasTree = SectionSidebar.shows(target.section, in: sections)
        let picked = ScreenRules.pick(screens, plugin: target.section, hasTree: hasTree, treeHidden: false)
        if target.slot.hasPrefix("\(target.section).sidebar") { return ScreenRules.focus(picked, .sidebar) }
        return ScreenRules.focus(picked, chat || target.slot == AgentsSection.asideSlot ? .column : .main)
    }

    private func claim(_ request: FocusRequest, at place: Place) {
        wantedSlot = nil
        screens.place = place
        if place != .sidebar {
            drawerOpen = false
        } else if sidebarDrawer, userActed {
            drawerOpen = true
        }
        let shown = request.slot.hasSuffix(".main") ? mainFocus : request.slot
        focus(slot: shown, node: request.node, field: request.field)
    }

    static func activity(ofSlot slot: String) -> String? {
        let base = slot.hasSuffix(".field") ? String(slot.dropLast(".field".count)) : slot
        if let range = base.range(of: ".view/") {
            let plugin = String(base[..<range.lowerBound])
            var local = String(base[range.upperBound...])
            if plugin == AgentsSection.id {
                let parts = local.split(separator: "/", maxSplits: 2, omittingEmptySubsequences: false)
                if parts.count > 2, parts[0] == "session" { local = parts[0] + "/" + parts[1] }
            }
            return plugin + ":" + local
        }
        return nil
    }

    public func claimWanted() {
        if let at = wantedAt, ContinuousClock.now - at > Self.wantedWindow {
            wantedSlot = nil
            wantedAt = nil
        }
        guard let wanted = wantedSlot, let place = place(of: wanted.slot) else { return }
        claim(wanted, at: place)
    }

    public var onScreen: [String] {
        windowReport.onScreen
    }

    private var windowReport: ShellScreenReport {
        ShellScreenReport(workspaceId: workspaceID, screens: effective, place: place, chat: front == CodeSection.id && chatShown ? columnSession : nil, bound: bound)
    }

    var screenReport: ShellScreenReport {
        var report = windowReport
        report.onScreen += WorkspacePage.allCases.filter(watchedPages.contains).map { ShellItem.page($0.section) }.filter { !report.onScreen.contains($0) }
        if let keys = report.viewsKeys, let session = ActivityID.sessionID(of: keys) {
            report.typing = drafts.typing(session: session)
        }
        report.launch = Self.launch
        return report
    }

    private var effective: Screens {
        var shown = screens
        shown.shown[front] = activity
        return shown
    }

    private var bound: [String] {
        guard asideShown, let activity else { return [] }
        if let owner = ActivityID.askSession(of: activity) { return ["ask:\(owner)"] }
        guard let session = ActivityID.sessionID(of: activity) else { return [] }
        return ["aside:\(session)"]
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

    func updateState(_ key: String, _ value: JSONValue) {
        guard !isAppScope else { return }
        let previous = saving
        saving = Task {
            await previous?.value
            try? await client.uiStatePatch(workspaceID: workspaceID, key: key, value: value)
        }
    }
}

private struct ColumnPick: Equatable {
    let root: String
    let session: String
    var answered = false
}
