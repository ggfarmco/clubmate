import Network
import OSLog
import SwiftUI

import ClubmateClient
import CompanionKit

private let log = Logger(subsystem: "com.clubmate.companion", category: "client")

@MainActor
protocol PhoneLink: AnyObject {
    var status: LinkStatus { get }
    var path: NetworkPath? { get }
    var log: ConnectionLog { get }

    @discardableResult
    func observe(_ handler: @escaping @MainActor (Connection.Change) -> Void) -> UUID
    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue
    func start(background: Bool)
    func stop()
    func retry()
    func setPath(_ choice: PathChoice) throws
    func makeCheck(probe: (any NetworkProbe)?) -> ConnectionCheck
}

extension Connection: PhoneLink {}

@MainActor
@Observable
final class ClientHost {
    struct Trouble: Equatable {
        var title: String
        var text: String

        static let notKept = Trouble(title: OutboxWords.notKeptTitle, text: OutboxWords.notKept)
        static let marksUnread = Trouble(title: OutboxWords.notForgottenTitle, text: OutboxWords.marksUnread)

        init(title: String, text: String) { (self.title, self.text) = (title, text) }

        init(setAside file: URL) { self.init(title: "Drafts Set Aside", text: OutboxWords.setAside(file)) }
    }

    typealias Dial = @MainActor (Computer) -> any PhoneLink

    private(set) var computers: [String: ComputerScreens] = [:]
    private(set) var outbox: Outbox?
    private(set) var before: BeforeUpdate?
    var trouble: Trouble?
    @ObservationIgnored var onNav: ((ScreenRef) -> Void)?
    @ObservationIgnored private let model: CompanionModel
    @ObservationIgnored private let folder: URL
    /// The demo takes nothing that the app itself left.
    @ObservationIgnored private let imports: Bool
    @ObservationIgnored private var storage: Storage?
    @ObservationIgnored private var isKept: Bool
    @ObservationIgnored private let dial: Dial
    @ObservationIgnored private var pauses: [UUID: Task<Void, Never>] = [:]
    @ObservationIgnored private var opening: (storage: Storage, task: Task<Outbox, any Error>)?
    @ObservationIgnored private var isRunning = false
    @ObservationIgnored private var saidNotKept = false
    @ObservationIgnored private let saver = Saver()
    @ObservationIgnored private var forgotten: Forgotten
    @ObservationIgnored private var cleaning: Set<String> = []
    @ObservationIgnored private var cleanings = 0

    init(model: CompanionModel, folder: URL, imports: Bool = true, dial: Dial? = nil) {
        self.model = model
        self.imports = imports
        self.folder = folder.appending(path: "client")
        let kept = Self.kept(in: self.folder)
        isKept = kept != nil
        storage = kept ?? (try? Storage(folder: .temporaryDirectory.appending(path: "clubmate-client-\(UUID().uuidString)"), isLasting: false, fold: ScreenFold.fold))
        forgotten = Forgotten(file: folder.appending(path: "forgotten.json"))
        self.dial = dial ?? { [store = model.store, device = model.device, policy = model.policy, lists = model.lists] computer in
            Connection(
                computer: computer, store: store, identity: device, device: Self.device,
                app: ClientApp(build: Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "", caps: ["nav"]), policy: policy,
                log: lists.load(ComputerScreens.attempts(computer.id), as: ConnectionLog.self) ?? ConnectionLog()
            )
        }
        trouble = kept.map { $0.setAside.map(Trouble.init(setAside:)) } ?? .notKept
        model.isHeld = { [weak self] in self?.isForgetting($0) ?? false }
        model.willPair = { [weak self] in if self?.forgotten.isRead == false { throw MarksUnread() } }
        model.willReplace = { [weak self] in try await self?.willReplace($0, isRevoked: $1) ?? {} }
        model.willForget = { [weak self] in try self?.willForget($0) }
        model.life = { [weak self] in self?.follow($0) }
        Task { await open() }
    }

    static var device: LinkDevice { UIDevice.current.userInterfaceIdiom == .pad ? .pad : .phone }

    func screens(_ key: WorkspaceKey) -> WorkspaceScreens? {
        outbox == nil ? nil : computers[key.computer]?.screens(key.workspace)
    }

    /// Only the workspace on the screen keeps its lists open and loads pages ahead: a connection holds 32 open screens.
    func show(_ key: WorkspaceKey) {
        guard let shown = screens(key) else { return }
        for computer in computers.values { computer.rest(but: shown) }
        shown.isShown = true
    }

    private static func kept(in folder: URL) -> Storage? {
        do {
            return try Storage(folder: folder, fold: ScreenFold.fold)
        } catch {
            log.error("cannot open the kept screens: \(error, privacy: .public)")
            return nil
        }
    }

    private func open() async {
        #if DEBUG
        if let storage { await QueueFixture.seed(storage) }
        #endif
        // Every write to the pairings, also the end of a removal, needs all of them.
        await until { [model] in model.load() }
        // Before the first unlock of the phone the marks cannot be read, and any of the computers can be one to forget.
        await until { [self] in
            if forgotten.read() { return true }
            if forgotten.isDamaged { trouble = .marksUnread }
            return false
        }
        for id in forgotten.ids { forget(id) }
        for computer in model.computers { model.released(computer.id) }
        let attaching = Task { await until { await attachAll() } }
        await until { [model] in model.queue.open() }
        model.openedQueue()
        await attaching.value
        guard imports else { return }
        await until { await self.moved() }
        guard let storage else { return }
        do {
            var seen: Int, opened: BeforeUpdate
            repeat {
                seen = cleanings
                opened = try await BeforeUpdate.open(storage) { isForgetting($0) }
            } while seen != cleanings
            before = opened
        } catch {
            log.error("cannot read what the old app left: \(error, privacy: .public)")
        }
    }

    func send(_ entry: LegacyEntry) async throws {
        guard let channel = computers[entry.computer]?.channel else { return }
        try await before?.send(entry.id, over: channel)
    }

    func reportFiles(_ computer: String) -> [ReportFile] {
        var files: [ReportFile] = []
        if let link = computers[computer]?.link { files.append(ReportFile(name: "phone/line.log", data: Data(link.log.text.utf8))) }
        if let queue = outbox?.entries(of: computer), !queue.isEmpty, let data = try? JSONEncoder().encode(queue) {
            files.append(ReportFile(name: "phone/queue.json", data: data, checked: false, note: ProblemReport.outboxNote))
        }
        return files
    }

    func unsent(of computer: String) async -> Int {
        let old = (model.queue.items + model.queue.returned).count { $0.computer == computer } + model.queue.old.count { $0["computer"]?.stringValue == computer }
        return old + ((try? await storage?.unsent(of: computer))?.count ?? 0)
    }

    func status(_ connection: ComputerConnection) -> LinkStatus {
        guard connection.state == .online, let screens = computers[connection.computer.id], screens.isCut else { return connection.link }
        return screens.status
    }

    private func attachAll() async -> Bool {
        do {
            guard try await opened() != nil else { return false }
        } catch {
            log.error("cannot read the queue: \(error, privacy: .public)")
            if !saidNotKept { (trouble, saidNotKept) = (.notKept, true) }
            return false
        }
        for computer in model.computers { attach(computer.id) }
        return true
    }

    /// The one queue of the present storage, for all who ask: a second one would send what the first took back.
    private func opened() async throws -> Outbox? {
        guard let storage else { return nil }
        if let outbox { return outbox }
        let task = opening.flatMap { $0.storage === storage ? $0.task : nil } ?? Task { try await Outbox.open(storage) }
        opening = (storage, task)
        do {
            let opened = try await task.value
            if storage === self.storage, outbox == nil { outbox = opened }
        } catch {
            if opening?.task == task { opening = nil }
            throw error
        }
        return outbox
    }

    private func until(_ done: () async -> Bool) async {
        var wait = Duration.seconds(2)
        while await !done() {
            let pause = Task<Void, Never> { [wait] in try? await Task.sleep(for: wait) }
            let id = UUID()
            pauses[id] = pause
            await pause.value
            pauses[id] = nil
            wait = min(wait * 2, .seconds(30))
        }
    }

    private func hurry() {
        for pause in pauses.values { pause.cancel() }
    }

    /// Work of a computer that is being forgotten is not taken: its removal takes it out of the old queue.
    private func moved() async -> Bool {
        if !isKept {
            guard let kept = Self.kept(in: folder), await use(kept) else { return false }
        }
        guard let storage else { return false }
        let old = model.queue.old.filter { item in item["computer"]?.stringValue.map { !isForgetting($0) } ?? false }
        do {
            try await LegacyImport(storage: storage).run(old, drafts: .standard)
            try model.queue.imported(old)
        } catch {
            log.error("cannot move the old queue now: \(error, privacy: .public)")
            return false
        }
        return true
    }

    /// The real store opened late: it takes the drafts typed until now.
    private func use(_ kept: Storage) async -> Bool {
        let next: Outbox
        do {
            next = try await Outbox.open(kept)
            var taken: Set<ScreenRef> = [], edits: Int?
            repeat {
                edits = storage?.edits
                if let storage { taken = try await kept.take(from: storage, computers: model.computers.map(\.id).filter { !isForgetting($0) }, after: taken) }
            } while storage?.edits != edits
        } catch {
            log.error("cannot use the kept store yet: \(error, privacy: .public)")
            return false
        }
        // In one step with the check above: nothing is typed or cleared in between. A form in a sheet closes, and its text is there when it opens again.
        (storage, isKept, outbox) = (kept, true, next)
        trouble = kept.setAside.map(Trouble.init(setAside:))
        for id in Array(computers.keys) { detach(id) }
        for computer in model.computers { attach(computer.id) }
        return true
    }

    private func willForget(_ computer: Computer) throws {
        guard !forgotten.names(computer) else { return }
        do {
            try forgotten.add(computer)
        } catch {
            trouble = Trouble(title: OutboxWords.notForgottenTitle, text: OutboxWords.notForgotten)
            throw error
        }
    }

    private func willReplace(_ computer: String, isRevoked: Bool) async throws -> @MainActor () async throws -> Void {
        // A link can start the app: the queue is still being read then.
        guard isKept, (try? await opened()) != nil else { throw NotSaved() }
        return { [weak self] in
            guard let outbox = self?.outbox else { throw NotSaved() }
            do { try await (isRevoked ? outbox.revoked(computer) : outbox.unsure(computer)).value } catch { throw NotSaved() }
        }
    }

    /// The mark of the computer is still there, or it cannot be known: nothing of it is attached, imported or sent.
    private func isForgetting(_ id: String) -> Bool {
        !forgotten.isRead || forgotten.ids.contains(id)
    }

    /// The mark goes away last, so a stop at any point is finished at the next start.
    private func forget(_ id: String) {
        guard cleaning.insert(id).inserted else { return }
        Task {
            var wait = Duration.seconds(1)
            while await !clean(id) {
                try? await Task.sleep(for: wait)
                wait = min(wait * 2, .seconds(30))
            }
            cleaning.remove(id)
            model.released(id)
            attach(id)
            hurry()
        }
    }

    private func clean(_ id: String) async -> Bool {
        guard let mark = forgotten.marks[id] else { return true }
        do {
            // Before anything waits: a new pairing with the same computer must not meet what this one leaves.
            if let computer = model.computers.first(where: { $0.id == id }), forgotten.names(computer) { try model.remove(id, again: true) }
            try model.clear(id)
            guard let outbox = try await opened() else { return false }
            let isLasting = isKept
            try await outbox.forget(id)
            cleanings += 1
            before?.forgotten(computer: id)
            // The store that stands in goes away with the app; the real one still holds everything.
            guard isLasting else { return false }
            return try forgotten.drop(id, mark)
        } catch {
            log.error("cannot forget the computer yet: \(error, privacy: .public)")
            return false
        }
    }

    private func attach(_ id: String) {
        guard let storage, let outbox, computers[id] == nil, !isForgetting(id), let computer = model.computers.first(where: { $0.id == id }) else { return }
        let screens = ComputerScreens(computer: computer, link: dial(computer), storage: storage.pairing(with: id), outbox: outbox, lists: model.lists) { [weak self] in self?.onNav?($0) }
        computers[id] = screens
        if isRunning { screens.link.start(background: false) }
    }

    private func detach(_ id: String) {
        computers.removeValue(forKey: id)?.end()
    }

    private func follow(_ life: LinkLife) {
        switch life {
        case .attached(let id):
            detach(id)
            attach(id)
        case .detached(let id): detach(id)
        case .removed(let id):
            detach(id)
            before?.forgotten(computer: id)
            forget(id)
        case .started, .foreground:
            isRunning = true
            for computer in computers.values {
                computer.link.start(background: false)
                guard life == .foreground else { continue }
                computer.wait()
                computer.link.retry()
            }
            if life == .foreground { hurry() }
        case .stopped:
            isRunning = false
            for computer in computers.values { computer.link.stop() }
        case .background: saver.save { [storage] in try? await storage?.flush() }
        case .paused(let id): computers[id]?.link.stop()
        case .resumed(let id): if isRunning { computers[id]?.link.start(background: false) }
        case .path(let id, let choice): try? computers[id]?.link.setPath(choice)
        case .network: break
        }
    }

    func retry(_ computer: String) {
        computers[computer]?.link.retry()
        outbox?.retry(computer)
    }
}

private struct MarksUnread: LocalizedError {
    var errorDescription: String? { OutboxWords.marksUnread }
}

/// The computers that this device is to forget, by the time of their pairing. A new pairing of the same computer has another time.
private struct Forgotten {
    private let file: URL
    private(set) var marks: [String: Double] = [:]
    private(set) var isRead = false
    private(set) var isDamaged = false

    init(file: URL) {
        self.file = file
        read()
    }

    /// False while a file is there that cannot be read: it can name any computer.
    @discardableResult
    mutating func read() -> Bool {
        guard !isRead else { return true }
        do {
            marks = try JSONDecoder().decode([String: Double].self, from: Data(contentsOf: file))
            isRead = true
        } catch let error as CocoaError where error.code == .fileReadNoSuchFile {
            isRead = true
        } catch {
            isDamaged = error is DecodingError
        }
        return isRead
    }

    var ids: [String] { Array(marks.keys) }

    func names(_ computer: Computer) -> Bool {
        marks[computer.id].map { abs($0 - computer.pairedAt.timeIntervalSince1970) < 1 } ?? false
    }

    mutating func add(_ computer: Computer) throws {
        guard isRead else { throw CocoaError(.fileReadUnknown) }
        try write(marks.merging([computer.id: computer.pairedAt.timeIntervalSince1970]) { $1 })
    }

    /// False when the computer was paired and forgotten again since `mark`: that removal is still to do.
    mutating func drop(_ id: String, _ mark: Double) throws -> Bool {
        guard marks[id] == mark else { return false }
        try write(marks.filter { $0.key != id })
        return true
    }

    private mutating func write(_ next: [String: Double]) throws {
        try JSONEncoder().encode(next).write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        marks = next
    }
}

@MainActor
private final class Saver {
    private var task = UIBackgroundTaskIdentifier.invalid

    func save(_ work: @escaping @Sendable () async -> Void) {
        guard task == .invalid else { return }
        task = UIApplication.shared.beginBackgroundTask(withName: "client.flush") { MainActor.assumeIsolated { self.end() } }
        Task {
            await work()
            end()
        }
    }

    private func end() {
        UIApplication.shared.endBackgroundTask(task)
        task = .invalid
    }
}

@MainActor
@Observable
final class ComputerScreens {
    let id: String
    let link: any PhoneLink
    private(set) var line: ClientLine?
    private(set) var routes = ClientRoutes()
    /// The line is down for longer than a short break.
    private(set) var isCut = false
    @ObservationIgnored fileprivate let storage: any ClientStorage
    @ObservationIgnored fileprivate let outbox: Outbox
    @ObservationIgnored private var spaces: [String: WorkspaceScreens] = [:]
    @ObservationIgnored private var known: Task<Void, Never>?
    @ObservationIgnored private var watch: UUID?
    @ObservationIgnored fileprivate private(set) var channel: (any CoreChannel)?
    @ObservationIgnored private var keeping: Task<Void, Never>?
    @ObservationIgnored private var grace: Task<Void, Never>?
    @ObservationIgnored private let onNav: (ScreenRef) -> Void

    fileprivate init(computer: Computer, link: any PhoneLink, storage: any ClientStorage, outbox: Outbox, lists: ListCache, onNav: @escaping (ScreenRef) -> Void) {
        self.onNav = onNav
        id = computer.id
        self.link = link
        self.storage = storage
        self.outbox = outbox
        known = Task { [weak self, id] in
            let routes = await ClientRoutes.load(id, from: storage)
            if let self, line == nil { self.routes = routes }
        }
        keeping = Task { [link, id] in
            for await log in Observations({ link.log }).dropFirst() { lists.store(log, Self.attempts(id)) }
        }
        wait()
        watch = link.observe { [weak self] in self?.changed($0) }
    }

    static func attempts(_ computer: String) -> ListCache.Key {
        ListCache.Key(computer: computer, workspace: "", collection: "line-attempts")
    }

    fileprivate func wait() {
        grace?.cancel()
        isCut = false
        guard line == nil else { return }
        grace = Task { [weak self] in
            try? await Task.sleep(for: ComputerConnection.bannerGrace)
            guard !Task.isCancelled else { return }
            self?.isCut = true
        }
    }

    var status: LinkStatus { link.status }

    fileprivate func screens(_ workspace: String) -> WorkspaceScreens {
        if let space = spaces[workspace] { return space }
        let space = WorkspaceScreens(ref: WorkspaceRef(computer: id, workspace: workspace), computer: self)
        spaces[workspace] = space
        if let line { space.join(line, routes.offlineIndexes) }
        return space
    }

    fileprivate func rest(but shown: WorkspaceScreens) {
        for space in spaces.values where space !== shown { space.isShown = false }
    }

    fileprivate func end() {
        link.stop()
        leave()
        known?.cancel()
        for space in spaces.values { space.client.end() }
        grace?.cancel()
        keeping?.cancel()
    }

    func restart(_ plugin: String) async throws {
        _ = try await link.call("plugin.restart", .object(["id": .string(plugin)]))
    }

    private func changed(_ change: Connection.Change) {
        switch change {
        case .joined(let channel, let signedIn): join(channel, signedIn)
        case .left: leave()
        case .revoked: outbox.revoked(id)
        case .unsure: outbox.unsure(id)
        }
    }

    private func leave() {
        for space in spaces.values { space.leave() }
        line?.end()
        line = nil
        channel = nil
        outbox.disconnect(id)
        if !isCut { wait() }
    }

    private func join(_ channel: any CoreChannel, _ signedIn: ClientSignedIn) {
        guard signedIn.computer.id == id else { return log.error("another computer answered") }
        let line = ClientLine(channel: channel, signedIn: signedIn)
        line.onNav = { [onNav] ref, _ in onNav(ref) }
        self.line = line
        self.channel = channel
        wait()
        for space in spaces.values { space.join(line, routes.offlineIndexes) }
        outbox.connect(id, Outbox.Line(channel: channel, local: false))
        known?.cancel()
        known = Task { [weak self, storage] in
            guard let routes = try? await ClientRoutes.ask(line, storage: storage), let self, self.line === line, routes != self.routes else { return }
            self.routes = routes
            for space in spaces.values { space.join(line, routes.offlineIndexes) }
        }
    }
}

@MainActor
@Observable
final class WorkspaceScreens {
    let ref: WorkspaceRef
    let place: ClubmateClient.Place?
    @ObservationIgnored let computer: ComputerScreens
    @ObservationIgnored private(set) var client: ClientWorkspace!
    private var titles: [ScreenRef: String] = [:]
    @ObservationIgnored private var prefetch: Prefetch!
    @ObservationIgnored private var seats: [ObjectIdentifier: Seat] = [:]
    @ObservationIgnored private let sparing: Sparing
    @ObservationIgnored private var indexes: [String] = []
    @ObservationIgnored fileprivate(set) var isShown = false {
        didSet {
            guard isShown != oldValue else { return }
            prefetch.start(isShown && client.line != nil ? indexes : [])
            if !isShown { for seat in seats.values.compactMap(\.seat) where !seat.isVisible { seat.close() } }
        }
    }

    private struct Seat {
        weak var seat: ScreenSeat?
        var used: ContinuousClock.Instant
    }

    fileprivate init(ref: WorkspaceRef, computer: ComputerScreens) {
        self.ref = ref
        self.computer = computer
        let pad = ClientHost.device == .pad
        place = pad ? ClubmateClient.Place(window: "main", storage: computer.storage) : nil
        sparing = Sparing()
        let env = ScreenEnv(idiom: pad ? "pad" : "phone", width: pad ? "regular" : "compact", input: "touch")
        client = ClientWorkspace(ref: ref, env: env, caps: ClientWorkspace.caps(nodes: SDUIKind.versions), storage: computer.storage, queue: computer.outbox) { [weak self] in self?.follow($0, $1) }
        prefetch = Prefetch(client, storage: computer.storage)
        sparing.changed = { [weak self] in self?.prefetch.isAllowed = !$0 }
        if let place { Task { try? await place.show(ref) } }
    }

    fileprivate func join(_ line: ClientLine, _ indexes: [String]) {
        client.connect(line)
        prefetch.isAllowed = !sparing.isOn
        self.indexes = indexes
        prefetch.start(isShown ? indexes : [])
    }

    fileprivate func leave() {
        prefetch.stop()
        client.disconnect()
    }

    var key: WorkspaceKey { WorkspaceKey(computer: ref.computer, workspace: ref.workspace) }

    func title(_ ref: ScreenRef) -> String? { titles[ref] }

    func name(_ ref: ScreenRef, _ title: String?) {
        if let title, !title.isEmpty, titles[ref] != title { titles[ref] = title }
    }

    func use(_ seat: ScreenSeat) {
        seats = seats.filter { $0.value.seat != nil }
        seats[ObjectIdentifier(seat)] = Seat(seat: seat, used: .now)
    }

    func read(_ page: String?) {
        guard let place, place.current != nil else { return }
        place.pop(in: WikiPluginInfo.id, to: 1)
        place.replace(ScreenRef(workspace: ref, route: CompanionKit.ScreenRoute.wikiList), in: WikiPluginInfo.id)
        if let page { place.push(ScreenRef(workspace: ref, route: CompanionKit.ScreenRoute.wikiPage, params: ["page": page]), in: WikiPluginInfo.id) }
    }

    private func follow(_ model: ScreenModel, _ effect: ScreenEffect) {
        seats.values.filter { $0.seat?.shows(model) == true }.max { $0.used < $1.used }?.seat?.follow(effect)
    }
}

@MainActor
private final class Sparing {
    private(set) var isOn = ProcessInfo.processInfo.isLowPowerModeEnabled
    var changed: ((Bool) -> Void)?
    private let monitor = NWPathMonitor()
    private var isConstrained = false
    private var watching: Task<Void, Never>?

    init() {
        monitor.pathUpdateHandler = { [weak self] path in
            let constrained = path.isConstrained
            MainActor.assumeIsolated {
                self?.isConstrained = constrained
                self?.update()
            }
        }
        monitor.start(queue: .main)
        watching = Task { [weak self] in
            for await _ in NotificationCenter.default.notifications(named: .NSProcessInfoPowerStateDidChange).map({ _ in () }) { self?.update() }
        }
    }

    deinit {
        monitor.cancel()
        watching?.cancel()
    }

    private func update() {
        let now = isConstrained || ProcessInfo.processInfo.isLowPowerModeEnabled
        guard now != isOn else { return }
        isOn = now
        changed?(now)
    }
}
