import CoreGraphics
import Foundation
import Observation

@MainActor
@Observable
public final class WindowShell {
    /// The key of the workspace on this Mac.
    public let workspaceID: String
    /// The id that the computer of the workspace knows. Each call and each event has this one.
    let wireID: String
    /// Terminals, editors and paths belong to this Mac only.
    public let isLocal: Bool
    public let drafts = ComposerDrafts()
    @ObservationIgnored private var refusedDraft: (slot: String, text: String)?
    public private(set) var sections: [SectionInfo] = []
    /// Every section that the computer lists for this person, also those with no dock slot.
    private var listed: Set<String> = []
    public private(set) var hostedSections: [SectionInfo] = []
    private var plugins: Set<String> = []
    public var connected: Bool { online && (restored || isAppScope) }
    /// Counts the starts of the plugin `editors`, which keeps the layout of a review only while it runs.
    public private(set) var editorsStarts = 0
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
            routed?.screensChanged()
            guard !restoring else { return }
            remember()
            cacheLayout()
        }
    }
    /// The page that a search, a notification, ⌘K, a link or a command brought to the front. The list unfolds the rows above its row once.
    @ObservationIgnored private var jumped: String?
    public private(set) var pendingSessions: Set<String> = []
    private var openedSessions: Set<String> = []
    @ObservationIgnored public var waitingRows: (() -> [HubRow])?
    @ObservationIgnored public var onNote: ((String) -> Void)?
    @ObservationIgnored public var onFailure: ((String) -> Void)?
    public var dock = DockState() {
        didSet {
            guard !restoring, dock != oldValue else { return }
            remember()
        }
    }
    public internal(set) var recents = RecentThings() {
        didSet {
            guard !restoring, recents != oldValue else { return }
            remember()
        }
    }
    public internal(set) var recentCommands: [String] = [] {
        didSet {
            guard !restoring, recentCommands != oldValue else { return }
            remember()
        }
    }
    @ObservationIgnored public private(set) lazy var paletteNames = makePaletteNames()
    public private(set) var activities: [String: Activity] = [:]
    public private(set) var terminals: [TerminalInstance] = []
    private var frontReviews = FrontReviews()
    public var terminalList: String?
    @ObservationIgnored private var restoredEditor: (root: String, screens: Screens)?
    @ObservationIgnored private var openingEditors: Set<String> = []
    @ObservationIgnored private var restoredAddress: String?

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
            remember()
            cacheLayout()
        }
    }
    public var hiddenSidebars: [String: Bool] = [:] {
        didSet {
            guard !restoring, hiddenSidebars != oldValue else { return }
            remember()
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
            remember()
            cacheLayout()
        }
    }
    public private(set) var chatHintShown = false
    public var narrow = false {
        didSet {
            guard narrow != oldValue else { return }
            if !narrow { drawerOpen = false }
            if place == .main { focusPlace() }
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
            remember()
            cacheLayout()
        }
    }
    public var factoryChatWidth: Double? {
        didSet {
            guard !restoring, factoryChatWidth != oldValue, let factoryChatWidth else { return }
            remember()
            cacheLayout()
        }
    }
    public var asideWidth: Double? {
        didSet {
            guard !restoring, asideWidth != oldValue, let asideWidth else { return }
            remember()
        }
    }

    /// The pages whose aside the user put away.
    private var asidesHidden: [String] = [] {
        didSet { if asidesHidden != oldValue { remember() } }
    }
    private static let keptAsides = 100

    public var routed: (any RoutedSections)? {
        didSet { if routed !== oldValue { routed?.screensChanged() } }
    }
    @ObservationIgnored private var client: CoreClient
    private var online = false
    private var restored = false
    @ObservationIgnored private var recalled = false
    @ObservationIgnored private var memory: ShellState?
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var epoch = 0
    @ObservationIgnored private var listener: Task<Void, Never>?
    @ObservationIgnored private var pluginWatch: Task<Void, Never>?
    @ObservationIgnored private var restoring = false
    @ObservationIgnored private var focusSerial = 0
    @ObservationIgnored private var focusedSlots: [String: String] = [:]
    @ObservationIgnored private var requestedSection: String?
    @ObservationIgnored private var published: [String: Set<String>] = [:]
    @ObservationIgnored private var wantedSlot: FocusRequest?
    @ObservationIgnored private var wantedAt: ContinuousClock.Instant?
    @ObservationIgnored private var userAt: ContinuousClock.Instant?
    static let userWindow = Duration.seconds(2)
    static let wantedWindow = Duration.seconds(3)
    @ObservationIgnored private let order: @MainActor ([SectionInfo]) -> [SectionInfo]
    @ObservationIgnored private let launchCache: LaunchCache?
    @ObservationIgnored private let chatHint: ChatHint
    @ObservationIgnored let homeRoot: @MainActor () -> String?
    @ObservationIgnored private var pendingTerminal: JSONValue?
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
        let key = WorkspaceKey(workspaceID)
        wireID = key.workspace
        isLocal = key.isLocal
        self.launchCache = workspaceID.isEmpty ? nil : launchCache
        launchRecord = workspaceID.isEmpty ? nil : launchCache?.record(workspaceID)
        self.order = order
    }

    public func start() async throws {
        guard listener == nil else { return }
        let generation = self.generation
        let stream = client.subscribeNotifications()
        listener = Task { [weak self] in
            for await _ in stream {}
            guard !Task.isCancelled else { return }
            self?.online = false
        }
        let client = self.client
        pluginWatch = Task { [weak self] in
            // Another computer refuses the topics that only its own Mac needs.
            guard let events = try? await client.busEvents(pattern: self?.isLocal == false ? Topic.pluginChanged : [Topic.pluginChanged, AgentsSection.successorTopic, TerminalsSection.instancesTopic, Self.needsTopic, Self.activitiesTopic, FrontReviews.topic, TerminalsSection.closedTopic, Self.docShownTopic].joined(separator: ",")) else { return }
            for await event in events {
                switch event.topic {
                case AgentsSection.successorTopic: self?.successor(event.payload)
                case TerminalsSection.instancesTopic: self?.terminalsPublished(event.payload)
                case Self.needsTopic: self?.needsPublished(event.payload)
                case Self.activitiesTopic: self?.activitiesPublished(event.payload)
                case FrontReviews.topic: self?.reviewPublished(event.payload)
                case TerminalsSection.closedTopic: self?.terminalClosed(event.payload)
                case Self.docShownTopic: self?.docShown(event.payload)
                default:
                    if event.payload["id"]?.stringValue == EditorState.plugin, event.payload["running"]?.boolValue == true { self?.editorsStarts += 1 }
                    await self?.refreshSections(generation)
                    await self?.loadTerminals()
                    await self?.loadReviews()
                }
            }
        }
        do {
            let sections = try await client.uiSections(workspace: wireID)
            guard generation == self.generation else { return }
            adopt(sections)
        } catch {
            if generation == self.generation {
                halt()
                if (error as? ClubmateError)?.isTransient != true { failure = describe(error) }
            }
            throw error
        }
        online = true
        failure = nil
        if restored {
            leaveHiddenSection()
            settled()
        } else {
            restore()
        }
    }

    private func settled() {
        launchSettled = true
        applyRequestedSection()
        cacheLayout()
        let pending = pendingTerminal
        pendingTerminal = nil
        Task { [weak self] in
            await self?.loadNeeds()
            await self?.loadActivities()
            self?.openRestored()
            await self?.loadTerminals()
            self?.openRestoredEditor()
            await self?.loadReviews()
            self?.refreshPaletteNames()
            if let pending { _ = await self?.newTerminal(pending) }
        }
    }

    /// The computer lists no section whose first page the person may not see. A page of it can still be open, such as a question to them.
    private func hasSidebar(_ section: String) -> Bool {
        (isLocal || listed.isEmpty || listed.contains(section)) && SectionSidebar.shows(section, in: sections)
    }

    func adopt(_ sections: [SectionInfo]) {
        // The cache drops its pages when the plugins of this Mac change. Those of another computer say nothing about it.
        if isLocal { launchCache?.plugins(Set(sections.map(\.plugin))) }
        let scoped = sections.filter { $0.scope == scope && (isLocal || $0.id != TerminalsSection.id) }
        let rail = SectionHosting.rail(scoped)
        let hosted = SectionHosting.hosted(scoped)
        let ids = Set(sections.map(\.id))
        if listed != ids { listed = ids }
        if self.sections != rail { self.sections = rail }
        if hostedSections != hosted { hostedSections = hosted }
        plugins = Set(scoped.map(\.plugin))
        cacheLayout()
    }

    private func refreshSections(_ generation: Int) async {
        guard generation == self.generation, let sections = try? await client.uiSections(workspace: wireID), generation == self.generation else { return }
        let before = Set(allSections.map(\.id))
        adopt(sections)
        guard isLocal else { return leaveHiddenSection() }
        let first = home
        guard connected, !first.isEmpty else { return }
        let gone = before.subtracting(allSections.map(\.id))
        if gone.contains(screens.front) {
            bring(first)
        } else if gone.contains(screens.tree) {
            screens.tree = first
        }
    }

    private func bring(_ section: String) {
        change(ScreenRules.pick(screens, plugin: section, hasTree: hasSidebar(section), treeHidden: narrow || isSidebarHidden(section)), focus: false, records: false)
    }

    /// The access of a person on another computer can change while its section is in front, and a question opens in a section that they do not see.
    public func leaveHiddenSection() {
        let first = home, sections = Set(allSections.map(\.id))
        guard !isLocal, connected, !first.isEmpty else { return }
        if let section = ScreenRules.leaves(screens, sections: sections, home: first) {
            bring(section)
            screens.back = nil
        }
        if !sections.contains(screens.tree) { screens.tree = first }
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

    public func slot(_ name: String) -> SlotView? { routed?.view(name) }

    public func hasSlot(_ name: String) -> Bool { routed?.hasView(name) == true }

    public func launchKind(_ name: String) -> PaneKind? {
        launchSettled || hasSlot(name) ? nil : launchRecord?.kinds[RoutedSlots.seat(name)]
    }

    public func surfaceSessionID(_ name: String) -> String? { routed?.facts(name).surface }

    public func textFieldID(_ name: String) -> String? { routed?.facts(name).field }

    public func hasComposer(_ name: String) -> Bool { routed?.facts(name).composer == true }

    public func firstTabs(_ name: String) -> SDUINode? { routed?.facts(name).tabs }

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

    public func attach(_ client: CoreClient) async {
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
        halt()
    }

    public var sidebarSlot: String? {
        guard let selectedSection, hasSidebar(selectedSection) else { return nil }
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
        guard let selectedSection, hasSidebar(selectedSection) else { return false }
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
        guard isLocal else { return .onlyHere("Terminals") }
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
        guard isLocal, case .success(let value) = await run(CommandInvocation(id: TerminalsSection.instancesCommand, args: .object([:]))),
              let list = TerminalInstances.list(value) else { return }
        adopt(list)
    }

    private func loadReviews() async {
        guard isLocal else { return }
        let asked = frontReviews.clock
        guard case .success(let value) = await run(CommandInvocation(id: FrontReviews.command, args: .object([:]))),
              let list = try? value.decode([FrontReview].self) else { return }
        frontReviews.load(list, asked: asked)
    }

    private func reviewPublished(_ payload: JSONValue) {
        guard payload["workspaceId"]?.stringValue == wireID, let review = try? payload.decode(FrontReview.self) else { return }
        frontReviews.hear(review)
    }

    public func sendsReview(_ terminal: String) -> Bool {
        self.terminal(terminal).map { !$0.exited && frontReviews.sendable(from: $0.session) != nil } ?? false
    }

    public func sendReview(_ terminal: String) {
        guard let session = self.terminal(terminal)?.session, let review = frontReviews.sendable(from: session) else { return }
        markUser()
        Task { [weak self] in
            let reply = await self?.run(CommandInvocation(id: FrontReviews.sendCommand, args: .object(["review": .string(review.id)])))
            if case .failure(let error) = reply { self?.onFailure?(error.commandText) }
        }
    }

    private func needsPublished(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == wireID, let section = payload["section"]?.stringValue else { return }
        let count = Int(payload["count"]?.numberValue ?? 0)
        sectionNeeds[section] = count > 0 ? count : nil
    }

    private func loadNeeds() async {
        if isLocal, let needs = try? await client.uiStateNeeds(workspaceID: wireID) { sectionNeeds = needs.filter { $0.value > 0 } }
    }

    private func terminalsPublished(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == wireID, let list = TerminalInstances.list(payload) else { return }
        adopt(list)
    }

    private func adopt(_ list: [TerminalInstance]) {
        guard terminals != list else { return }
        let old = terminals
        terminals = list
        chatHidden = ChatColumn.kept(chatHidden, from: old, to: list)
        routed?.screensChanged()
        if front == TerminalsSection.id { cacheLayout() }
    }

    private func loadActivities() async {
        guard isLocal, let lists = try? await client.activitiesList(workspaceID: wireID) else { return }
        for list in lists { adopt(list) }
    }

    private func activitiesPublished(_ payload: JSONValue) {
        guard let list = try? payload.decode(Activities.self), list.workspace == wireID else { return }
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

    private func leave(_ gone: Set<String>) {
        let next = gone.reduce(screens, ScreenRules.gone)
        guard next != screens else { return }
        let held = place
        screens = next
        leaveHiddenSection()
        if place != held { focusPlace() }
    }

    public var asideShown: Bool {
        guard front == AgentsSection.id, let activity, askDocShown || ActivityID.kind(of: activity) == .session else { return false }
        return !asidesHidden.contains(activity) && routed?.offers(AgentsSection.asideSlot) == true
    }

    public var askDocShown: Bool {
        activity.flatMap(ActivityID.askSession(of:)) != nil
    }

    public func hideAside() {
        guard asideShown, let activity else { return }
        asidesHidden = Array(([activity] + asidesHidden).prefix(Self.keptAsides))
        focus(.main)
    }

    public func revealAside() {
        if let activity { asidesHidden.removeAll { $0 == activity } }
    }

    public func toggleSidebar() {
        guard let selectedSection, hasSidebar(selectedSection) else { return }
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
        guard front != AgentsSection.id else { return nil }
        let slot = ChatColumn.slot(for: front)
        guard routed?.offers(slot) == true else { return nil }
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
        routed?.columnSession
    }

    private var shownTerminal: TerminalInstance? {
        front == TerminalsSection.id ? screens.terminalID.flatMap(terminal) : nil
    }

    /// The session that stands beside the terminal in front, also while the column has no room.
    private var sessionBeside: String? {
        chatSlot != nil && (chatShown || !isChatHidden(front)) ? columnSession : nil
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

    public func toggleChat() {
        guard chatShown else { return showChat() }
        if !leaveVisit() { hideChat() }
    }

    public func showChat() {
        guard chatSlot != nil else { return }
        leaveVisit()
        revealChat(front)
        chatHintShown = front == ChatHint.section && chatHint.show()
        focus(.column)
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

    private func chatKey(_ section: String) -> String {
        ChatColumn.key(section, shown: screens.shown[section])
    }

    private func isChatHidden(_ section: String) -> Bool {
        let key = chatKey(section)
        return chatHidden[key] ?? hiddenAtFirst(key)
    }

    private func hiddenAtFirst(_ key: String) -> Bool {
        ActivityID.terminalID(of: key).flatMap(terminal)?.isEditor != true
    }

    private func setChatHidden(_ section: String, _ hidden: Bool) {
        let key = chatKey(section)
        chatHidden[key] = hidden == hiddenAtFirst(key) ? nil : hidden
    }

    public func markUser() {
        userAt = ContinuousClock.now
    }

    public var userActed: Bool {
        userAt.map { ContinuousClock.now - $0 < Self.userWindow } ?? false
    }

    public func send(_ event: UIEvent) async -> Result<JSONValue, ClubmateError> {
        markUser()
        guard let routed else { return .failure(.notRunning) }
        guard event.slot == RoutedSlots.chat else {
            routed.send(event)
            return .success(.null)
        }
        if let own = routed.chat(event) { routed.send(own) }
        return .success(.null)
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
        await result { try await self.client.commandRun(id: invocation.id, workspaceID: self.wireID, args: invocation.args) }
    }

    public func fitReview(_ terminal: String, layout: String) async {
        let args: JSONValue = .object(["terminal": .string(terminal), "layout": .string(layout)])
        _ = await run(CommandInvocation(id: "\(EditorState.plugin).review-layout", args: args))
    }

    func names(_ kind: PaletteKind) async throws -> [PaletteThing] {
        try await client.paletteNames(kind, workspaceID: wireID)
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

    private func halt() {
        generation += 1
        listener?.cancel()
        listener = nil
        pluginWatch?.cancel()
        pluginWatch = nil
        online = false
    }

    @ObservationIgnored public var takeOverBrowser: (@MainActor (String) -> Bool)?
    @ObservationIgnored public var openPluginSettings: (@MainActor (String) -> Void)?
    @ObservationIgnored public var decideIn: (@MainActor (String) -> Void)?
    /// Opens the question of a thread in the panel over the window, and says which one is there.
    @ObservationIgnored public var openPassage: (@MainActor (_ thread: String) -> Void)?
    @ObservationIgnored public var passageShown: (@MainActor () -> String?)?
    @ObservationIgnored public var openMoved: (@MainActor (_ place: MovedPlace, _ restored: Bool) -> Void)?

    private func stays(_ address: String) -> Bool {
        address.hasPrefix(AgentsSection.id + ":") && [.needsYou, .running].contains(activities[address]?.state)
    }

    private func moved(_ address: String, row: String? = nil) -> Bool {
        if let thread = PassageEntry.thread(of: PageAddress.route(of: address)) {
            openPassage?(thread)
            return true
        }
        if ActivityID.plugin(of: address) == OldNeovim.id {
            showEditor(of: ActivityID.nvimRoot(of: address))
            return true
        }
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

    private func showEditor(of root: String?) {
        if let root, let terminal = TerminalInstances.target(root: root, editor: true, shown: screens.terminalID, in: terminals) {
            showTerminal(terminal.id)
        } else {
            pick(TerminalsSection.id)
        }
    }

    private func openRestoredEditor() {
        guard let restored = restoredEditor else { return }
        restoredEditor = nil
        guard screens == restored.screens, let terminal = TerminalInstances.target(root: restored.root, editor: true, in: terminals) else { return }
        change(ScreenRules.show(screens, activity: ActivityID.terminal(terminal.id)))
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

    /// Opens the worktree in the editor that the user chose. An editor in a terminal comes to the front, with `session` beside it.
    public func openEditor(_ root: String, beside session: String? = nil) {
        guard worksHere("Editors"), openingEditors.insert(root).inserted else { return }
        markUser()
        let from = activity
        Task { [weak self] in
            guard let self else { return }
            let reply = await run(CommandInvocation(id: EditorState.openWorktreeCommand, args: .object(["root": .string(root)])))
            openingEditors.remove(root)
            switch reply {
            case .failure(let error):
                onFailure?(error.commandText)
            case .success(let value):
                guard let id = value["terminal"]?.stringValue, !id.isEmpty else { return }
                let terminal = terminals.first { $0.id == id || $0.session == id }?.id ?? id
                guard activity == from || shown(terminal: terminal) else { return }
                showTerminal(terminal)
                guard let session else { return }
                setChatHidden(TerminalsSection.id, false)
                pickColumn(session, root: root, focus: false)
            }
        }
    }

    private func heal(_ generation: Int) async {
        let client = self.client
        guard generation == self.generation, client.isAlive else { return }
        epoch += 1
        let epoch = epoch
        halt()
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

    public func cacheLayout() {
        guard let launchCache, connected, !restoring else { return }
        let kinds = Dictionary(uniqueKeysWithValues: RoutedSlots.kept.compactMap { slot in
            (routed?.view(slot).map { PaneKind.of($0.tree) } ?? launchCache.record(workspaceID)?.kinds[slot]).map { (slot, $0) }
        })
        launchCache.update(workspaceID) { record in
            record.sections = sections.map { LaunchSection(id: $0.id, title: $0.title, icon: $0.icon, sidebar: $0.sidebar) }
            record.selected = selectedSection
            record.kinds = kinds
            record.hidden = nil
            record.hiddenSidebars = hiddenSidebars
            record.chatHidden = chatHidden
            if front == TerminalsSection.id { record.chatHidden[chatKey(front)] = isChatHidden(front) }
            record.sidebarWidth = sidebarWidth
            record.chatWidth = chatWidth
            record.factoryChatWidth = factoryChatWidth
            record.screens = screens
            record.dock = dock
        }
    }

    /// The place of the window as this Mac keeps it, once the sections are known. A core that comes back finds the window as it is.
    public func recall(_ state: ShellState?) {
        guard !recalled else { return }
        recalled = true
        memory = state
        restore()
    }

    private func restore() {
        guard recalled, online, !restored, !isAppScope else { return }
        restoring = true
        let saved = memory ?? ShellState(launchRecord)
        memory = saved
        dock = saved.dock ?? DockState(order: DockModel.plugins(order(sections)).map(\.id))
        restoreScreens(saved.screens ?? Screens(), first: home)
        if let requestedSection { select(requestedSection) }
        sidebarWidth = saved.sidebarWidth
        hiddenSidebars = saved.hiddenSidebars ?? [:]
        chatHidden = saved.chatHidden ?? [:]
        chatWidth = saved.chatWidth
        factoryChatWidth = saved.factoryChatWidth
        asideWidth = saved.asideWidth
        asidesHidden = saved.asidesHidden ?? []
        recents = RecentThings(saved.recents ?? [])
        recentCommands = saved.recentCommands ?? []
        restoring = false
        restored = true
        liftForms()
        remember()
        settled()
    }

    private func restoreScreens(_ saved: Screens, first: String) {
        let left = MovedPlaces.leavingNeovim(saved)
        let next = ScreenRules.moved(left.screens, home: first)
        screens = next.screens
        restoredAddress = next.address
        if !allSections.contains(where: { $0.id == screens.front }) { screens.front = first }
        if !sections.contains(where: { $0.id == screens.tree }) { screens.tree = hasSidebar(screens.front) ? screens.front : first }
        restoredEditor = left.root.map { ($0, screens) }
    }

    /// An older build kept the address of a form as the page of its section.
    public func liftForms() {
        guard restored, let routed else { return }
        let forms = screens.shown.values.filter(routed.isForm), front = screens.activity
        guard !forms.isEmpty else { return }
        screens = forms.reduce(screens, ScreenRules.gone)
        if let front, forms.contains(front) { routed.present(front) }
    }

    private func remember() {
        guard restored, !restoring else { return }
        let state = ShellState(
            screens: screens, dock: dock, recents: recents.items, recentCommands: recentCommands, sidebarWidth: sidebarWidth, hiddenSidebars: hiddenSidebars,
            chatHidden: chatHidden, chatWidth: chatWidth, factoryChatWidth: factoryChatWidth, asideWidth: asideWidth, asidesHidden: asidesHidden
        )
        guard state != memory else { return }
        memory = state
        routed?.remember(state)
    }

    public var activity: String? {
        if let shown = screens.activity { return shown }
        guard !["", TerminalsSection.id].contains(front) else { return nil }
        return routed?.first(of: front) ?? ActivityID.main(front)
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
        let hasTree = hasSidebar(plugin)
        change(ScreenRules.pick(screens, plugin: plugin, hasTree: hasTree, treeHidden: (narrow || isSidebarHidden(plugin)) && !(drawer && drawerOpen)), focus: moves, drawer: drawer)
    }

    /// A form lies over a page, so its address never becomes the page of a section: the page that is there stays.
    public func change(_ next: Screens, focus moves: Bool = true, drawer: Bool = false, records: Bool = true, jump: Bool = false) {
        if let form = next.activity, routed?.isForm(form) == true {
            if !drawer { drawerOpen = false }
            routed?.present(form)
            return
        }
        jumped = jump ? next.activity : nil
        if next == screens {
            if jump { routed?.screensChanged() }
        } else {
            let left = records ? activity : nil
            let before = screens, session = lastSession
            screens = next
            Interactions.mark("address")
            if records { record(left: left, came: activity) }
            Interactions.mark("screen")
            measure(from: before, session: session)
        }
        if !drawer { drawerOpen = false }
        if moves { focusPlace() }
    }

    /// True once for the page of a jump.
    public func takeJump(to activity: String) -> Bool {
        guard jumped == activity else { return false }
        jumped = nil
        return true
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
        (screens.shown[AgentsSection.id] ?? routed?.first(of: AgentsSection.id)).flatMap(ActivityID.sessionID(of:))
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
        guard ActivityID.kind(of: activity) != .terminal else { return nil }
        let plugin = ActivityID.plugin(of: activity)
        let local = ActivityID.local(of: activity)
        return local == ActivityID.mainLocal ? plugin + RoutedSlots.main : plugin + RoutedSlots.view + local
    }

    public func title(of activity: String) -> String {
        if let known = activities[activity]?.title, !known.isEmpty { return known }
        switch ActivityID.kind(of: activity) {
        case .session:
            let id = ActivityID.sessionID(of: activity) ?? ""
            if pendingSessions.contains(id) { return "New session" }
            return AgentsSection.title(of: id, sidebar: slot(AgentsSection.sidebarSlot)?.tree) ?? id
        case .terminal: return ActivityID.terminalID(of: activity).flatMap(terminal)?.title ?? "Terminal"
        case .page:
            let plugin = ActivityID.plugin(of: activity)
            return allSections.first { $0.id == plugin }?.title ?? plugin
        }
    }

    public func root(of activity: String) -> String? {
        if let id = ActivityID.terminalID(of: activity), let root = terminal(id)?.works { return root }
        if let root = activities[activity]?.root, !root.isEmpty { return root }
        guard let session = ActivityID.sessionID(of: activity) else { return nil }
        return AgentsSection.worktree(of: session, sidebar: slot(AgentsSection.sidebarSlot)?.tree, home: homeRoot())
    }

    public var newSessionRoot: String? {
        activity.flatMap(root(of:)) ?? (front == FactorySection.id ? homeRoot() : nil)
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

    public func showSession(_ session: String, jump: Bool = false) {
        change(ScreenRules.show(screens, activity: ActivityID.session(session)), jump: jump)
    }

    /// False for a workspace of another computer: its paths mean nothing on this Mac.
    private func worksHere(_ what: String) -> Bool {
        if !isLocal { onNote?(ClubmateError.onlyHere(what).message) }
        return isLocal
    }

    public func toggleCode() {
        guard worksHere("Editors") else { return }
        let root = front == AgentsSection.id ? activity.flatMap(root(of:)) : nil
        switch ScreenRules.code(screens, root: root, beside: sessionBeside, terminals: terminals) {
        case .failure(let note):
            onNote?(note.text)
        case .success(.agents):
            pick(AgentsSection.id)
        case .success(.session(let session)):
            showSession(session)
        case .success(.terminal(let terminal)):
            showTerminal(terminal.id)
        case .success(.editor(let root)):
            openEditor(root, beside: activity.flatMap(ActivityID.sessionID(of:)))
        }
    }

    public func showNeed(_ session: String, jump: Bool = false) {
        guard !showNeedBeside(session) else { return }
        showSession(session, jump: jump)
    }

    public func showNeedBeside(_ session: String) -> Bool {
        let activity = ActivityID.session(session)
        guard activities[activity]?.ask != true, chatSlot != nil,
              ScreenRules.needsBeside(shownTerminal, root: root(of: activity), chat: chatShown) else { return false }
        revealChat(TerminalsSection.id)
        change(ScreenRules.focus(screens, .column))
        pickColumn(session, focus: true)
        return true
    }

    /// `root` is the worktree of a terminal that is too new to have told its own.
    private func pickColumn(_ session: String, root: String? = nil, focus: Bool) {
        guard let activity else { return }
        routed?.beside(session, of: activity, root: root)
        if focus { self.focus(.column) }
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
        change(ScreenRules.show(screens, activity: open.activity), jump: true)
    }

    public func decide() {
        markUser()
        change(screens.decide(seen: activity))
    }

    public func leaveDecisions() {
        guard screens.deciding else { return }
        markUser()
        guard let held = screens.decided() else { return change(ScreenRules.gone(screens, AgentsSection.decidePage)) }
        change(held)
    }

    public func showNeedsRow(_ row: String) {
        guard let session = RowSplit.session(row) else { return showAgentsRow(row) }
        showNeed(session)
    }

    public func runShowing(_ invocation: CommandInvocation, from token: SpeedInput.Token? = nil) async -> ClubmateError? {
        markUser()
        if measured(from: token, jump: true, { navigateAgents(invocation) }) { return nil }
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
                if command == AgentsSection.needsCommand { showNeed(session, jump: true) } else { showSession(session, jump: true) }
            }
        } else if let card = reply["card"]?.stringValue, !card.isEmpty {
            measured(from: nil) { showCard(card) }
        } else if let plugin = reply["settings"]?.stringValue, !plugin.isEmpty {
            openPluginSettings?(plugin)
        } else if let page = reply["page"]?.stringValue, !page.isEmpty {
            measured(from: nil) { showPage(page, jump: true) }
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
            guard !created else {
                self.routed?.made(session)
                return
            }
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

    private func showPage(_ page: String, jump: Bool = false) {
        let activity = AgentsSection.id + ":page/" + page
        if moved(activity) { return }
        change(ScreenRules.show(screens, activity: activity), jump: jump)
    }

    public func show(_ activity: String, jump: Bool = false) {
        if moved(activity) { return }
        if ActivityID.kind(of: activity) == .terminal, !worksHere("Terminals") { return }
        let state = activities[activity]?.state
        change(ScreenRules.show(screens, activity: activity), jump: jump)
        if state == .notStarted || state == .exited { start(activity) }
    }

    private func start(_ activity: String) {
        let invocation: CommandInvocation
        if let id = ActivityID.terminalID(of: activity), activities[activity]?.state == .exited {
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
        let sidebar = hasSidebar(screens.tree)
        guard let target = ScreenRules.step(place, by: delta, sidebar: sidebar, column: columnSlot != nil, side: side) else { return }
        drawerOpen = false
        focus(target)
    }

    public func focusSidebar() {
        guard let section = selectedSection, hasSidebar(section) else { return }
        if sidebarDrawer { drawerOpen = true }
        screens.place = .sidebar
        focusPlace()
    }

    private func terminalClosed(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == wireID, let closed = payload["activity"]?.stringValue, let plugin = ScreenRules.closed(screens, activity: closed) else { return }
        pick(plugin)
    }

    private func successor(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == wireID, let old = payload["old"]?.stringValue, let new = payload["new"]?.stringValue else { return }
        succeed(old, by: new)
    }

    public func takeOffer(session: String, offer: String, browser: Bool = false) async -> String? {
        markUser()
        if browser, takeOverBrowser?(session) != true { return OfferTaken.browserBusyNote }
        let invocation = CommandInvocation(id: AgentsSection.offerTakeCommand, args: .object(["session": .string(session), "offer": .string(offer)]))
        switch await run(invocation) {
        case .failure(let error):
            return error.commandText
        case .success(let value):
            guard let taken = try? value.decode(OfferTaken.self) else { return nil }
            guard let move = taken.move else { return taken.note }
            switch move.kind {
            case .scratch:
                if let root = move.root { openEditor(root) }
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
        if ActivityID.plugin(of: address) == OldNeovim.id {
            if userActed { _ = moved(address) }
            return
        }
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
        if let activity = Self.activity(ofSlot: target.slot) { return ScreenRules.show(screens, activity: activity) }
        let hasTree = hasSidebar(target.section)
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
        let beside = columnSession.map(ActivityID.session)
        return ([activity, columnSlot == nil ? nil : beside].compactMap(\.self).map(Self.item) + bound).reduce(into: []) { if !$0.contains($1) { $0.append($1) } }
    }

    private static func item(of activity: String) -> String {
        switch ActivityID.kind(of: activity) {
        case .session: ShellItem.session(ActivityID.sessionID(of: activity) ?? "")
        case .terminal: activity
        case .page: ShellItem.page(ActivityID.plugin(of: activity))
        }
    }

    private var bound: [String] {
        guard asideShown, let activity else { return [] }
        if let owner = ActivityID.askSession(of: activity) { return ["ask:\(owner)"] }
        return ActivityID.sessionID(of: activity).map { ["aside:\($0)"] } ?? []
    }
}
