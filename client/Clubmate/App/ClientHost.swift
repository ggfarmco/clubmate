import AppKit
import Foundation
import Observation

import ClubmateClient
import ClubmateKit

let clientLog = AppLogger("client")

/// The drafts, the kept screens and the queue of all computers. There is one queue, so an action goes out once.
@MainActor
@Observable
final class HostShelf {
    let storage: Storage?
    private(set) var outbox: Outbox?
    /// What the user typed for this Mac under an id that it had before. It can be read and copied only.
    private(set) var recovered: [RecoveryEntry] = []
    @ObservationIgnored private var opening: Task<Void, Never>?

    init(folder: URL) {
        do {
            storage = try Storage(folder: folder, fold: ScreenFold.fold)
        } catch {
            clientLog.error("cannot open the kept screens: \(error)")
            storage = try? Storage(folder: FileManager.default.temporaryDirectory.appending(path: "clubmate-client-\(UUID().uuidString)"), isLasting: false, fold: ScreenFold.fold)
        }
    }

    func open() async {
        guard let storage else { return }
        let task = opening ?? Task {
            do {
                outbox = try await Outbox.open(storage)
            } catch {
                clientLog.error("cannot read the queue: \(error)")
                AppAlert.inform(OutboxWords.notKeptTitle, detail: OutboxWords.notKept)
            }
            await recover()
        }
        opening = task
        await task.value
    }

    func recover() async {
        guard let storage, let outbox else { return }
        do {
            recovered = try await outbox.recovery(for: storage.localHistory().references)
        } catch {
            clientLog.error("cannot read the text of the previous connections: \(error)")
        }
    }

    func warn() {
        guard let storage, storage.setAside != nil || !storage.isLasting else { return }
        Task {
            try? await Task.sleep(for: .seconds(1))
            if let file = storage.setAside { AppAlert.warning(OutboxWords.setAside(file)) } else { AppAlert.inform(OutboxWords.notKeptTitle, detail: OutboxWords.notKept) }
        }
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
}

/// Keeps what the user types into a field while its page is replaced.
@MainActor
private final class SwitchKeys {
    private static let patience: Duration = .seconds(5)
    private static let poll: Duration = .milliseconds(20)

    private let window: NSWindow
    private let place: FocusedField
    private var text = ""
    private var monitor: Any?

    /// Nil when no text has the keys.
    init?() {
        guard let window = NSApp.keyWindow else { return nil }
        let place = FocusedField(in: window)
        guard place.kind == .text, let view = place.text else { return nil }
        if view.hasMarkedText() { view.unmarkText() }
        self.window = window
        self.place = place
        monitor = LocalEvents.monitor(.keyDown) { [weak self] in self?.takes($0) ?? false }
    }

    private func takes(_ event: NSEvent) -> Bool {
        guard event.window === window, event.modifierFlags.intersection([.command, .control]).isEmpty else { return false }
        switch event.keyCode {
        case 36, 76: text += "\n"
        case 51: _ = text.popLast()
        default: text += String(String.UnicodeScalarView((event.characters ?? "").unicodeScalars.filter { $0.value >= 0x20 && !(0xF700...0xF8FF).contains($0.value) && $0.value != 0x7F }))
        }
        return true
    }

    private func stop() {
        monitor.map(NSEvent.removeMonitor)
        monitor = nil
    }

    /// The field is still there.
    func giveBack() {
        stop()
        put(in: place, at: NSRange(location: NSNotFound, length: 0))
    }

    /// Waits for the field of the new page. The answer is the text that found none.
    func giveNext() async -> String? {
        let clock = ContinuousClock(), end = clock.now + Self.patience
        while clock.now < end {
            try? await Task.sleep(for: Self.poll)
            let now = FocusedField(in: window)
            // A field that no page draws, such as the quick field, is the same one.
            let isNext = !now.isSame(as: place) || clock.now > end - Self.patience + .seconds(1)
            guard now.kind == .text, isNext, now.owner?.window === window else { continue }
            stop()
            put(in: now, at: NSRange(location: (now.text?.string as NSString?)?.length ?? 0, length: 0))
            return nil
        }
        stop()
        return text.isEmpty ? nil : text
    }

    private func put(in field: FocusedField, at range: NSRange) {
        guard !text.isEmpty else { return }
        field.text?.insertText(text, replacementRange: range)
    }
}

/// The line to one computer with its screens. A host of another computer never starts or stops a core and reads no local socket.
@MainActor
@Observable
final class ClientHost {
    let connection: Connection
    /// The id of the pairing. Nil for this Mac.
    let remote: String?

    /// The limits of its accounts, for the owner of the computer only.
    @ObservationIgnored private(set) lazy var usage = SubscriptionUsageModel { [weak self] in await self?.run?($0) ?? .failure(.notRunning) }
    @ObservationIgnored var run: SubscriptionUsageModel.Run?
    @ObservationIgnored var inbox: ((WorkspaceScreens, Outbox) -> Void)?
    @ObservationIgnored var showInbox: ((String) -> Void)?
    @ObservationIgnored var onNav: ((ScreenRef, String?) -> Void)?
    @ObservationIgnored var showFolders: ((String) -> Void)?
    @ObservationIgnored var banner: ((String) -> EventBanner?)?
    @ObservationIgnored var store: ((String) -> WindowShell?)?
    /// Text that found no field after this Mac changed its id.
    @ObservationIgnored var stray: ((String) -> Void)?
    @ObservationIgnored var isFront: ((String) -> Bool)?
    /// Another computer: its list of workspaces came.
    @ObservationIgnored var onList: (() -> Void)?
    /// Another computer: its plugins changed.
    @ObservationIgnored var onCatalog: (() -> Void)?
    @ObservationIgnored var onNotice: ((BusEvent) -> Void)?

    /// The screens of the old id stay on the window while a switch waits for the disk, and end when the new id counts.
    private(set) var computer: String? {
        didSet { if computer != oldValue, !spaces.isEmpty { endScreens() } }
    }
    /// The glyph of another computer: a server, a laptop or a desktop.
    private(set) var symbol = ""
    private(set) var line: ClientLine?
    /// Why this Mac still has the id that it had before. The old text stays, and nothing of it goes out.
    private(set) var switchFailure: String?
    /// The workspaces of another computer, under their keys on this Mac.
    private(set) var workspaces: [Workspace] = []
    private var commands: [String: [Command]] = [:]
    @ObservationIgnored let core: CoreClient?
    @ObservationIgnored let shelf: HostShelf
    @ObservationIgnored private let transport: RemoteTransport?
    /// It closes when the pairing is forgotten, so what the old screens write later does not reach the next pairing.
    @ObservationIgnored private let paired: (any ClientStorage)?
    @ObservationIgnored private let trust: @MainActor () -> QueueTrust?
    @ObservationIgnored private let attempts: URL?
    @ObservationIgnored private var routes = RouteBook()
    @ObservationIgnored private var routesCatalog = PlacedCatalog<ClientRoutes.Route>("ui.screens")
    @ObservationIgnored private var sectionsCatalog = PlacedCatalog<JSONValue>("ui.sections")
    @ObservationIgnored private var commandsCatalog = PlacedCatalog<JSONValue>("command.list")
    @ObservationIgnored private var spaces: [String: WorkspaceScreens] = [:]
    /// All windows share one connection to this computer, so the open parts of its lists have one limit.
    @ObservationIgnored private let parts = TreeParts()
    /// Tells the views that the screens they hold are replaced.
    private var epoch = 0
    @ObservationIgnored private var identify: (@MainActor (ComputerInfo) throws -> String?)?
    @ObservationIgnored private var started = false
    private var ended = false
    @ObservationIgnored private var joined: (channel: any CoreChannel, signedIn: ClientSignedIn)?
    @ObservationIgnored private var proven: String?
    /// The place of the last notice: after a cut the host asks for those that it missed.
    @ObservationIgnored private var lastNotice: Int?
    @ObservationIgnored private lazy var admitting = LatestFetch { [weak self] in await self?.admit() ?? true }
    @ObservationIgnored private lazy var learning = LatestFetch { [weak self] in await self?.learn() ?? true }
    @ObservationIgnored private lazy var switching = LatestFetch { [weak self] in await self?.switchLocal() ?? true }

    private static let app = ClientApp(build: Bundle.main.clubmateVersion, caps: [ClientProtocol.nav])

    init(paths: ClubmatePaths, shelf: HostShelf) {
        let folder = paths.state.appending(path: "client"), attempts = folder.appending(path: "attempts.json")
        remote = nil
        core = nil
        transport = nil
        trust = { .local }
        self.shelf = shelf
        paired = shelf.storage
        self.attempts = attempts
        computer = try? String(contentsOf: folder.appending(path: "computer"), encoding: .utf8)
        connection = Connection(
            socket: paths.coreSocket.path(percentEncoded: false),
            computer: ChannelWords.thisMac,
            app: Self.app,
            log: (try? JSONDecoder().decode(ConnectionLog.self, from: Data(contentsOf: attempts))) ?? ConnectionLog()
        )
    }

    init(_ computer: Computer, store: ComputerStore, identity: DeviceIdentity, policy: HostPolicy, shelf: HostShelf) {
        let transport = RemoteTransport(name: computer.name)
        remote = computer.id
        self.computer = computer.id
        self.transport = transport
        core = CoreClient(connection: transport)
        trust = { [id = computer.id] in .verified(id, device: identity.id, in: store) }
        self.shelf = shelf
        paired = shelf.storage?.pairing(with: computer.id)
        attempts = nil
        connection = Connection(computer: computer, store: store, identity: identity, device: .mac, app: Self.app, policy: policy)
        symbol = computer.symbol
        identify = { [id = computer.id] info in
            try store.identify(id, as: info)
            return store.computers.first { $0.id == id }?.symbol
        }
    }

    func start() {
        guard !started, shelf.storage != nil else { return }
        started = true
        connection.observe { [weak self] in self?.changed($0) }
        Task {
            await shelf.open()
            await restore()
            guard !ended else { return }
            if remote == nil {
                if TestMode.current { TestHarness.shared.register("core.cut") { [connection] in $0 ? connection.stop() : connection.start() } }
                if let hold = TestMode.startHold.flatMap(Double.init) { try? await Task.sleep(for: .seconds(hold)) }
            }
            subscribeInbox()
            connection.start()
        }
        guard let attempts else { return }
        Task { [connection] in
            for await log in Observations({ connection.log }).dropFirst() {
                do {
                    try JSONEncoder().encode(log).write(to: attempts, options: .atomic)
                } catch {
                    clientLog.error("cannot keep the connection attempts: \(error)")
                }
            }
        }
    }

    /// Before the first line: what the last one left.
    private func restore() async {
        guard let storage = shelf.storage else { return }
        // A stop between the two writes of a switch leaves the file behind: the history is right.
        if remote == nil, let active = try? await storage.localHistory().active { computer = active }
        guard let computer else { return }
        routes = await RouteBook.load(computer, from: storage)
        teach()
        if let transport, let kept = try? await storage.local(catalogPlace(computer))?.objectValue {
            transport.keep(kept)
            adoptCatalog()
        }
    }

    private func catalogPlace(_ computer: String) -> ScreenRef {
        ScreenRef(workspace: WorkspaceRef(computer: computer, workspace: ""), route: "#catalog")
    }

    private func keepCatalog(_ answers: [String: JSONValue]) {
        guard let transport, let computer, transport.keep(answers) else { return }
        adoptCatalog()
        guard let storage = shelf.storage else { return }
        Task { [kept = transport.kept, place = catalogPlace(computer)] in
            do { try await storage.write(local: .object(kept), of: place) } catch { clientLog.error("cannot keep the catalog of a computer: \(error)") }
        }
    }

    private func adoptCatalog() {
        guard let transport, let remote else { return }
        let kept = transport.kept
        let listed = ((try? kept["workspace.list"]?.decode([Workspace].self)) ?? []).map { $0.on(remote) }
        if listed != workspaces { workspaces = listed }
        let commands = RemoteTransport.places(kept["command.list"]).mapValues { ((try? $0.decode([Command].self)) ?? []).filter(\.worksRemotely) }
        if commands != self.commands { self.commands = commands }
        guest = kept[Self.guestKey]?.boolValue
        if guest != true, let known = kept[SubscriptionUsageModel.topic] { usage.recall(known) }
        if kept["ui.sections"] != sections {
            sections = kept["ui.sections"]
            onCatalog?()
        }
    }

    @ObservationIgnored private var sections: JSONValue?

    /// What the person at this Mac may run in a workspace of this computer.
    func commands(in key: String) -> [Command] { commands[WorkspaceKey(key).workspace] ?? commands[""] ?? [] }

    private static let guestKey = "guest"
    private var guest: Bool?

    /// Nil before the first answer of the computer to this Mac. With no line the last one tells.
    var isGuest: Bool? { remote == nil ? false : connection.signedIn.map { !$0.subject.isOwner } ?? guest ?? (commands.isEmpty ? nil : false) }

    /// Only the owner sees where a folder is. Before the first answer nobody does.
    var showsPaths: Bool { isGuest == false }

    private func teach() {
        for (workspace, space) in spaces { space.learn(routes[workspace]) }
    }

    /// The key of a workspace of this computer in the windows of this Mac.
    func key(_ workspace: String) -> String { WorkspaceKey.mark(workspace, of: remote) }

    var name: String { connection.status.computer }

    func pluginName(_ id: String) -> String { line?.plugins[id]?.name ?? id.capitalized }
    var online: Bool { connection.status.state == .online }

    func queue(_ workspace: String) -> [QueuedAction] {
        guard let computer, let outbox = shelf.outbox else { return [] }
        return outbox.entries(in: WorkspaceRef(computer: computer, workspace: workspace)).sorted { $0.at < $1.at }
    }

    func hurry() {
        if connection.signedIn == nil { connection.retry() }
    }

    func retry() {
        connection.retry()
        if joined != nil { switching.ask() }
        if let computer { shelf.outbox?.retry(computer) }
    }

    /// A new core signs this app in with a temporary id until it proved the computer. The next sign-in has the real one.
    func proved(_ id: String) {
        guard remote == nil, proven != id, let joined, joined.1.computer.id != id else { return }
        proven = id
        Task {
            await connection.settle()
            guard !ended, self.joined?.1.computer.id != id else { return }
            connection.stop()
            connection.start()
        }
    }

    /// The pairing is gone, or another one takes its place.
    func end() {
        ended = true
        connection.setConfirmationHandler(nil)
        connection.stop()
        leave()
        endScreens()
    }

    /// Each screen gives what is typed in it to the disk.
    private func endScreens() {
        for space in spaces.values { space.client.end() }
        spaces = [:]
        epoch += 1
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

    /// The screens of a workspace by the id that this computer knows.
    func screens(_ workspace: String) -> WorkspaceScreens? {
        _ = epoch
        guard !ended, let computer, let outbox = shelf.outbox, let storage = paired else { return nil }
        if let space = spaces[workspace] { return space }
        let key = key(workspace)
        let space = WorkspaceScreens(ref: WorkspaceRef(computer: computer, workspace: workspace), key: key, storage: storage, queue: outbox, parts: parts, store: { [weak self] in self?.store?(key) }, status: { [connection] in connection.status }) { [weak self] in self?.banner?(key) }
        space.showInbox = { [weak self] in self?.showInbox?(key) }
        space.showFolders = { [weak self] in self?.showFolders?(key) }
        space.isFront = workspace.isEmpty || isFront?(key) != false
        space.learn(routes[workspace])
        spaces[workspace] = space
        if let line { space.client.connect(line) }
        Task { space.attach() }
        return space
    }

    private func changed(_ change: Connection.Change) {
        switch change {
        case .joined(let channel, let signedIn): join(remote == nil && TestMode.current ? SlowChannel(inner: channel) : channel, signedIn)
        case .left: leave()
        case .revoked:
            dropUsage()
            remote.map { _ = shelf.outbox?.revoked($0) }
        case .unsure: remote.map { _ = shelf.outbox?.unsure($0) }
        }
    }

    private func leave() {
        joined = nil
        line?.end()
        line = nil
        transport?.use(nil, name: name)
        if let computer { shelf.outbox?.disconnect(computer) }
    }

    private func subscribeInbox() {
        if let outbox = shelf.outbox, let space = screens("") { inbox?(space, outbox) }
    }

    private func join(_ channel: any CoreChannel, _ signedIn: ClientSignedIn) {
        let id = signedIn.computer.id
        guard signedIn.subject.local == (remote == nil), remote == nil || remote == id else {
            clientLog.error("another computer answered: its line is closed")
            return connection.stop()
        }
        joined = (channel, signedIn)
        if computer == id { open(channel, signedIn) } else { switching.ask() }
    }

    private func open(_ channel: any CoreChannel, _ signedIn: ClientSignedIn) {
        switchFailure = nil
        let line = ClientLine(channel: channel, signedIn: signedIn)
        line.onNav = { [weak self] in self?.onNav?($0, $1) }
        line.onEvent = { [weak self] in self?.heard($0) }
        if remote != nil {
            line.onPluginChange = { [weak self] in
                self?.learning.ask()
                self?.loadUsage()
            }
        }
        transport?.use(channel, name: name)
        subscribeInbox()
        self.line = line
        for space in spaces.values { space.client.connect(line) }
        admitting.ask()
        learning.ask()
        guard remote != nil else { return }
        Task { [lastNotice] in await line.listen(to: Topic.notifyPosted, after: lastNotice) }
        Task { await meet(channel) }
        guard signedIn.subject.isOwner else { return dropUsage() }
        usage.onAnswer = { [weak self] in self?.keepCatalog([SubscriptionUsageModel.topic: $0]) }
        Task {
            await line.listen(to: SubscriptionUsageModel.topic)
            loadUsage()
        }
    }

    /// The sign-in does not say what kind of computer it is. This command does, and a core of before this app knows it too.
    private func meet(_ channel: any CoreChannel) async {
        struct Met: Decodable { let computer: ComputerInfo }
        do {
            let met = try await channel.command("remote.macs", workspace: nil, args: .object(["macs": .array([])])).decode(Met.self).computer
            guard !ended, met.id == remote else { return }
            if let symbol = try identify?(met) { self.symbol = symbol }
        } catch {
            clientLog.error("cannot read what kind of computer it is: \(error)")
        }
    }

    private func loadUsage() {
        guard isGuest == false, online else { return }
        Task { await usage.load() }
    }

    /// The accounts are not of this person, so the copy goes too.
    private func dropUsage() {
        usage.onAnswer = nil
        usage.clear()
        keepCatalog([SubscriptionUsageModel.topic: .null])
    }

    private func heard(_ event: BusEvent) {
        if event.topic == SubscriptionUsageModel.topic {
            if isGuest == false { usage.receive(event.payload) }
            return
        }
        guard event.topic == Topic.notifyPosted else { return admitting.ask() }
        lastNotice = event.seq
        onNotice?(event)
    }

    /// This Mac has a new id. The old queue stops first, then what is typed goes to the disk, and only then the new id counts.
    /// What the user types meanwhile goes to the new page. After a failure the old pages and their text stay, and Retry does the same steps again.
    private func switchLocal() async -> Bool {
        guard remote == nil, let (channel, signedIn) = joined, let outbox = shelf.outbox, let storage = shelf.storage else { return true }
        let id = signedIn.computer.id
        guard computer != id else {
            if line == nil { open(channel, signedIn) }
            return true
        }
        let keys = spaces.isEmpty ? nil : SwitchKeys()
        do {
            let history = try await storage.localHistory()
            for old in Set([computer, history.active].compactMap(\.self)) where old != id { outbox.freeze(old) }
            _ = try await outbox.switchLocal(from: history, to: id, pending: false)
        } catch {
            clientLog.error("cannot keep the new id of this Mac: \(error)")
            switchFailure = "Couldn't save your unsent text before the connection changed. Your text is safe. Free some disk space and try again."
            keys?.giveBack()
            return false
        }
        let front = spaces.keys.map(key).filter { isFront?($0) == true }
        computer = id
        if let keys {
            front.forEach { store?($0)?.focusPlace() }
            Task { await keys.giveNext().map { stray?($0) } }
        }
        routes = RouteBook()
        let kept = shelf.recovered.count
        await shelf.recover()
        // The line can be another one by now.
        if let (channel, signedIn) = joined, signedIn.computer.id == id { open(channel, signedIn) }
        if shelf.recovered.count > kept {
            AppAlert.inform("This Mac has a new connection", detail: "Your unsent text is kept. You can read and copy it: open the command palette and choose “Queued”.")
        }
        return true
    }

    /// The queue sends only after the computer proved itself and named its workspaces.
    private func admit() async -> Bool {
        guard let line, let computer, let outbox = shelf.outbox else { return true }
        do {
            let list = try await outbox.connect(computer, client: line, trust: trust)
            guard self.line === line, remote != nil else { return true }
            keepCatalog(["workspace.list": list, Self.guestKey: .bool(!line.signedIn.subject.isOwner)])
            onList?()
            return true
        } catch {
            guard self.line === line else { return true }
            clientLog.error("the queue of a computer waits: \(error)")
            return false
        }
    }

    private func learn() async -> Bool {
        guard let line, let storage = shelf.storage, let channel = joined?.channel else { return true }
        do {
            if remote == nil {
                routes = try await RouteBook.ask(line, storage: storage)
            } else {
                struct Listed: Decodable { let id: String }
                let places = try await line.signedIn.subject.isOwner ? [] : channel.call("workspace.list", .object([:])).decode([Listed].self).map(\.id)
                let screens = try await routesCatalog.refreshed(over: channel, in: places)
                let commands = try await commandsCatalog.refreshed(over: channel, in: places), sections = try await sectionsCatalog.refreshed(over: channel, in: places)
                guard self.line === line else { return true }
                (routesCatalog, commandsCatalog, sectionsCatalog) = (screens, commands, sections)
                let next = RouteBook(screens)
                if next != routes { try await RouteBook.save(screens, for: line.signedIn.computer.id, in: storage) }
                routes = next
                keepCatalog(["command.list": .object(commands.items.mapValues(JSONValue.array)), "ui.sections": .object(sections.items.mapValues(JSONValue.array))])
            }
        } catch {
            clientLog.error("cannot read the pages of the plugins: \(error)")
            return self.line !== line
        }
        teach()
        return true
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
    static let beside = "agents.beside"
    static let folders = AgentsSection.foldersSlot
    static let review = "editors.review"
    static let people = "remote.people"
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
    static let people = ScreenRoute.people
    static let sheet = "screen.sheet"
    static let settingsSheet = "settings.sheet"
}

@MainActor
@Observable
final class WorkspaceScreens {
    let ref: WorkspaceRef
    /// The name of the workspace in the windows of this Mac.
    let key: String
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
    @ObservationIgnored private var prefetch: Prefetch!
    @ObservationIgnored private var pages: Set<WorkspacePage> = []
    @ObservationIgnored private var plugins: Set<String> = []
    @ObservationIgnored private var showsFolders = false
    @ObservationIgnored private var showsPeople = false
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
    @ObservationIgnored let queue: Outbox
    @ObservationIgnored let storage: any ClientStorage

    init(ref: WorkspaceRef, key: String, storage: any ClientStorage, queue: Outbox, parts: TreeParts, store: @escaping () -> WindowShell?, status: @escaping () -> LinkStatus, banner: @escaping () -> EventBanner?) {
        self.ref = ref
        self.key = key
        self.banner = banner
        self.store = store
        self.status = status
        self.queue = queue
        self.storage = storage
        place = ClubmateClient.Place(window: "main", storage: storage)
        client = ClientWorkspace(ref: ref, env: ScreenEnv(idiom: "desktop", width: "regular", input: "pointer"), caps: ClientWorkspace.caps(nodes: SDUINodeView.types), storage: storage, queue: queue, parts: parts) { [weak self] in self?.follow($0, $1) }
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
        client.routes = routes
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

    func behaviour(_ ref: ScreenRef) -> ScreenBehaviour { routes.behaviour(of: ref.route) }

    func steps(_ section: String) -> [ScreenRef] {
        place.current?.stacks[section]?.map(\.ref) ?? []
    }

    var doc: ScreenRef? {
        steps("docs").last.flatMap { behaviour($0).panel ? $0 : nil }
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
        if showsPeople { wanted[ScreenSlot.people] = people.last { !isForm($0) } ?? screen(ScreenRoute.people) }
        for plugin in plugins {
            let slot = SettingsPage.slot(plugin: plugin)
            wanted[slot] = steps(plugin).first(where: { $0.route == slot }) ?? screen(slot)
        }
        wanted[ReviewSheet.slot] = sheet(over: ReviewSheet.slot)
        wanted[ScreenSlot.settingsSheet] = (pages.map(\.section) + plugins).lazy.compactMap { self.sheet(over: $0) }.first ?? (foldersSheet == sheet(over: AgentsSection.id) ? foldersSheet : nil) ?? (showsPeople ? people.last.flatMap { isForm($0) ? $0 : nil } : nil)
        editing += 1
        if isFront { wanted.merge(sectionRefs()) { $1 } }
        editing -= 1
        for slot in wanted.keys { _ = seat(slot) }
        for (slot, seat) in seats where !slot.hasPrefix(ScreenNodeView.prefix) { seat.show(wanted[slot]) }
    }

    private static let peopleStack = ScreenRoute.section(ScreenRoute.people)

    private var people: [ScreenRef] { steps(Self.peopleStack) }

    /// A form of People is the same route with one more param.
    private func isForm(_ ref: ScreenRef) -> Bool { ref.route == ScreenRoute.people && ref.params["form"] != nil }

    var hasPeople: Bool { routes.contains(ScreenRoute.people) }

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
        let hadPeople = showsPeople
        showsPeople = level == .people
        object = if case .object(let page)? = level { page } else { nil }
        guard place.current != nil else {
            waiting.append { [weak self] _ in self?.settings(pages, level, wanted: wanted) }
            return sync()
        }
        if case .list(let page)? = level, page != .processes, steps(page.section).count > 1, sheet(over: page.section) == nil { return edit { $0.pop(in: page.section, to: 1) } }
        // The page opens at its list, also when the last visit ended on a person.
        if hadPeople != showsPeople, !people.isEmpty { return edit { $0.pop(in: Self.peopleStack, to: 1) } }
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

    /// Whether the Send window lies over this workspace.
    func reviewLies(over workspace: String) -> Bool { reviewOwner == workspace && seat(ReviewSheet.slot).ref != nil }

    func openReview(_ ref: ScreenRef, in workspace: String) {
        reviewOwner = workspace
        edit { place in
            place.pop(in: ReviewSheet.slot, to: 1)
            place.replace(self.screen(SettingsPage.slot(plugin: "editors")), in: ReviewSheet.slot)
            place.push(ref, in: ReviewSheet.slot)
        }
    }

    func push(_ ref: ScreenRef, from slot: String? = nil) {
        let section = ScreenRoute.section(ref.route)
        if ref.route == ScreenRoute.folders, ref.params["root"] == nil { return showFolders() }
        // Settings and the sidebar can share the same agents.list subscription.
        let fromFolders = slot == ScreenSlot.folders || (showsFolders && ref.route == ScreenRoute.folders)
        if fromFolders, isSheet(ref.route), behaviour(ref).after != .tab {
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
        case ScreenRoute.people:
            guard showsPeople else { return clientLog.notice("People is not open") }
            edit { place in
                if self.people.isEmpty { place.push(self.screen(ref.route), in: section) }
                if self.people.last.map(self.isForm) == true { place.pop(in: section) }
                place.push(ref, in: section)
            }
        case _ where behaviour(ref).panel:
            if slot == ScreenSlot.doc, behaviour(ref).copies { edit { $0.push(ref, in: section) } } else { openDoc(ref) }
        case _ where slot != nil && slot == behaviour(ref).within.flatMap(SectionRoute.of)?.main:
            if let within = behaviour(ref).within.flatMap(SectionRoute.of) {
                open(ref, in: within, from: slot)
                if let run = ref.params["run"], let store = store() {
                    store.focus(slot: store.mainFocus, node: run + "/graph")
                }
            }
        case _ where SectionRoute.settings(section) != nil: push(ref, in: SectionRoute.settings(section)!, from: slot)
        case SettingsPage.slot(plugin: "agents") where ref.params.isEmpty && navigator != nil:
            navigator?.show(group: "Agent roles", on: .agents)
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
        guard let navigator, navigator.workspace == key, navigator.page == .workspace else { return }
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
        if let page = SectionRoute.settings(section)?.settings, steps(section).count == 1, navigator?.workspace == key, navigator?.level == .object(page) { navigator?.enter(.list(page)) }
    }

    func dismissForm(_ ref: ScreenRef) {
        client.discard(ref)
        // A seat can reuse its last form while the same route reloads.
        // Explicit dismissal must also drop that form's in-memory edits.
        for seat in seats.values where seat.ref == ref { seat.discardForm() }
        leave(ref)
    }

    /// The page of the new session opens when the queue has its first message, not when the core has made the session: that can take seconds.
    /// A report can already have a session, and then the form must stay to say so.
    private func start(_ action: QueuedAction, from form: ScreenRef) {
        guard form.params["from"] == nil, seat(ScreenSlot.sheet).ref == form, let store = store(),
              let session = action.act.value?["session"]?.stringValue else { return }
        leave(form)
        let opening = store.openNewSession(id: session)
        Task { [weak self, queue] in
            let made = await queue.delivered(action)
            opening.done(made)
            guard !made, let answer = queue.entries(of: action.computer).first(where: { $0.id == action.id })?.answer else { return }
            self?.banner()?.show(["The session did not start", answer.message].compactMap(\.self).joined(separator: ": "))
        }
    }

    func back() -> Bool {
        if showsPeople, people.count > 1 {
            edit { $0.pop(in: Self.peopleStack) }
            return true
        }
        guard object == .cron, let run = steps("cron").last, run.route == ScreenRoute.cronRun else { return false }
        leave(run)
        return true
    }

    func send(_ event: UIEvent, from slot: String) {
        store()?.markUser()
        guard !takes(event, from: slot), let model = seat(slot).drawn else { return }
        let page = seat(slot)
        if model.behaves.searchHere {
            if event.nodeId == "search" {
                let query = event.value["query"]?.stringValue ?? event.value.stringValue ?? ""
                page.search = AgentSearch()
                page.search.query = query
                if !query.isEmpty { model.send(node: "search", action: "submit", value: AgentSearch.request(query)) }
                return
            }
            if event.nodeId == "searchResults", event.action == "select", let id = event.value.stringValue {
                page.search = AgentSearch()
                store()?.showSession(id, jump: true)
                return
            }
        }
        if model.behaves.picks, let tree = model.tree, let node = tree.node(event.nodeId) {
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
        if event.nodeId == model.behaves.answers, event.action == "highlightSession" {
            seat(AgentsSection.sidebarSlot).picked = event.value.stringValue
            return
        }
        if event.nodeId == model.behaves.answers, event.action == "openSession", let id = event.value.stringValue {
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
        case .acted, .refused:
            if let slot, seat(slot).onAnswer?(effect) == true { return }
        default: break
        }
        switch effect {
        case .push(let to, _) where behaviour(to).once.contains("row") && to.params["row"] != nil:
            // A jump is consumed once. Keep the existing chat subscription and its draft.
            var target = to
            if let row = target.params.removeValue(forKey: "row"), let session = target.params["session"] {
                TranscriptJump.shared.expect(session, row: row)
            }
            push(target, from: slot)
        case .push(let to, _), .present(let to, _): push(to, from: slot)
        case .replace(let to, _) where behaviour(to).copies && doc == model.ref: edit { $0.replace(to, in: "docs") }
        case .replace(let to, _) where slot == ReviewSheet.slot || plugins.contains(ScreenRoute.section(to.route)):
            let key = slot == ReviewSheet.slot ? ReviewSheet.slot : ScreenRoute.section(to.route)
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
            if press.node == "search", model.behaves.searchHere, let slot {
                let page = seat(slot)
                if page.drawn === model, page.search.query == press.value?["query"]?.stringValue {
                    page.search.results = answer.current?.arrayValue ?? []
                }
                return
            }
            if press.action == "openDoc", answer.nav == nil, doc == model.ref { closeDoc() }
            // The page of the question that was sent opens in Agents: the panel of the document closes, and the form leaves the section that it lay over.
            if model.behaves.after == .front, answer.nav?.replace != nil {
                closeDoc()
                dismissForm(model.ref)
            }
            if press.action == "attachSelection", let selection = answer.current {
                guard let editor = store()?.drafts.model(for: press.node) else { return }
                model.attach(selection, to: editor, node: press.node)
                return
            }
            guard let reply = answer.current else { return }
            if let text = reply["copy"]?.stringValue { Clipboard.copy(text) }
            if let link = reply["qr"]?.stringValue {
                Task {
                    await InvitationCode.show(link)
                    dismissForm(model.ref)
                }
            }
            store()?.follow(reply)
        case .starting(let action): start(action, from: model.ref)
        case .native, .scrollTo, .inlineRefused: break
        }
    }
}

@MainActor
@Observable
final class ScreenSeat {
    let slot: String
    // A cached page stays visible until its replacement is ready. Keep its
    // draft identity too, including when a second pick interrupts the first.
    private var currentDrafts = ComposerDrafts()
    private var previousDrafts: ComposerDrafts?
    var drafts: ComposerDrafts { drawn === last ? previousDrafts ?? currentDrafts : currentDrafts }
    var picked: String? {
        didSet { if picked != oldValue { pick() } }
    }
    /// The row that a jump went to, until the rows above it are open.
    private var goal: String?
    @ObservationIgnored private var unfolding = false
    private(set) var limits: [String: Int] = [:]
    @ObservationIgnored weak var banner: EventBanner?
    /// Takes the answer to a press before the banner does. False: the answer goes its usual way.
    @ObservationIgnored var onAnswer: ((ScreenEffect) -> Bool)?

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

    var filterWord: String { model?.behaves.typed.contains(ScreenRoute.filter) == true ? "Filter" : "Search" }

    var unfiltered: ScreenRef? {
        filtering != nil && model?.status == .missing ? model?.ref : nil
    }

    private var filtering: String? {
        guard let model, model.tree == nil, let last, last.tree != nil, let param = model.behaves.typed.first, bare(last.ref) == bare(model.ref) else { return nil }
        return model.ref.params[param] ?? ""
    }

    private func bare(_ ref: ScreenRef) -> ScreenRef {
        Self.without(client.routes.behaviour(of: ref.route).typed, ref)
    }

    private static func without(_ names: [String], _ ref: ScreenRef) -> ScreenRef {
        names.isEmpty ? ref : ScreenRef(workspace: ref.workspace, route: ref.route, params: ref.params.filter { !names.contains($0.key) })
    }

    /// The page that a view keeps. A param of `keeps`, such as the open form of a card, changes inside the page, so the page keeps the keys.
    static func page(_ model: ScreenModel) -> ScreenRef {
        without(model.behaves.typed + model.behaves.keeps, model.ref)
    }

    var isGone: Bool { model?.status == .gone }

    func holds(_ model: ScreenModel) -> Bool {
        self.model === model || last === model
    }

    func discardForm() {
        currentDrafts.discard()
        previousDrafts?.discard()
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
        if kept == nil, let ref, let resting, bare(resting.ref) == bare(ref) { (kept, isBorrowed) = (resting, true) }
        previousDrafts = kept == nil ? nil : drafts
        if ref.map(bare) != (kept?.ref).map(bare) {
            currentDrafts = ComposerDrafts()
            limits = [:]
        } else if let previousDrafts {
            currentDrafts = previousDrafts
        }
        if ref == nil, let drawn { resting = drawn }
        model = ref.map(client.open)
        last = kept ?? ref.flatMap { bare($0) == $0 ? nil : client.open(bare($0)) }
        serial += 1
        pick()
        for model in old where model !== kept { client.close(model.ref) }
        settle()
    }

    /// The list of sessions is short: it asks for the way to a session that it does not show.
    private func pick() {
        guard let model, model.behaves.layout == .sessions else { return }
        client.pick(picked.flatMap { AgentsSection.isSession($0) || $0.hasPrefix("run:") ? $0 : nil }, on: model.ref, by: slot)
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

    /// Opens each row above the picked one, once. The row can come later than the page.
    func unfold(jumped: Bool) {
        if jumped {
            goal = picked
            unfold()
        } else if goal != nil, goal != picked {
            goal = nil
        }
    }

    private func unfold() {
        guard !unfolding, goal != nil else { return }
        unfolding = true
        let isOpen = withObservationTracking({ goal.map(isUnfolded) ?? true }, onChange: { [weak self] in
            Task { @MainActor in
                self?.unfolding = false
                self?.unfold()
            }
        })
        if isOpen { goal = nil }
    }

    private func isUnfolded(_ row: String) -> Bool {
        guard let model, let list = AgentsSection.tree(model.tree), let id = list.id else { return false }
        let items = list.treeItems()
        // A copy of the row in Needs you is enough.
        if AgentsKeys.visible(items).contains(where: { $0.target == row }) { return true }
        guard let above = TreePath.above(row, items) else { return false }
        above.forEach { model.send(node: id, action: "expand", value: .string($0)) }
        return true
    }

    var facts: SlotFacts { read?.facts ?? SlotFacts() }

    /// The screen that the page wants in the column beside it.
    var column: ScreenRef? { read?.column }

    private var read: (model: ObjectIdentifier, revision: Int64, facts: SlotFacts, column: ScreenRef?)? {
        guard let drawn, let tree = drawn.tree else { return nil }
        if let known, known.model == ObjectIdentifier(drawn), known.revision == drawn.revision { return known }
        let read = (ObjectIdentifier(drawn), drawn.revision, SlotFacts(tree), tree.embedded(in: drawn.ref.workspace) { [client] in client.routes.behaviour(of: $0.route).beside })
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
        if drawn.behaves.picks {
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
