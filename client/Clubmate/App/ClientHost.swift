import AppKit
import Foundation
import Observation

import ClubmateClient
import ClubmateKit

let clientLog = AppLogger("client")

@MainActor
@Observable
final class ClientHost {
    let connection: Connection

    @ObservationIgnored var inbox: ((WorkspaceScreens, Outbox) -> Void)?
    @ObservationIgnored var showInbox: ((String) -> Void)?
    @ObservationIgnored var onNav: ((ScreenRef, String?) -> Void)?
    @ObservationIgnored var showFolders: ((String) -> Void)?
    @ObservationIgnored var banner: ((String) -> EventBanner?)?
    @ObservationIgnored var store: ((String) -> WindowShell?)?

    private var computer: String?
    private(set) var outbox: Outbox?
    private(set) var line: ClientLine?
    @ObservationIgnored private var routes = ClientRoutes()
    @ObservationIgnored private let storage: Storage?
    @ObservationIgnored private let known: URL
    @ObservationIgnored private let attempts: URL
    @ObservationIgnored private var spaces: [String: WorkspaceScreens] = [:]
    @ObservationIgnored private var started = false

    init(paths: ClubmatePaths) {
        let folder = paths.state.appending(path: "client")
        known = folder.appending(path: "computer")
        attempts = folder.appending(path: "attempts.json")
        storage = Self.storage(in: folder)
        computer = try? String(contentsOf: known, encoding: .utf8)
        connection = Connection(
            socket: paths.coreSocket.path(percentEncoded: false),
            computer: ChannelWords.thisMac,
            app: ClientApp(build: Bundle.main.clubmateVersion, caps: ["nav"]),
            log: (try? JSONDecoder().decode(ConnectionLog.self, from: Data(contentsOf: attempts))) ?? ConnectionLog()
        )
    }

    private static func storage(in folder: URL) -> Storage? {
        do {
            return try Storage(folder: folder, fold: ScreenFold.fold)
        } catch {
            clientLog.error("cannot open the kept screens: \(error)")
            return try? Storage(folder: FileManager.default.temporaryDirectory.appending(path: "clubmate-client-\(UUID().uuidString)"), isLasting: false, fold: ScreenFold.fold)
        }
    }

    func start() {
        guard let storage, !started else { return }
        started = true
        connection.observe { [weak self] in self?.changed($0) }
        if TestMode.current { TestHarness.shared.register("core.cut") { [connection] in $0 ? connection.stop() : connection.start() } }
        Task {
            if let computer { routes = await ClientRoutes.load(computer, from: storage) }
            do {
                outbox = try await Outbox.open(storage)
            } catch {
                clientLog.error("cannot read the queue: \(error)")
                AppAlert.inform(OutboxWords.notKeptTitle, detail: OutboxWords.notKept)
            }
            if let hold = TestMode.startHold.flatMap(Double.init) { try? await Task.sleep(for: .seconds(hold)) }
            subscribeInbox()
            connection.start()
        }
        Task { [connection, attempts] in
            for await log in Observations({ connection.log }).dropFirst() {
                do {
                    try JSONEncoder().encode(log).write(to: attempts, options: .atomic)
                } catch {
                    clientLog.error("cannot keep the connection attempts: \(error)")
                }
            }
        }
        if storage.setAside != nil || !storage.isLasting {
            Task {
                try? await Task.sleep(for: .seconds(1))
                if let file = storage.setAside { AppAlert.warning(OutboxWords.setAside(file)) } else { AppAlert.inform(OutboxWords.notKeptTitle, detail: OutboxWords.notKept) }
            }
        }
    }

    var online: Bool { connection.status.state == .online }

    func queue(_ workspace: String) -> [QueuedAction] {
        guard let computer, let outbox else { return [] }
        return outbox.entries(in: WorkspaceRef(computer: computer, workspace: workspace)).sorted { $0.at < $1.at }
    }

    func hurry() {
        if connection.signedIn == nil { connection.retry() }
    }

    func retry() {
        connection.retry()
        if let computer { outbox?.retry(computer) }
    }

    func flush() {
        guard let storage else { return }
        let done = DispatchSemaphore(value: 0)
        Task.detached {
            try? await storage.flush()
            done.signal()
        }
        _ = done.wait(timeout: .now() + 1)
    }

    func restart(plugin: String, banner: EventBanner?) {
        Task {
            do {
                _ = try await connection.call("plugin.restart", .object(["id": .string(plugin)]))
            } catch {
                banner?.show(ScreenRefusal(error, action: "Restart").text(nil, on: connection.status))
            }
        }
    }

    func screens(_ workspace: String) -> WorkspaceScreens? {
        guard let computer, let outbox, let storage else { return nil }
        if let space = spaces[workspace] { return space }
        let space = WorkspaceScreens(ref: WorkspaceRef(computer: computer, workspace: workspace), storage: storage, queue: outbox, store: { [weak self] in self?.store?(workspace) }, status: { [connection] in connection.status }) { [weak self] in self?.banner?(workspace) }
        space.showInbox = { [weak self] in self?.showInbox?(workspace) }
        space.showFolders = { [weak self] in self?.showFolders?(workspace) }
        space.learn(routes)
        spaces[workspace] = space
        if let line { space.client.connect(line) }
        Task { space.attach() }
        return space
    }

    private func changed(_ change: Connection.Change) {
        switch change {
        case .joined(let channel, let signedIn): join(TestMode.current ? SlowChannel(inner: channel) : channel, signedIn)
        case .left:
            line?.end()
            line = nil
            if let computer { outbox?.disconnect(computer) }
        case .revoked, .unsure: break
        }
    }

    private func subscribeInbox() {
        if let outbox, let space = screens("") { inbox?(space, outbox) }
    }

    private func join(_ channel: any CoreChannel, _ signedIn: ClientSignedIn) {
        let id = signedIn.computer.id
        if computer != id {
            for space in spaces.values { space.client.disconnect() }
            spaces = [:]
            do {
                try id.write(to: known, atomically: true, encoding: .utf8)
            } catch {
                clientLog.error("cannot keep the computer id: \(error)")
            }
            computer = id
        }
        let line = ClientLine(channel: channel, signedIn: signedIn)
        line.onNav = { [weak self] in self?.onNav?($0, $1) }
        subscribeInbox()
        self.line = line
        for space in spaces.values { space.client.connect(line) }
        outbox?.connect(id, Outbox.Line(channel: channel, local: true))
        Task { await learn(line) }
    }

    private func learn(_ line: ClientLine) async {
        guard let storage else { return }
        do {
            routes = try await ClientRoutes.ask(line, storage: storage)
        } catch {
            return clientLog.error("cannot read the pages of the plugins: \(error)")
        }
        for space in spaces.values { space.learn(routes) }
    }
}

struct SlowChannel: CoreChannel {
    @MainActor static var delay = Duration.zero

    let inner: any CoreChannel

    var notifications: AsyncStream<ChannelNotification> { inner.notifications }

    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        let delay = await Self.delay
        if delay > .zero { try await Task.sleep(for: delay) }
        return try await inner.call(method, params)
    }

    func close() async {
        await inner.close()
    }
}

enum ChannelWords {
    static let thisMac = Host.current().localizedName ?? "this Mac"
}

enum ScreenRoute {
    static let cronList = "cron.list"
    static let cronJob = "cron.job"
    static let cronRun = "cron.run"
    static let processes = "processes.list"
    static let process = "processes.process"
    static let docs = "docs.recent"
    static let doc = "docs.doc"
    static let trigger = "triggers.trigger"
    static let newSession = "agents.new"
    static let folders = AgentsSection.foldersSlot
    static let review = "editors.review"
    static let id = "id"
    static let filter = "filter"

    /// The graphs and the gates of Agents are pages of Settings with a list of their own.
    static func section(_ route: String) -> String {
        let head = route.lastIndex(of: ".").map { String(route[..<$0]) } ?? route
        return WorkspacePage(section: head) == nil ? String(route.prefix { $0 != "." }) : head
    }
}

enum ScreenSlot {
    static let cronList = "cron.sidebar"
    static let cronJob = "cron.main"
    static let processes = "processes.main"
    static let process = "processes.strip"
    static let doc = "docs.popup"
    static let newSession = "agents.new"
    static let folders = AgentsSection.foldersSlot
    static let sheet = "screen.sheet"
    static let settingsSheet = "settings.sheet"
}

@MainActor
@Observable
final class WorkspaceScreens {
    let ref: WorkspaceRef
    let place: ClubmateClient.Place
    private(set) var docOpens = 0
    private(set) var reviewOwner: String?
    /// The object that each list of Settings opened last.
    private(set) var last: [WorkspacePage: String] = [:]
    private(set) var routes = ClientRoutes()
    @ObservationIgnored var isOpen = true {
        didSet { if isOpen != oldValue { shown() } }
    }

    /// Only a workspace that a window shows keeps the screens of its section open: a connection holds 32 of them.
    @ObservationIgnored var isFront = true {
        didSet { if isFront != oldValue { shown() } }
    }

    @ObservationIgnored weak var navigator: SettingsNavigator?
    @ObservationIgnored private(set) var client: ClientWorkspace!
    @ObservationIgnored private(set) var seats: [String: ScreenSeat] = [:]
    @ObservationIgnored var showInbox: () -> Void = {}
    @ObservationIgnored var showFolders: () -> Void = {}
    @ObservationIgnored var pairDevice: (() -> Void)?
    @ObservationIgnored private var prefetch: Prefetch!
    @ObservationIgnored private var pages: Set<WorkspacePage> = []
    @ObservationIgnored private var plugins: Set<String> = []
    @ObservationIgnored private var showsFolders = false
    @ObservationIgnored private var object: WorkspacePage?
    /// The sheet that the Folders page of Settings opened: it stays in that window.
    @ObservationIgnored var foldersSheet: ScreenRef?
    @ObservationIgnored private var waiting: [(ClubmateClient.Place) -> Void] = []
    @ObservationIgnored private let banner: () -> EventBanner?
    @ObservationIgnored let store: () -> WindowShell?
    @ObservationIgnored private var editing = 0
    /// The search of the Backlog list that last gave its task.
    @ObservationIgnored var searched: String?
    @ObservationIgnored let status: () -> LinkStatus

    init(ref: WorkspaceRef, storage: Storage, queue: Outbox, store: @escaping () -> WindowShell?, status: @escaping () -> LinkStatus, banner: @escaping () -> EventBanner?) {
        self.ref = ref
        self.banner = banner
        self.store = store
        self.status = status
        place = ClubmateClient.Place(window: "main", storage: storage)
        client = ClientWorkspace(ref: ref, env: ScreenEnv(idiom: "desktop", width: "regular", input: "pointer"), caps: ClientWorkspace.caps(nodes: SDUINodeView.types), storage: storage, queue: queue) { [weak self] in self?.follow($0, $1) }
        prefetch = Prefetch(client, storage: storage)
        Task {
            do {
                try await place.show(ref)
            } catch {
                clientLog.error("cannot read the place of \(ref.workspace): \(error)")
            }
            let waiting = waiting
            self.waiting = []
            for change in waiting { change(place) }
            attach()
            sync()
        }
    }

    func learn(_ routes: ClientRoutes) {
        guard routes != self.routes else { return prefetched() }
        self.routes = routes
        store()?.liftForms()
        sync()
        prefetched()
    }

    private func shown() {
        sync()
        prefetched()
    }

    /// The forms that must open with no link are kept ahead for the workspace that a window shows.
    private func prefetched() {
        guard !ref.workspace.isEmpty else { return }
        if isOpen, isFront { prefetch.start(routes.offlineIndexes) } else { prefetch.stop() }
    }

    func seat(_ slot: String) -> ScreenSeat {
        let name = RoutedSlots.seat(slot)
        if let seat = seats[name] { return seat }
        let seat = ScreenSeat(slot: name, client: client)
        seats[name] = seat
        return seat
    }

    /// A screen inside the page of a slot holds a seat for as long as the page draws it.
    func embed(_ ref: ScreenRef, at slot: String) {
        seat(slot).show(ref)
    }

    func close(_ slot: String, holding ref: ScreenRef) {
        if seats[slot]?.ref == ref { seats.removeValue(forKey: slot)?.show(nil) }
    }

    func isSheet(_ route: String) -> Bool { routes.isSheet(route) }

    func steps(_ section: String) -> [ScreenRef] {
        place.current?.stacks[section]?.map(\.ref) ?? []
    }

    var doc: ScreenRef? {
        steps("docs").last.flatMap { $0.route == ScreenRoute.doc ? $0 : nil }
    }

    var hasPlace: Bool { place.current != nil }

    var processesSession: String? {
        steps("processes").first?.params["session"]
    }

    func screen(_ route: String, _ params: [String: String] = [:]) -> ScreenRef {
        ScreenRef(workspace: ref, route: route, params: params)
    }

    func edit(_ change: @escaping (ClubmateClient.Place) -> Void) {
        guard place.current != nil else { return waiting.append(change) }
        editing += 1
        change(place)
        editing -= 1
        sync()
    }

    func sync() {
        guard editing == 0 else { return }
        guard isOpen else { return seats.values.forEach { $0.show(nil) } }
        var wanted: [String: ScreenRef] = [:]
        if isFront { wanted[ScreenSlot.doc] = doc }
        for section in SectionRoute.settings where pages.contains(section.settings) {
            let steps = steps(section.id)
            wanted[section.sidebar] = steps.first(where: { $0.route == section.list }) ?? screen(section.list)
            if object == section.settings { wanted[section.main] = steps.last { $0.route != section.list && !isSheet($0.route) } }
        }
        if pages.contains(.processes) {
            let steps = steps("processes")
            wanted[ScreenSlot.processes] = steps.first ?? screen(ScreenRoute.processes)
            if object == .processes { wanted[ScreenSlot.process] = steps.dropFirst().last }
        }
        if showsFolders { wanted[ScreenSlot.folders] = screen("agents.list") }
        for plugin in plugins {
            let slot = SettingsPage.slot(plugin: plugin)
            wanted[slot] = steps(plugin).first(where: { $0.route == slot }) ?? screen(slot)
        }
        wanted[CodeSection.reviewSlot] = sheet(over: CodeSection.reviewSlot)
        wanted[ScreenSlot.settingsSheet] = (pages.map(\.section) + plugins).lazy.compactMap { self.sheet(over: $0) }.first ?? (foldersSheet == sheet(over: AgentsSection.id) ? foldersSheet : nil)
        editing += 1
        if isFront { wanted.merge(sectionRefs()) { $1 } }
        editing -= 1
        for slot in wanted.keys { _ = seat(slot) }
        for (slot, seat) in seats where !slot.hasPrefix(ScreenNodeView.prefix) { seat.show(wanted[slot]) }
    }

    func sheet(over section: String) -> ScreenRef? {
        let stack = steps(section)
        // A plugin can present a second instance of its settings route, as Limits does.
        if plugins.contains(section) { return stack.dropFirst().last }
        return stack.last.flatMap { isSheet($0.route) ? $0 : nil }
    }

    /// The pages of plugins that the Settings window shows.
    func settings(of plugins: Set<String>) {
        guard plugins != self.plugins else { return }
        self.plugins = plugins
        sync()
    }

    func settings(_ pages: Set<WorkspacePage>, _ level: WorkspaceSettingsLevel?, wanted: String?) {
        self.pages = pages
        showsFolders = level == .folders
        object = if case .object(let page)? = level { page } else { nil }
        guard place.current != nil else {
            waiting.append { [weak self] _ in self?.settings(pages, level, wanted: wanted) }
            return sync()
        }
        if case .list(let page)? = level, page != .processes, steps(page.section).count > 1, sheet(over: page.section) == nil { return edit { $0.pop(in: page.section, to: 1) } }
        guard let object, let section = SectionRoute.settings(object) else { return sync() }
        let shown = steps(section.id).dropFirst().first
        if let wanted, section.takesRow, shown?.params[section.param] != wanted { return push(screen(section.page, [section.param: wanted])) }
        sync()
        if let shown, wanted != nil { enter(shown, section) }
        if shown == nil, wanted == nil { navigator?.enter(.list(object)) }
    }

    func openDoc(_ ref: ScreenRef) {
        let home = screen(ScreenRoute.docs)
        docOpens += 1
        edit {
            $0.pop(in: "docs", to: 1)
            if $0.current?.stacks["docs"]?.isEmpty ?? true { $0.push(home, in: "docs") }
            $0.push(ref, in: "docs")
        }
    }

    func closeDoc() {
        edit { $0.pop(in: "docs", to: 1) }
    }

    /// Store the full destination even when Settings has yet to load the plugin list.
    func openSettings(_ ref: ScreenRef, plugin: String) {
        let root = SettingsPage.slot(plugin: plugin)
        edit { place in
            place.pop(in: plugin, to: 1)
            if ref.route == root {
                place.replace(ref, in: plugin)
            } else {
                if self.steps(plugin).isEmpty { place.push(self.screen(root), in: plugin) }
                place.push(ref, in: plugin)
            }
        }
    }

    func openReview(_ ref: ScreenRef, in workspace: String) {
        reviewOwner = workspace
        edit { place in
            place.pop(in: CodeSection.reviewSlot, to: 1)
            place.replace(self.screen(SettingsPage.slot(plugin: "editors")), in: CodeSection.reviewSlot)
            place.push(ref, in: CodeSection.reviewSlot)
        }
    }

    func push(_ ref: ScreenRef, from slot: String? = nil) {
        let section = ScreenRoute.section(ref.route)
        if ref.route == ScreenRoute.folders, ref.params["root"] == nil { return showFolders() }
        // Settings and the sidebar can share the same agents.list subscription.
        let fromFolders = slot == ScreenSlot.folders || (showsFolders && ref.route == ScreenRoute.folders)
        if fromFolders, isSheet(ref.route), ref.route != ScreenRoute.newSession {
            foldersSheet = ref
            return edit { $0.push(ref, in: section) }
        }
        switch ref.route {
        case ScreenRoute.processes:
            let process = steps(section).dropFirst().last
            edit {
                $0.pop(in: section, to: 1)
                $0.replace(ref, in: section)
                if let process { $0.push(process, in: section) }
            }
        case ScreenRoute.process:
            let home = steps(section).first ?? screen(ScreenRoute.processes)
            edit {
                $0.pop(in: section, to: 1)
                $0.replace(home, in: section)
                $0.push(ref, in: section)
            }
        case NotificationHub.route: showInbox()
        case ScreenRoute.doc where slot == ScreenSlot.doc: edit { $0.push(ref, in: section) }
        case ScreenRoute.doc: openDoc(ref)
        case "agents.graphs.page" where slot == SectionRoute.of(AgentsSection.id)?.main:
            if let agents = SectionRoute.of(AgentsSection.id) {
                open(ref, in: agents, from: slot)
                if let run = ref.params["run"], let store = store() {
                    store.focus(slot: store.mainFocus, node: run + "/graph")
                }
            }
        case _ where SectionRoute.settings(section) != nil: push(ref, in: SectionRoute.settings(section)!, from: slot)
        case _ where plugins.contains(section):
            let home = screen(SettingsPage.slot(plugin: section))
            edit { place in
                if self.steps(section).isEmpty { place.push(home, in: section) }
                place.push(ref, in: section)
            }
        case _ where SectionRoute.of(section) != nil: open(ref, in: SectionRoute.of(section)!, from: slot)
        default: clientLog.notice("no Mac page draws \(ref.route)")
        }
    }

    /// A command with the id of a sheet only opens that sheet. The Mac does it without the core, so a form also opens with no line.
    func openForm(_ command: String, _ params: [String: String] = [:]) -> Bool {
        guard command != ScreenRoute.folders || params["root"] != nil, isSheet(command) else { return false }
        push(screen(command, params))
        return true
    }

    private func push(_ ref: ScreenRef, in section: SectionRoute, from slot: String?) {
        let home = steps(section.id).first(where: { $0.route == section.list }) ?? screen(section.list)
        if ref.route == section.list {
            edit {
                $0.pop(in: section.id, to: 1)
                $0.replace(ref, in: section.id)
            }
            if section.settings == .hooks, navigator?.wanted != nil { navigator?.found(nil) }
            return
        }
        let steps = steps(section.id).filter { !isSheet($0.route) }
        let isPage = ref.route == section.page, isSheet = isSheet(ref.route)
        let page = isPage ? ref : isSheet ? steps.dropFirst().first : steps.dropFirst().first { $0.params[section.param] == ref.params[section.param] } ?? routes.page(under: ref)
        edit { place in
            place.pop(in: section.id, to: 1)
            place.replace(home, in: section.id)
            if let page { place.push(page, in: section.id) }
            if !isPage { place.push(ref, in: section.id) }
        }
        if isSheet {
            if navigator?.wanted != nil { navigator?.found(nil) }
        } else if let page {
            enter(page, section, from: slot)
        }
    }

    private func enter(_ ref: ScreenRef, _ section: SectionRoute, from slot: String? = nil) {
        let row = ref.params[section.param] ?? ref.params.sorted { $0.key < $1.key }.first?.value
        last[section.settings] = row
        guard let navigator, navigator.workspace == self.ref.workspace, navigator.page == .workspace else { return }
        if navigator.level == .object(.gates), slot == SectionRoute.settings(.gates)?.main, section.settings == .graphs {
            return navigator.openGateGraph(row: row)
        }
        guard navigator.level.page == section.settings else { return }
        navigator.enter(.object(section.settings), row: row)
    }

    /// A page closes itself, or it is gone: the page under it comes back.
    func leave(_ ref: ScreenRef) {
        leaveColumn(ref)
        guard let section = place.current?.stacks.first(where: { $0.value.last?.ref == ref })?.key else { return }
        if let route = SectionRoute.of(section) { return leave(ref, in: route) }
        edit { $0.pop(in: section) }
        if let page = SectionRoute.settings(section)?.settings, steps(section).count == 1, navigator?.workspace == self.ref.workspace, navigator?.level == .object(page) { navigator?.enter(.list(page)) }
    }

    func dismissForm(_ ref: ScreenRef) {
        client.discard(ref)
        // A seat can reuse its last form while the same route reloads.
        // Explicit dismissal must also drop that form's in-memory edits.
        for seat in seats.values where seat.ref == ref { seat.discardForm() }
        leave(ref)
    }

    func back() -> Bool {
        guard object == .cron, let run = steps("cron").last, run.route == ScreenRoute.cronRun else { return false }
        leave(run)
        return true
    }

    func send(_ event: UIEvent, from slot: String) {
        store()?.markUser()
        guard !takes(event, from: slot), let model = seat(slot).drawn else { return }
        let page = seat(slot)
        if model.ref.route == "agents.list" {
            if event.nodeId == "search" {
                let query = event.value["query"]?.stringValue ?? event.value.stringValue ?? ""
                page.search = AgentSearch()
                page.search.query = query
                if !query.isEmpty { model.send(node: "search", action: "submit", value: AgentSearch.request(query)) }
                return
            }
            if event.nodeId == "searchResults", event.action == "select", let id = event.value.stringValue {
                page.search = AgentSearch()
                store()?.showSession(id)
                return
            }
        }
        if ImpactSelection.routes.contains(model.ref.route), let tree = model.tree, let node = tree.node(event.nodeId) {
            if page.impact?.matches(tree) != true { page.impact = ImpactSelection(tree) }
            guard let selection = page.impact else { return }
            if node.type == "button" {
                let value = selection.submission(tree, closeOnly: node.string("action") == "archiveClose")
                model.send(node: event.nodeId, action: "tap", value: value)
            } else {
                page.impact?.change(node, to: event.value, in: tree)
            }
            return
        }
        if event.nodeId == "openQueue", event.action == "highlightSession", model.ref.route == "agents.open" {
            seat(AgentsSection.sidebarSlot).picked = event.value.stringValue
            return
        }
        if event.nodeId == "openQueue", event.action == "openSession", let id = event.value.stringValue {
            store()?.showSession(id)
            return
        }
        func enter() {
            model.enter(node: event.nodeId, action: event.action, value: event.value == .null ? nil : event.value)
        }
        // Both the pinned header and the separate page bar send Back here.
        if event.action == "back", model.tree?.firstHeader?.headerBack?.id == event.nodeId,
           let ask = AskPages.shared.page(workspace: event.workspaceId, slot: event.slot) {
            Task {
                guard await ask.prepareBack(), page.drawn === model else { return }
                enter()
            }
        } else {
            enter()
        }
    }

    private func follow(_ model: ScreenModel, _ effect: ScreenEffect) {
        let slot = seats.first { $0.value.holds(model) }?.key
        switch effect {
        case .push(let to, _) where to.route == "agents.session" && to.params["row"] != nil:
            // A jump is consumed once. Keep the existing chat subscription and its draft.
            var target = to
            if let row = target.params.removeValue(forKey: "row"), let session = target.params["session"] {
                TranscriptJump.shared.expect(session, row: row)
            }
            push(target, from: slot)
        case .push(let to, _), .present(let to, _): push(to, from: slot)
        case .replace(let to, _) where to.route == ScreenRoute.doc && doc == model.ref: edit { $0.replace(to, in: "docs") }
        case .replace(let to, _) where slot == CodeSection.reviewSlot || plugins.contains(ScreenRoute.section(to.route)):
            let key = slot == CodeSection.reviewSlot ? CodeSection.reviewSlot : ScreenRoute.section(to.route)
            guard steps(key).last.map({ $0 == model.ref }) ?? (slot == model.ref.route) else { return }
            edit { $0.replace(to, in: key) }
        case .replace(let to, _): push(to, from: slot)
        case .pop: leave(model.ref)
        case .dismiss: dismissForm(model.ref)
        case .copy(let text), .share(let text): Clipboard.copy(text)
        case .openURL(let text): URL(string: text).map { _ = NSWorkspace.shared.open($0) }
        case .focus(let node):
            guard let slot else { break }
            if let section = SectionRoute.of(ScreenRoute.section(slot)), let store = store() {
                store.focus(slot: slot == section.main ? store.mainFocus : slot, node: node)
            } else {
                navigator?.router.request(slot, node: node)
            }
        case .confirm(let question):
            Task { if await Confirmation.ask(question.text, action: question.action) { question.yes() } }
        case .refused(let press, let refusal) where press.action == ScreenPress.appear:
            clientLog.notice("\(model.ref.route) opened: \(refusal.text(nil, on: status()))")
        case .refused(let press, let refusal):
            let shown = seats.values.first { $0.drawn === model }?.banner ?? banner()
            shown?.show(refusal.text(model.tree?.node(press.node)?.string("label"), on: status()))
        case .acted(let press, let answer):
            if press.node == "search", model.ref.route == "agents.list", let slot {
                let page = seat(slot)
                if page.drawn === model, page.search.query == press.value?["query"]?.stringValue {
                    page.search.results = answer.current?.arrayValue ?? []
                }
                return
            }
            if press.action == "openDoc", answer.nav == nil, doc == model.ref { closeDoc() }
            if press.action == "attachSelection", let selection = answer.current {
                guard let editor = store()?.drafts.model(for: press.node) else { return }
                model.attach(selection, to: editor, node: press.node)
                return
            }
            if let reply = answer.current { store()?.follow(reply) }
        case .native(let call) where model.ref.route == SettingsPage.slot(plugin: ThisMacIdentity.plugin) && call.kind == SDUIClientAction.pairDevice:
            pairDevice?()
        case .native, .scrollTo, .inlineRefused: break
        }
    }
}

@MainActor
@Observable
final class ScreenSeat {
    private static let typed = [ScreenRoute.processes: [ScreenRoute.filter], "backlog.list": ["search", "tag"], "wiki.list": ["search"], "wiki.page": ["find"]]

    let slot: String
    // A cached page stays visible until its replacement is ready. Keep its
    // draft identity too, including when a second pick interrupts the first.
    private var currentDrafts = ComposerDrafts()
    private var previousDrafts: ComposerDrafts?
    var drafts: ComposerDrafts { drawn === last ? previousDrafts ?? currentDrafts : currentDrafts }
    var picked: String?
    private(set) var limits: [String: Int] = [:]
    @ObservationIgnored weak var banner: EventBanner?

    var search = AgentSearch()
    var impact: ImpactSelection?
    private var model: ScreenModel?
    private var last: ScreenModel?
    private let pictures = ScreenPictures()
    @ObservationIgnored private var resting: ScreenModel?
    @ObservationIgnored private var isBorrowed = false
    @ObservationIgnored private var serial: Int64 = 0
    @ObservationIgnored private var ready: (key: Dressed, tree: SDUINode)?
    @ObservationIgnored private var known: (model: ObjectIdentifier, revision: Int64, facts: SlotFacts, column: ScreenRef?)?
    @ObservationIgnored private var watching = false
    @ObservationIgnored private let client: ClientWorkspace

    private struct Dressed: Equatable {
        let model: ObjectIdentifier
        let revision: Int64
        let filtering: String?
        let pictures: Int
        let search: AgentSearch
        let list: ListDressing
    }

    init(slot: String, client: ClientWorkspace) {
        self.slot = slot
        self.client = client
    }

    var drawn: ScreenModel? {
        guard let model, model.tree == nil, (model.status == .loading && model.refusal == nil) || filtering != nil else { return model }
        return last ?? model
    }

    var ref: ScreenRef? { model?.ref }

    var refusal: String? { model?.refusal }

    var filterWord: String { model?.ref.route == ScreenRoute.processes ? "Filter" : "Search" }

    var unfiltered: ScreenRef? {
        filtering != nil && model?.status == .missing ? model?.ref : nil
    }

    private var filtering: String? {
        guard let model, model.tree == nil, let last, last.tree != nil, let param = Self.typed[model.ref.route]?.first, Self.bare(last.ref) == Self.bare(model.ref) else { return nil }
        return model.ref.params[param] ?? ""
    }

    static func bare(_ ref: ScreenRef) -> ScreenRef {
        guard let typed = typed[ref.route] else { return ref }
        return ScreenRef(workspace: ref.workspace, route: ref.route, params: ref.params.filter { !typed.contains($0.key) })
    }

    var isGone: Bool { model?.status == .gone }

    func holds(_ model: ScreenModel) -> Bool {
        self.model === model || last === model
    }

    func discardForm() {
        show(nil)
        resting = nil
        currentDrafts = ComposerDrafts()
    }

    func show(_ ref: ScreenRef?) {
        guard ref != model?.ref else { return }
        impact = nil
        search = AgentSearch()
        let old = [model, isBorrowed ? nil : last].compactMap(\.self)
        let drawn = drawn.flatMap { $0.tree == nil ? nil : $0 }
        var kept = drawn.flatMap { $0.ref.route == ref?.route ? $0 : nil }
        isBorrowed = isBorrowed && kept != nil && kept === last
        if kept == nil, let ref, let resting, Self.bare(resting.ref) == Self.bare(ref) { (kept, isBorrowed) = (resting, true) }
        previousDrafts = kept == nil ? nil : drafts
        if ref.map(Self.bare) != (kept?.ref).map(Self.bare) {
            currentDrafts = ComposerDrafts()
            limits = [:]
        } else if let previousDrafts {
            currentDrafts = previousDrafts
        }
        if ref == nil, let drawn { resting = drawn }
        model = ref.map(client.open)
        last = kept ?? ref.flatMap { Self.bare($0) == $0 ? nil : client.open(Self.bare($0)) }
        serial += 1
        for model in old where model !== kept { client.close(model.ref) }
        settle()
    }

    private func settle() {
        guard let last, !watching else { return }
        watching = true
        let isSettled = withObservationTracking({ model == nil || model?.tree != nil }, onChange: { [weak self] in
            Task { @MainActor in
                self?.watching = false
                self?.settle()
            }
        })
        guard isSettled else { return }
        self.last = nil
        previousDrafts = nil
        serial += 1
        if !isBorrowed { client.close(last.ref) }
        isBorrowed = false
    }

    var facts: SlotFacts { read?.facts ?? SlotFacts() }

    /// The screen that the page wants in the column beside it.
    var column: ScreenRef? { read?.column }

    private var read: (model: ObjectIdentifier, revision: Int64, facts: SlotFacts, column: ScreenRef?)? {
        guard let drawn, let tree = drawn.tree else { return nil }
        if let known, known.model == ObjectIdentifier(drawn), known.revision == drawn.revision { return known }
        let read = (ObjectIdentifier(drawn), drawn.revision, SlotFacts(tree), tree.embedded(in: drawn.ref.workspace) { SectionRoute.columns.contains($0.route) })
        known = read
        return read
    }

    func more(_ group: String) {
        limits[group, default: ListDressing.page] += ListDressing.page
    }

    func fold(_ group: String) {
        if limits[group] != nil { limits[group] = nil }
    }

    func view(_ workspace: String, as slot: String) -> SlotView? {
        guard let drawn, let tree = drawn.tree else { return nil }
        return SlotView(workspaceId: workspace, slot: slot, owner: "", rev: serial << 32 | drawn.revision, tree: dressed(tree))
    }

    func dressed(_ tree: SDUINode) -> SDUINode {
        guard let drawn else { return tree }
        if ImpactSelection.routes.contains(drawn.ref.route) {
            return (impact?.matches(tree) == true ? impact : ImpactSelection(tree))?.draw(tree) ?? tree
        }
        let key = Dressed(model: ObjectIdentifier(drawn), revision: drawn.revision, filtering: filtering, pictures: pictures.count, search: search, list: ListDressing(picked: picked, shown: limits))
        if let ready, ready.key == key { return ready.tree }
        var dressed = tree
        if let filtering {
            dressed = tree.replacingFirst("textField") { field in
                var field = field
                field.props["value"] = .string(filtering)
                return field
            }
        }
        dressed = SectionRoute.lists.contains(slot) ? key.list.dress(dressed) : pictures.fill(dressed)
        if !search.query.isEmpty {
            dressed = dressed.replacingFirst("textField") { field in
                var field = field
                field.props["value"] = .string(search.query)
                return field
            }
            if let result = search.resultsTree() {
                dressed.children = dressed.children.map { $0.id == "sessions" ? result : $0 }
            }
        }
        ready = (key, dressed)
        return dressed
    }

    func loadPictures() async {
        guard let model else { return }
        await pictures.load(for: model, from: client, warn: clientLog.warning)
    }
}
