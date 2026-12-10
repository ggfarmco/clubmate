import CoreGraphics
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
    public static let activitiesTopic = "activities"
    public private(set) var sectionNeeds: [String: Int] = [:]
    public var selectedSection: String? {
        get { pickedPlugin.isEmpty ? nil : pickedPlugin }
        set {
            guard let newValue, newValue != pickedPlugin else { return }
            guard pickedPlugin.isEmpty || sections.isEmpty || SectionSidebar.shows(newValue, in: sections) else {
                change(ContainerRules.click(container, activity: ActivityID.main(newValue), kind: .page), focus: false)
                return
            }
            pickedPlugin = newValue
        }
    }
    public var mainSection: String? {
        container.active.keysPart?.activity.map(ActivityID.plugin(of:))
    }
    public private(set) var pickedPlugin = "" {
        didSet {
            guard pickedPlugin != oldValue else { return }
            drawerOpen = false
            sendScreen()
            guard !restoring else { return }
            updateState("section", .string(pickedPlugin))
            refocus(pickedPlugin)
            cacheLayout()
        }
    }
    public private(set) var pendingSessions: Set<String> = []
    @ObservationIgnored public var onNote: ((String) -> Void)?
    @ObservationIgnored public var onEnd: ((PartID) -> Void)?
    public var container = Container() {
        didSet {
            guard container != oldValue else { return }
            if case .part(let id) = place, container.active.root?.contains(id) != true { place = .part(container.active.keys ?? "") }
            sendScreen()
            guard !restoring else { return }
            saveContainer()
            cacheLayout()
        }
    }
    public var place: Place = .sidebar {
        didSet {
            guard place != oldValue else { return }
            sendScreen()
        }
    }
    public var dock = DockState() {
        didSet {
            guard !restoring, dock != oldValue else { return }
            updateState(ShellKeys.dock, (try? JSONValue.encoding(dock)) ?? .null)
        }
    }
    public private(set) var activities: [String: Activity] = [:]
    public private(set) var terminals: [TerminalInstance] = []
    public var terminalList: String?
    @ObservationIgnored public var partArea: CGSize = .zero
    @ObservationIgnored public private(set) var restoredNvims: Set<String> = []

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
    public var sidebarHidden = false {
        didSet {
            guard !restoring, sidebarHidden != oldValue else { return }
            updateState("sidebarHidden", .bool(sidebarHidden))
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
            if !narrow { drawerOpen = false }
            if case .part = place { focusKeysPart() }
            sendScreen()
        }
    }
    public private(set) var drawerOpen = false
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
    static let userWindow = Duration.seconds(2)
    static let wantedWindow = Duration.seconds(3)
    @ObservationIgnored private let order: @MainActor ([SectionInfo]) -> [SectionInfo]
    @ObservationIgnored private let launchCache: LaunchCache?
    @ObservationIgnored private let chatHint: ChatHint
    @ObservationIgnored let homeRoot: @MainActor () -> String?
    @ObservationIgnored private var sentScreen: ShellScreenReport?
    @ObservationIgnored private var screenSending: Task<Void, Never>?
    @ObservationIgnored private var pendingTerminal: (args: JSONValue, part: PartID?)?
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
            guard let events = try? await client.busEvents(pattern: [Topic.pluginChanged, AgentsSection.successorTopic, TerminalsSection.instancesTopic, Self.needsTopic, Self.activitiesTopic, NvimInstances.closedTopic].joined(separator: ",")) else { return }
            for await event in events {
                switch event.topic {
                case AgentsSection.successorTopic: self?.successor(event.payload)
                case TerminalsSection.instancesTopic: self?.terminalsPublished(event.payload)
                case Self.needsTopic: self?.needsPublished(event.payload)
                case Self.activitiesTopic: self?.activitiesPublished(event.payload)
                case NvimInstances.closedTopic: self?.nvimClosed(event.payload)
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
            await self?.loadTerminals()
            if let pending { _ = await self?.newTerminal(pending.args, in: pending.part) }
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
        guard sidebarDrawer ? drawerOpen : !sidebarHidden else { return nil }
        return "\(selectedSection).sidebar"
    }

    public var sidebarDrawer: Bool {
        narrow || (selectedSection != nil && sidebarHidden)
    }

    public func closeDrawer() {
        guard drawerOpen else { return }
        drawerOpen = false
        guard place == .sidebar else { return }
        focusKeysPart()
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
        guard case .part = place else { return nil }
        return container.active.keysPart?.activity.flatMap(ActivityID.terminalID(of:))
    }

    public func shown(terminal id: String) -> Bool {
        ContainerRules.holds(container, ActivityID.terminal(id))
    }

    public func showTerminal(_ id: String, in part: PartID? = nil) {
        let activity = ActivityID.terminal(terminals.first { $0.session == id }?.id ?? id)
        if let part {
            change(ContainerRules.fill(container, activity: activity, in: part))
        } else {
            change(ContainerRules.click(container, activity: activity, kind: .terminal))
        }
    }

    public func revealTerminal(session: String) -> Bool {
        guard let terminal = terminals.first(where: { $0.session == session || $0.id == session }) else { return false }
        showTerminal(terminal.id)
        return true
    }

    public func newTerminal(_ args: JSONValue, in part: PartID? = nil) async -> ClubmateError? {
        if part == nil, case .failure(let note) = ContainerRules.target(container, kind: .terminal) {
            onNote?(note.text)
            return nil
        }
        guard connected else {
            pendingTerminal = (args, part)
            return nil
        }
        switch await run(CommandInvocation(id: TerminalsSection.newCommand, args: args)) {
        case .success(let result):
            if let id = result["id"]?.stringValue { showTerminal(id, in: part) }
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
        var next = activities
        for id in gone { next[id] = nil }
        for activity in list.list { next[activity.id] = activity }
        if next != activities { activities = next }
        var emptied = container
        for id in gone { emptied = ContainerRules.activityGone(emptied, id).0 }
        if emptied != container { container = emptied }
    }

    public var asideShown: Bool {
        guard let keys = container.active.keysPart?.activity, ActivityID.kind(of: keys) == .session else { return false }
        return AgentsSection.showsAside(slot(AgentsSection.asideSlot)?.tree)
    }

    public func hideAside() {
        guard let event = AgentsSection.hideAside(slot(AgentsSection.asideSlot)?.tree, workspace: workspaceID) else { return }
        Task { [weak self] in _ = await self?.send(event) }
        focusKeysPart()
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

    public func chatSlot(of activity: String?) -> String? {
        guard let activity, ActivityID.kind(of: activity) == .page else { return nil }
        let plugin = ActivityID.plugin(of: activity)
        guard plugin != CodeSection.id, hasSlot(ChatColumn.slot(for: plugin)) else { return nil }
        return ChatColumn.slot(for: plugin)
    }

    public func chatShown(for activity: String?) -> Bool {
        guard let slot = chatSlot(of: activity), let section = ChatColumn.section(ofSlot: slot) else { return false }
        return !isChatHidden(section)
    }

    public var togglesChat: Bool {
        chatSlot(of: container.active.keysPart?.activity) != nil
    }

    public func hideChat() {
        guard let slot = chatSlot(of: container.active.keysPart?.activity), let section = ChatColumn.section(ofSlot: slot) else { return }
        chatHintShown = false
        setChatHidden(section, true)
    }

    @discardableResult
    public func toggleChat() -> Task<Void, Never>? {
        guard let slot = chatSlot(of: container.active.keysPart?.activity), let section = ChatColumn.section(ofSlot: slot) else { return nil }
        guard isChatHidden(section) else {
            hideChat()
            return nil
        }
        setChatHidden(section, false)
        chatHintShown = section == ChatHint.section && chatHint.show()
        let event = UIEvent(workspaceId: workspaceID, slot: slot, nodeId: "panel", action: "open", value: .object(["focus": .bool(true)]))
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
        setChatHidden(section, false)
    }

    private func isChatHidden(_ section: String) -> Bool {
        chatHidden[section] ?? true
    }

    private func setChatHidden(_ section: String, _ hidden: Bool) {
        chatHidden[section] = hidden ? nil : false
    }

    public func markUser() {
        userAt = ContinuousClock.now
    }

    private var userActed: Bool {
        userAt.map { ContinuousClock.now - $0 < Self.userWindow } ?? false
    }

    public func send(_ event: UIEvent) async -> Result<JSONValue, ClubmateError> {
        markUser()
        return await result { try await self.client.uiEvent(event) }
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

    func focus(slot: String, node: String? = nil, field: Bool = false) {
        focusSerial += 1
        focusRequest = FocusRequest(slot: slot, serial: focusSerial, field: field, node: node)
    }

    public func requestFocus(section: String, slot: String) {
        let slot = select(section, slot: slot)
        focus(slot: slot)
    }

    public func showRow(_ row: String, in section: String) {
        let slot = "\(section).sidebar"
        func holds(_ items: [SDUITreeItem]) -> Bool { items.contains { $0.id == row || holds($0.shownChildren) } }
        let shown = holds(self.slot(slot)?.tree.firstNode(type: "tree")?.treeItems() ?? [])
        selectedSection = section
        revealSidebar(section)
        focus(slot: slot, node: shown ? row : nil)
    }

    public func rememberFocus(_ slot: String) {
        if let focused = Place(slot: slot, in: container) ?? viewPlace(of: slot) {
            wantedSlot = nil
            focus(place: focused)
        }
        guard let section = SectionHosting.section(ofSlot: slot, in: sections.map(\.id)) else { return }
        focusedSlots[section] = slot
    }

    private func viewPlace(of slot: String) -> Place? {
        let base = slot.hasSuffix(".field") ? String(slot.dropLast(".field".count)) : slot
        let layout = container.active
        let holders = layout.parts.filter { part in part.activity.flatMap(viewSlot(of:)).map { base == $0 || base.hasPrefix($0 + "/") } ?? false }
        guard !holders.isEmpty else {
            let plugin = ChatColumn.section(ofSlot: base) ?? (base.hasSuffix(".main") ? String(base.dropLast(".main".count)) : nil)
            guard let plugin, plugin != AgentsSection.id else { return nil }
            let shows = layout.parts.filter { $0.activity.map(ActivityID.plugin(of:)) == plugin }
            return (shows.first { $0.id == layout.keys } ?? shows.first).map { .part($0.id) }
        }
        return .part((holders.first { $0.id == layout.keys } ?? holders[0]).id)
    }

    private func refocus(_ section: String) {
        guard let slot = focusedSlots[section], slot.hasPrefix("\(section).sidebar"), !sidebarHidden else { return }
        focus(slot: slot)
    }

    private func focus(_ params: UIFocusNotification) {
        guard params.subscription == subscription else { return }
        if params.section == CodeSection.id, let root = params.root, !root.isEmpty { return openNvim(root, slot: params.slot) }
        if params.section == TerminalsSection.id {
            if params.slot == TerminalsSection.listSlot {
                terminalList = params.root
                return
            }
            if let node = params.node, !node.isEmpty { return showTerminal(node) }
        }
        focus(section: params.section, slot: params.slot, field: params.field ?? false, node: params.section == TerminalsSection.id ? nil : params.node, fresh: params.fresh ?? false)
    }

    public func openNvim(_ root: String, slot: String = "") {
        change(ContainerRules.openNvim(container, root: root))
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

    private func replace(with views: [SlotView]) {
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
        Interactions.mark("slot " + name)
        Interactions.changed()
        if name == AgentsSection.asideSlot || name == AgentsSection.mainSlot { sendScreen() }
        guard connected, let launchCache, PaneKind.caches(name) else { return }
        let kind = PaneKind.of(view.tree)
        if launchCache.record(workspaceID)?.kinds[name] != kind { launchCache.update(workspaceID) { $0.kinds[name] = kind } }
    }

    func cacheLayout() {
        guard let launchCache, connected, !restoring else { return }
        let kinds = Dictionary(uniqueKeysWithValues: cells.compactMap { name, cell in
            cell.view.flatMap { PaneKind.caches(name) ? (name, PaneKind.of($0.tree)) : nil }
        })
        launchCache.update(workspaceID) { record in
            record.sections = sections.map { LaunchSection(id: $0.id, title: $0.title, icon: $0.icon, sidebar: $0.sidebar) }
            record.selected = selectedSection
            record.kinds = kinds
            record.hidden = sidebarHidden
            record.chatHidden = chatHidden
            record.sidebarWidth = sidebarWidth
            record.chatWidth = chatWidth
            record.container = container
            record.dock = dock
        }
    }

    private func restore(from state: JSONValue?) {
        let saved = state?.objectValue ?? [:]
        restoring = true
        let ordered = order(sections)
        selectedSection = (ordered.first(where: \.opensFirst) ?? ordered.first)?.id
        if let section = requestedSection ?? saved["section"]?.stringValue { select(section) }
        dock = (try? saved[ShellKeys.dock]?.decode(DockState.self)) ?? DockState(order: DockModel.plugins(ordered).map(\.id))
        restoreContainer(from: saved)
        restoredNvims = Set(container.layouts.flatMap(\.parts).compactMap { $0.activity.flatMap(ActivityID.nvimRoot(of:)) })
        sidebarWidth = saved["sidebarWidth"]?.numberValue
        sidebarHidden = Self.hidden(saved["sidebarHidden"], picked: pickedPlugin)
        chatHidden = saved["chatHidden"]?.objectValue?.compactMapValues(\.boolValue) ?? [:]
        chatWidth = saved["chatWidth"]?.numberValue
        asideWidth = saved["asideWidth"]?.numberValue
        restoring = false
        if let selectedSection, saved["section"]?.stringValue != selectedSection { updateState("section", .string(selectedSection)) }
    }

    static func hidden(_ saved: JSONValue?, picked: String) -> Bool {
        if let flag = saved?.boolValue { return flag }
        return saved?.objectValue?[picked]?.boolValue ?? false
    }

    public func startedRestored(_ root: String) -> Bool {
        restoredNvims.remove(root) != nil
    }

    @discardableResult
    public func change(_ result: (Container, ContainerNote?), focus moves: Bool = true) -> ContainerNote? {
        if let note = result.1 { onNote?(note.text) }
        let next = result.0
        let changed = next != container
        container = next
        if changed { Interactions.mark("container") }
        guard moves, let keys = container.active.keys else { return result.1 }
        drawerOpen = false
        if changed || place != .part(keys) {
            place = .part(keys)
            focusKeysPart()
        }
        return result.1
    }

    public func focusKeysPart() {
        guard let part = container.active.keysPart else { return }
        place = .part(part.id)
        focus(slot: focusSlot(of: part))
    }

    public func focusSlot(of part: Part) -> String {
        guard let activity = part.activity else { return "part.\(part.id)" }
        return viewSlot(of: activity) ?? "part.\(part.id)/\(activity)"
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
        container.active.keysPart?.activity.flatMap(root(of:)) ?? homeRoot()
    }

    public func pickRow(_ row: String, in plugin: String, activity: String? = nil) {
        let target = activity ?? (plugin == AgentsSection.id && AgentsSection.isSession(row) ? ActivityID.session(row) : ActivityID.main(plugin))
        let kind = activity.map { activities[$0]?.kind ?? ActivityID.kind(of: $0) } ?? ActivityID.kind(of: target)
        let moves = narrow && !row.hasPrefix(SidebarDrawer.groupPrefix)
        change(ContainerRules.click(container, activity: target, kind: kind), focus: moves)
    }

    public func runShowing(_ invocation: CommandInvocation) async -> ClubmateError? {
        markUser()
        return await runShowingReply(invocation)
    }

    private func runShowingReply(_ invocation: CommandInvocation) async -> ClubmateError? {
        switch await run(invocation) {
        case .failure(let error):
            return error
        case .success(let reply):
            if let session = reply["session"]?.stringValue, !session.isEmpty {
                change(ContainerRules.click(container, activity: ActivityID.session(session), kind: .session))
            } else if let page = reply["page"]?.stringValue, !page.isEmpty {
                change(ContainerRules.click(container, activity: AgentsSection.id + ":page/" + page, kind: .page))
            }
            return nil
        }
    }

    @discardableResult
    public func closeTab(_ index: Int) -> ContainerNote? {
        let left = ContainerRules.leftSessions(container, closing: index)
        let note = change(ContainerRules.closeTab(container, index: index))
        for session in left {
            Task { _ = await run(CommandInvocation(id: AgentsSection.discardCommand, args: .object(["session": .string(session)]))) }
        }
        return note
    }

    public func runNew(_ invocation: CommandInvocation) async -> ClubmateError? {
        if let note = ContainerRules.showNew(container, activity: ActivityID.session(AgentSessionID.make())).1 {
            onNote?(note.text)
            return nil
        }
        let opening = openNewSession()
        var args = invocation.args.objectValue ?? [:]
        args["session"] = .string(opening.session)
        switch await run(CommandInvocation(id: invocation.id, args: .object(args))) {
        case .failure(let error):
            opening.done(false)
            return error
        case .success(let reply):
            if let session = reply["session"]?.stringValue, !session.isEmpty, session != opening.session {
                container = ContainerRules.successor(container, old: opening.session, new: session).0
            }
            opening.done(true)
            return nil
        }
    }

    public func openNewSession() -> OpeningSession {
        let session = AgentSessionID.make()
        let activity = ActivityID.session(session)
        let before = container
        pendingSessions.insert(session)
        change(ContainerRules.showNew(container, activity: activity))
        let opened = container
        return OpeningSession(session: session) { [weak self] created in
            guard let self else { return }
            self.pendingSessions.remove(session)
            guard !created else { return }
            if self.container == opened {
                self.change((before, nil))
            } else {
                self.container = ContainerRules.activityGone(self.container, activity).0
            }
        }
    }

    public func showAgentsRow(_ row: String) {
        let id = row.hasPrefix(RowSplit.mirrorPrefix) ? String(row.dropFirst(RowSplit.mirrorPrefix.count)) : row
        if AgentsSection.isSession(id) {
            change(ContainerRules.click(container, activity: ActivityID.session(id), kind: .session))
        } else if ["run:", "graph:", "gate:"].contains(where: id.hasPrefix) {
            change(ContainerRules.click(container, activity: AgentsSection.id + ":page/" + id, kind: .page))
        }
    }

    public func runs(_ activity: String) -> Bool {
        if let id = ActivityID.terminalID(of: activity) { return terminal(id).map { !$0.exited } ?? false }
        guard let state = activities[activity]?.state else { return false }
        return state != .exited && state != .notStarted
    }

    @discardableResult
    public func closePart() -> ContainerNote? {
        change(ContainerRules.closePart(container, running: runs))
    }

    public var held: [String] {
        ContainerRules.desk(container)
    }

    public func worktreeNames() -> [String: String] {
        var names: [String: String] = [:]
        for root in activities.values.compactMap(\.root) where !root.isEmpty { names[root] = worktreeName(root) }
        return names
    }

    public func suggestion() async -> ActivitySuggestion {
        let context = ContainerRules.suggestContext(container)
        let root = context.keys.flatMap(root(of:)) ?? ""
        let fallback = ActivitySuggestion(suggested: [], recent: container.recent)
        guard connected else { return fallback }
        return (try? await client.activitiesSuggest(workspaceID: workspaceID, root: root, activities: context.activities, recent: container.recent)) ?? fallback
    }

    public func pickerItems() -> [PickerItem] {
        ActivityPicker.items(Array(activities.values), held: Set(held), worktrees: worktreeNames())
    }

    @discardableResult
    public func show(_ activity: String, in part: PartID? = nil) -> ContainerNote? {
        let state = activities[activity]?.state
        let note = change(part.map { ContainerRules.fill(container, activity: activity, in: $0) } ?? ContainerRules.click(container, activity: activity, kind: ActivityID.kind(of: activity)))
        if note == nil, state == .notStarted || state == .exited { start(activity) }
        return note
    }

    public private(set) var dragging: String?
    public private(set) var dropTarget: PartID?
    public private(set) var dropText: String?
    public private(set) var blinking: PartID?
    @ObservationIgnored private var blinkSerial = 0

    public func beginDrag(_ activity: String) {
        dragging = activity
    }

    public func endDrag() {
        dragging = nil
        hover(nil)
    }

    public func hover(_ part: PartID?, activity: String? = nil) {
        guard let part, let activity, container.active.holder(of: activity) == nil, let held = container.active.root?.part(part) else {
            if dropTarget != nil { dropTarget = nil }
            if dropText != nil { dropText = nil }
            return
        }
        dropTarget = part
        dropText = held.activity.map { "Drop to replace \(title(of: $0))" } ?? "Drop to show here"
    }

    @discardableResult
    public func drop(_ activity: String, on part: PartID) -> ContainerNote? {
        hover(nil)
        switch ContainerRules.drop(container, activity: activity, on: part) {
        case .failure(let note):
            if case .alreadyInTab(let holder) = note { blink(holder) }
            return note
        case .success:
            return show(activity, in: part)
        }
    }

    public private(set) var movingPart: PartID?
    public private(set) var moveTarget: PartMove?

    public func beginMove(_ part: PartID) {
        movingPart = part
    }

    public func endMove() {
        movingPart = nil
        hoverMove(nil)
    }

    public func hoverMove(_ target: PartMove?, of part: PartID? = nil) {
        let result = target.flatMap { target in part.map { ContainerRules.movePart(container, $0, to: target) } }
        guard let target, let result, result.1 == nil, result.0 != container else {
            if moveTarget != nil { moveTarget = nil }
            return
        }
        if moveTarget != target { moveTarget = target }
    }

    @discardableResult
    public func move(_ part: PartID, to target: PartMove) -> ContainerNote? {
        hoverMove(nil)
        return change(ContainerRules.movePart(container, part, to: target))
    }

    private func blink(_ part: PartID) {
        blinkSerial += 1
        let serial = blinkSerial
        blinking = part
        Task { [weak self] in
            try? await Task.sleep(for: .seconds(1.5))
            guard let self, self.blinkSerial == serial else { return }
            self.blinking = nil
        }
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
        if picked == selectedSection, sidebarDrawer, drawerOpen { return closeDrawer() }
        selectedSection = picked
        focusSidebar()
    }

    public func walk(_ direction: Direction) {
        if narrow {
            let ids = container.active.parts.map(\.id)
            if place == .sidebar {
                guard direction == .right || direction == .down else { return }
                return focusKeysPart()
            }
            if direction == .left, container.active.keys == ids.first { return focusSidebar() }
            change(ContainerRules.narrowStep(container, by: direction == .left || direction == .up ? -1 : 1))
            return focusKeysPart()
        }
        let frames = container.active.frames(in: CGRect(origin: .zero, size: partArea))
        let (next, target) = ContainerRules.walk(container, direction, frames: frames, from: place)
        container = next
        if target == .sidebar {
            guard selectedSection.map({ SectionSidebar.shows($0, in: sections) }) == true else { return focusKeysPart() }
            return focusSidebar()
        }
        focusKeysPart()
    }

    public func focusSidebar() {
        guard let section = selectedSection, SectionSidebar.shows(section, in: sections) else { return }
        place = .sidebar
        if sidebarDrawer { drawerOpen = true }
        focus(slot: "\(section).sidebar")
    }

    private func nvimClosed(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == workspaceID, let activity = payload["activity"]?.stringValue, !activity.isEmpty else { return }
        let next = ContainerRules.ended(container, activity).0
        guard next != container else { return }
        _ = change((next, nil), focus: place != .sidebar)
    }

    private func successor(_ payload: JSONValue) {
        guard payload["workspace"]?.stringValue == workspaceID, let old = payload["old"]?.stringValue, let new = payload["new"]?.stringValue else { return }
        let next = ContainerRules.successor(container, old: old, new: new).0
        if next != container { container = next }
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
            }
            return nil
        }
    }

    private func focus(section: String, slot: String, field: Bool = false, node: String? = nil, fresh: Bool = false) {
        if slot.hasSuffix(".sidebar") || slot.hasPrefix("\(section).sidebar") {
            let slot = select(section, slot: slot)
            place = .sidebar
            return focus(slot: slot, node: node, field: field)
        }
        let slot = slot.isEmpty ? "\(section).main" : slot
        if let section = ChatColumn.section(ofSlot: slot) { revealChat(section) }
        let request = FocusRequest(slot: slot, serial: 0, field: field, node: node)
        if viewPlace(of: slot) == nil, Place(slot: slot, in: container) == nil, userActed, let activity = Self.activity(ofSlot: slot) {
            change(fresh ? ContainerRules.showNew(container, activity: activity) : ContainerRules.click(container, activity: activity, kind: ActivityID.kind(of: activity)), focus: false)
        }
        guard let place = viewPlace(of: slot) ?? Place(slot: slot, in: container) else {
            wantedSlot = request
            wantedAt = ContinuousClock.now
            return
        }
        claim(request, at: place)
    }

    private func claim(_ request: FocusRequest, at place: Place) {
        wantedSlot = nil
        if case .part(let id) = place { change(ContainerRules.focus(container, part: id), focus: false) }
        self.place = place
        if narrow || place != .sidebar { drawerOpen = false }
        var slot = request.slot
        if case .part(let id) = place, slot.hasSuffix(".main"), let part = container.active.root?.part(id), let shown = part.activity.flatMap(viewSlot(of:)), shown != slot {
            slot = shown
        }
        focus(slot: slot, node: request.node, field: request.field)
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
        guard let wanted = wantedSlot, let place = viewPlace(of: wanted.slot) ?? Place(slot: wanted.slot, in: container) else { return }
        claim(wanted, at: place)
    }

    public var onScreen: [String] {
        screenReport.onScreen
    }

    var screenReport: ShellScreenReport {
        var report = ShellScreenReport(workspaceId: workspaceID, container: container, place: place, picked: pickedPlugin, bound: bound, rootOf: { [weak self] in self?.root(of: $0) })
        if let keys = report.viewsKeys, let session = ActivityID.sessionID(of: keys) {
            report.typing = drafts.typing(session: session)
        }
        return report
    }

    private var bound: [String] {
        guard asideShown, let session = container.active.keysPart?.activity.flatMap(ActivityID.sessionID(of:)) else { return [] }
        if GuideTour.isTour(slot(AgentsSection.asideSlot)?.tree) { return ["tour:\(session)"] }
        if slot(AgentsSection.mainSlot)?.tree.hasAskDocument == true { return ["ask:\(session)"] }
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
    public var views: [String] = []
    public var viewsBehind: [String] = []
    public var viewsKeys: String?

    public init(workspaceId: String) {
        self.workspaceId = workspaceId
    }

    private enum CodingKeys: String, CodingKey {
        case workspaceId
        case onScreen
        case behind
        case keys
        case split
        case scratchRoot
        case scratchSession
        case typing
        case views
        case viewsBehind
        case viewsKeys
    }

    public func encode(to encoder: any Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(workspaceId, forKey: .workspaceId)
        try container.encode(onScreen, forKey: .onScreen)
        try container.encode(behind, forKey: .behind)
        try container.encodeIfPresent(keys, forKey: .keys)
        try container.encodeIfPresent(split, forKey: .split)
        try container.encodeIfPresent(scratchRoot, forKey: .scratchRoot)
        try container.encodeIfPresent(scratchSession, forKey: .scratchSession)
        try container.encode(typing, forKey: .typing)
        if !views.isEmpty { try container.encode(views, forKey: .views) }
        if !viewsBehind.isEmpty { try container.encode(viewsBehind, forKey: .viewsBehind) }
        if let viewsKeys { try container.encode(viewsKeys, forKey: .viewsKeys) }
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
        let state = TranscriptSignposts.signposter.beginInterval("slot.decode")
        defer { TranscriptSignposts.signposter.endInterval("slot.decode", state) }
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
    let fresh: Bool?
}

private struct UINotification: Decodable, Sendable {
    let subscription: String
    let view: SlotUpdate?
}
