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
    @discardableResult
    func setFront(_ front: Bool) -> Task<Void, Never>
    func retry()
    func setPath(_ choice: PathChoice) throws
    func makeCheck(probe: (any NetworkProbe)?) -> ConnectionCheck
    var pathChoices: [PathChoice] { get }
    var words: LinkFailure.Words? { get }
    func setConfirmationHandler(_ handler: CoreLine.ConfirmationHandler?)
    /// Waits until the calls on the line have their answers.
    func settle() async
    /// Who proves the line for the queue. Nil while the pairing is not verified.
    func trust(_ computer: String, device: DeviceIdentity, in store: ComputerStore) -> QueueTrust?
}

extension Connection: PhoneLink {
    func trust(_ computer: String, device: DeviceIdentity, in store: ComputerStore) -> QueueTrust? {
        .verified(computer, device: device.id, in: store)
    }
}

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
    private(set) var outbox: Outbox? {
        didSet {
            // A message goes through the queue, and its answer comes here also when its page has closed.
            outbox?.onSettled = { [weak self] action, answer in
                guard answer.ok, let key = answer.answeredKey else { return }
                self?.model.connection(action.computer)?.acceptedAnswer(key: key, workspace: action.act.workspace)
            }
        }
    }
    private(set) var before: BeforeUpdate?
    /// Why no computer has its line yet: what this device keeps cannot be read.
    private(set) var unread: String?
    var trouble: Trouble?
    /// Sessions whose start is in the queue and that the computer did not make yet.
    private(set) var starting: Set<String> = []
    @ObservationIgnored var onNav: ((ScreenRef) -> Void)?
    /// Speech goes over the line, and a new line would lose it.
    @ObservationIgnored var isTalking: @MainActor () -> Bool = { false }
    @ObservationIgnored private var withdrawal: Task<Void, Never>?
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
    @ObservationIgnored private var isFront = false
    @ObservationIgnored private var saidNotKept = false
    @ObservationIgnored private let saver = Saver()
    @ObservationIgnored private var forgotten: Forgotten
    @ObservationIgnored private var cleaning: Set<String> = []
    @ObservationIgnored private var cleanings = 0
    @ObservationIgnored private let approvals = Approvals()
    @ObservationIgnored private let approvalWindow = ApprovalWindow()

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
                app: ClientApp(build: Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "", caps: [ClientProtocol.nav]), policy: policy,
                log: lists.load(ComputerScreens.attempts(computer.id), as: ConnectionLog.self) ?? ConnectionLog()
            )
        }
        trouble = kept.map { $0.setAside.map(Trouble.init(setAside:)) } ?? .notKept
        model.isHeld = { [weak self] in self?.isForgetting($0) ?? false }
        model.willPair = { [weak self] in if self?.forgotten.isRead == false { throw MarksUnread() } }
        model.willReplace = { [weak self] in try await self?.willReplace($0, isRevoked: $1) ?? {} }
        model.willForget = { [weak self] in try self?.willForget($0) }
        model.line = { [weak self] in self?.computers[$0]?.channel }
        model.lineStatus = { [weak self] in self?.computers[$0].flatMap { $0.isCut || $0.line != nil || $0.status.state.isClosed ? $0.status : nil } }
        model.life = { [weak self] in self?.follow($0) }
        Task { await open() }
    }

    static var device: LinkDevice { UIDevice.current.userInterfaceIdiom == .pad ? .pad : .phone }

    func hasDraftText(_ ref: ScreenRef) async -> Bool {
        guard let storage else { return true }
        do {
            return LaunchRule.hasInput(try await storage.draft(ref))
        } catch {
            return true
        }
    }

    /// The page of a new session opens when the queue has its first message. A refused start takes it back and says why; the message stays in the queue.
    func start(_ session: String, by action: ClubmateClient.QueuedAction, refused: @escaping @MainActor () -> Void) {
        guard let outbox else { return }
        starting.insert(session)
        Task {
            let made = await outbox.delivered(action)
            if !made { refused() }
            starting.remove(session)
            guard !made, let answer = outbox.entries(of: action.computer).first(where: { $0.id == action.id })?.answer else { return }
            trouble = Trouble(title: "The session did not start", text: answer.message ?? "")
        }
    }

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
            unread = OutboxWords.marksUnread
            return false
        }
        for id in forgotten.ids { forget(id) }
        for computer in model.computers { model.released(computer.id) }
        let attaching = Task { await until { await attachAll() } }
        await until { [model] in model.queue.open() }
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

    func reportFiles(_ computer: String) -> [ReportFile] {
        var files: [ReportFile] = []
        if let link = computers[computer]?.link { files.append(ReportFile(name: "phone/line.log", data: Data(link.log.text.utf8))) }
        if let queue = outbox?.entries(of: computer), !queue.isEmpty, let data = try? JSONEncoder().encode(queue) {
            files.append(ReportFile(name: "phone/queue.json", data: data, checked: false, note: ProblemReport.outboxNote))
        }
        return files
    }

    func unsent(of computer: String) async -> Int {
        let old = model.queue.old.count { $0["computer"]?.stringValue == computer }
        return old + ((try? await storage?.unsent(of: computer))?.count ?? 0)
    }

    private func attachAll() async -> Bool {
        do {
            if storage == nil, let kept = Self.kept(in: folder) {
                storage = kept
                isKept = true
            }
            guard try await opened() != nil else {
                unread = OutboxWords.notKept
                return false
            }
        } catch {
            log.error("cannot read the queue: \(error, privacy: .public)")
            unread = error.localizedDescription
            if !saidNotKept { (trouble, saidNotKept) = (.notKept, true) }
            return false
        }
        unread = nil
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
            try await model.queue.cleanDismissed(in: storage)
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
            if let computer = model.computers.first(where: { $0.id == id }), forgotten.names(computer) { try await model.remove(id, again: true) }
            try model.clear(id)
            guard let outbox = try await opened() else { return false }
            let isLasting = isKept
            try await outbox.forget(id)
            if let storage { try await model.queue.cleanDismissed(in: storage) }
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
        let screens = ComputerScreens(computer: computer, link: dial(computer), storage: storage.pairing(with: id), outbox: outbox, lists: model.lists)
        model.connection(id)?.boardCount = { [weak screens] in screens?.countBoards($0) }
        screens.connection = model.connection(id)
        screens.onNav = { [weak self] in self?.onNav?($0) }
        screens.onCatalog = { [weak connection = model.connection(id)] in
            connection?.received($0, commands: $1[""]?.map(\.id) ?? [], sections: $2[""] ?? [], workspaces: $3, catalogs: ComputerScreens.catalogs($1, $2))
        }
        screens.onLeave = { [weak connection = model.connection(id)] in connection?.disconnected(revoked: $0) }
        screens.onJoin = { [model] in model.joined(id) }
        screens.onPluginChange = { [model] in model.reloadImages(of: id) }
        screens.onEvent = { [weak self, model] event in
            // In the background the Mac pushes: a notice from the line would come a second time.
            if event.topic != Topic.notifyPosted || self?.isFront == true { model.heard(event, from: id) }
        }
        screens.trust = { [link = screens.link, store = model.store, device = model.device] in link.trust(id, device: device, in: store) }
        computers[id] = screens
        screens.link.setFront(isFront)
        takeApprovals(screens)
        if isRunning { screens.link.start(background: false) }
    }

    /// The computer sends a command for approval only to a line that says it can show one: the app is in front.
    /// Each change makes a new line, so nothing is done when nothing changes.
    private func takeApprovals(_ screens: ComputerScreens) {
        guard screens.takesApprovals != isFront else { return }
        screens.takesApprovals = isFront
        guard isFront else { return screens.link.setConfirmationHandler(nil) }
        screens.link.setConfirmationHandler { [weak self, id = screens.id] in
            guard let self else { throw AdmissionProblem.pending }
            return try await approve($0, from: id)
        }
    }

    /// The line first ends its work. Until then `approve` refuses every new question.
    private func withdrawApprovals() {
        withdrawal?.cancel()
        withdrawal = Task { [weak self, isTalking] in
            for await talking in Observations({ isTalking() }) where !talking { break }
            guard !Task.isCancelled, let self else { return }
            for computer in computers.values {
                Task {
                    await computer.link.settle()
                    if !self.isFront, !isTalking() { self.takeApprovals(computer) }
                }
            }
        }
    }

    private func approve(_ params: JSONValue, from id: String) async throws -> Bool {
        guard isFront, let computer = model.connection(id)?.computer else { throw AdmissionProblem.pending }
        let approval = try Approval(params, from: ComputerInfo(id: id, name: computer.name))
        guard approvalWindow.show(approvals) else { throw AdmissionProblem.pending }
        return try await approvals.ask(approval)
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
            if life == .foreground {
                isFront = true
                withdrawal?.cancel()
            }
            for computer in computers.values {
                if life == .foreground { takeApprovals(computer) }
                // Each refused try counts for all devices behind one public address, so only the user tries again.
                if case .revoked = computer.link.status.state { continue }
                computer.link.start(background: false)
                guard life == .foreground else { continue }
                computer.link.setFront(true)
                computer.wait()
                computer.link.retry()
            }
            if life == .foreground { hurry() }
        case .stopped:
            isRunning = false
            for computer in computers.values {
                computer.link.stop()
                takeApprovals(computer)
            }
        case .background:
            isFront = false
            for computer in computers.values { computer.lastNotice = nil }
            let told = computers.values.map { $0.link.setFront(false) }
            withdrawApprovals()
            saver.save { [storage] in
                for task in told { await task.value }
                try? await storage?.flush()
            }
        case .paused(let id): computers[id]?.link.stop()
        case .resumed(let id): if isRunning { computers[id]?.link.start(background: false) }
        case .path(let id, let choice): try? computers[id]?.link.setPath(choice)
        case .network: break
        }
    }

    func retry(_ computer: String) {
        if computers[computer] == nil { hurry() }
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
    @ObservationIgnored fileprivate weak var connection: ComputerConnection?
    let id: String
    let link: any PhoneLink
    @ObservationIgnored fileprivate var takesApprovals = false
    private(set) var line: ClientLine?
    private(set) var routes = RouteBook() {
        didSet { for (workspace, space) in spaces { space.client.routes = routes[workspace] } }
    }
    /// The line is down for longer than a short break.
    private(set) var isCut = false
    @ObservationIgnored fileprivate let storage: any ClientStorage
    @ObservationIgnored fileprivate let outbox: Outbox
    @ObservationIgnored private var spaces: [String: WorkspaceScreens] = [:]
    @ObservationIgnored fileprivate let parts = TreeParts()
    @ObservationIgnored private var known: Task<Void, Never>?
    @ObservationIgnored private var watch: UUID?
    @ObservationIgnored fileprivate var trust: @MainActor () -> QueueTrust? = { nil }
    @ObservationIgnored fileprivate private(set) var channel: (any CoreChannel)?
    @ObservationIgnored private var keeping: Task<Void, Never>?
    @ObservationIgnored private var grace: Task<Void, Never>?
    @ObservationIgnored fileprivate var onNav: ((ScreenRef) -> Void)?
    fileprivate static func catalogs(_ commands: [String: [CommandID]], _ sections: [String: [SectionInfo]]) -> [String: ComputerConnection.Catalog] {
        Dictionary(uniqueKeysWithValues: commands.filter { !$0.key.isEmpty }.map { place, rows in
            (place, .init(commands: rows.map(\.id), sections: sections[place] ?? []))
        })
    }

    fileprivate struct CommandID: Decodable, Sendable { let id: String }
    @ObservationIgnored private var commands = PlacedCatalog<CommandID>("command.list")
    @ObservationIgnored private var sections = PlacedCatalog<SectionInfo>("ui.sections")
    @ObservationIgnored private var screensCatalog = PlacedCatalog<ClientRoutes.Route>("ui.screens")
    @ObservationIgnored private var catalog: Task<Void, Never>?
    @ObservationIgnored private var catalogAgain = false
    @ObservationIgnored fileprivate var onCatalog: ((ClientSignedIn, [String: [CommandID]], [String: [SectionInfo]], [Workspace]) -> Void)?
    @ObservationIgnored fileprivate var onLeave: ((Bool) -> Void)?
    @ObservationIgnored fileprivate var onJoin: (() -> Void)?
    @ObservationIgnored fileprivate var onEvent: ((BusEvent) -> Void)?
    @ObservationIgnored fileprivate var onPluginChange: (() -> Void)?
    /// The place of the last notice while the app stayed in front: after a cut it asks for those that it missed.
    @ObservationIgnored fileprivate var lastNotice: Int?

    private static let workspaceTopics = ["workspace.created", "workspace.updated", "workspace.deleted"]
    private static let topics = [ComputerConnection.identityTopic, ComputerConnection.voiceSettingsTopic, ComputerConnection.awakeTopic, ComputerConnection.usageTopic, VoiceSession.changedTopic, VoiceMode.conversationTopic]

    fileprivate init(computer: Computer, link: any PhoneLink, storage: any ClientStorage, outbox: Outbox, lists: ListCache) {
        id = computer.id
        self.link = link
        self.storage = storage
        self.outbox = outbox
        known = Task { [weak self, id] in
            let routes = await RouteBook.load(id, from: storage)
            if !Task.isCancelled, let self, line == nil { self.routes = routes }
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

    func has(_ route: String, in workspace: String) -> Bool { routes[workspace].contains(route) }

    func screens(for route: String, in workspace: String?) -> WorkspaceScreens? {
        if routes[workspace ?? ""].isApp(route) { return screens("") }
        return workspace.map(screens)
    }

    fileprivate func screens(_ workspace: String) -> WorkspaceScreens {
        if let space = spaces[workspace] { return space }
        let space = WorkspaceScreens(ref: WorkspaceRef(computer: id, workspace: workspace), computer: self)
        spaces[workspace] = space
        if let line { space.join(line, routes[workspace].offlineIndexes) }
        return space
    }

    fileprivate func hasFactory(_ workspace: String) -> Bool { factories.contains(sections.items[workspace] == nil ? "" : workspace) }

    private var factories: Set<String> = [] {
        didSet { for space in spaces.values { space.watchBoards() } }
    }

    fileprivate func countBoards(_ workspace: String) -> Int? { spaces[workspace]?.boards }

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
        case .revoked: onLeave?(true); outbox.revoked(id)
        case .unsure: outbox.unsure(id)
        }
    }

    private func heard(_ event: BusEvent) {
        if Self.workspaceTopics.contains(event.topic) { return reloadCatalog() }
        if event.topic == Topic.notifyPosted { lastNotice = event.seq }
        onEvent?(event)
    }

    /// The queue opens only on a line that proved its computer and named its workspaces. A change of the workspaces or a new line needs that again.
    private func admitted(_ line: ClientLine, _ channel: any CoreChannel) async throws -> JSONValue {
        guard (try? line.admission(for: WorkspaceRef(computer: id, workspace: ""))) != nil else {
            return try await outbox.connect(id, client: line, trust: trust)
        }
        return try await channel.call("workspace.list", .object([:]))
    }

    private func reloadCatalog() {
        guard let line, let channel else { return }
        // A plugin can change twice during one read. Recheck with the new
        // tags instead of discarding the first response and fetching it again.
        if catalog != nil {
            catalogAgain = true
            return
        }
        catalogAgain = false
        catalog = Task { [weak self, commands, sections, screensCatalog] in
            do {
                guard let list = try await self?.admitted(line, channel) else { return }
                let spaces = try list.decode([Workspace].self)
                let places = line.signedIn.subject.isOwner ? [] : spaces.map(\.id)
                async let screens = screensCatalog.refreshed(over: channel, in: places)
                let commands = try await commands.refreshed(over: channel, in: places)
                let sections = try await sections.refreshed(over: channel, in: places)
                let updated = try await screens
                guard !Task.isCancelled, let self, self.line === line else { return }
                let routes = RouteBook(updated)
                if routes != self.routes || self.screensCatalog.items.isEmpty {
                    try await RouteBook.save(updated, for: self.id, in: self.storage)
                    guard !Task.isCancelled, self.line === line else { return }
                }
                if routes != self.routes {
                    self.routes = routes
                    for (workspace, space) in self.spaces { space.join(line, routes[workspace].offlineIndexes) }
                }
                self.screensCatalog = updated
                self.commands = commands
                self.sections = sections
                self.factories = Set(sections.items.filter { $0.value.contains { $0.id == FactoryPluginInfo.id } }.keys)
                self.onCatalog?(line.signedIn, commands.items, sections.items, spaces)
            } catch {
                guard !Task.isCancelled, self?.line === line else { return }
                try? await Task.sleep(for: .seconds(2))
                guard !Task.isCancelled, self?.line === line else { return }
                self?.catalogAgain = true
            }
            guard !Task.isCancelled, let self, self.line === line else { return }
            self.catalog = nil
            if self.catalogAgain { self.reloadCatalog() }
        }
    }

    private func leave() {
        onLeave?(false)
        catalog?.cancel()
        catalog = nil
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
        line.onNav = { [weak self] ref, _ in self?.onNav?(ref) }
        line.onEvent = { [weak self] in self?.heard($0) }
        catalog?.cancel()
        catalog = nil
        self.line = line
        self.channel = channel
        wait()
        line.onPluginChange = { [weak self] in
            self?.reloadCatalog()
            self?.onPluginChange?()
        }
        Task { [weak self, lastNotice] in
            for topic in Self.workspaceTopics { await line.listen(to: topic) }
            guard self?.line === line else { return }
            self?.reloadCatalog()
            await line.listen(to: Topic.notifyPosted, after: lastNotice)
            for topic in Self.topics { await line.listen(to: topic) }
        }
        onJoin?()
        for (workspace, space) in spaces { space.join(line, routes[workspace].offlineIndexes) }
        known?.cancel()
    }
}

@MainActor
@Observable
final class WorkspaceScreens {
    func answered(_ targets: [String]) async -> Bool {
        guard !targets.isEmpty, let channel = computer.channel else { return false }
        let args = JSONValue.object(["targets": .array(targets.map(JSONValue.string))])
        let result = try? await channel.command("agents.answer-status", workspace: ref.workspace, args: args)
        return result?["answered"]?.boolValue == true
    }

    let ref: WorkspaceRef
    let place: ClubmateClient.Place?
    @ObservationIgnored let computer: ComputerScreens
    var routes: ClientRoutes { computer.routes[ref.workspace] }
    @ObservationIgnored private(set) var client: ClientWorkspace!
    private var titles: [ScreenRef: String] = [:]
    /// The wiki pages that the user deleted on this device since the app started.
    @ObservationIgnored private(set) var deletedPages: Set<String> = []
    @ObservationIgnored private var prefetch: Prefetch!
    @ObservationIgnored private var seats: [ObjectIdentifier: Seat] = [:]
    @ObservationIgnored private let sparing: Sparing
    @ObservationIgnored private var indexes: [String] = []
    @ObservationIgnored fileprivate(set) var isShown = false {
        didSet {
            guard isShown != oldValue else { return }
            watchBoards()
            prefetch.start(isShown && client.line != nil ? indexes : [])
            if !isShown { for seat in seats.values.compactMap(\.seat) where !seat.isVisible { seat.close() } }
        }
    }

    func hasDraft(_ page: ScreenRef) async -> Bool {
        (try? await computer.storage.draft(page))?["fields"]?.objectValue?.isEmpty == false
    }

    private var home: ScreenModel?
    fileprivate var boards: Int? { home?.tree.flatMap(CompanionTab.boardCount) }

    // Keep the list live even when its last board disappeared and the tab is hidden.
    fileprivate func watchBoards() {
        let needed = isShown && computer.hasFactory(ref.workspace)
        guard needed != (home != nil) else { return }
        if let home {
            client.close(home.ref)
            self.home = nil
        } else {
            home = client.open(ScreenRef(workspace: ref, route: CompanionKit.ScreenRoute.factoryHome))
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
        place = pad && !ref.workspace.isEmpty ? ClubmateClient.Place(window: "main", storage: computer.storage) : nil
        sparing = Sparing()
        let env = ScreenEnv(idiom: pad ? "pad" : "phone", width: pad ? "regular" : "compact", input: "touch")
        client = ClientWorkspace(ref: ref, env: env, caps: ClientWorkspace.caps(nodes: SDUIKind.versions), storage: computer.storage, queue: computer.outbox, parts: computer.parts) { [weak self] in self?.follow($0, $1) }
        client.routes = computer.routes[ref.workspace]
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

    private var sessionList: PhoneSessions? {
        let pages = seats.values.compactMap { $0.seat?.drawn }
        return pages.first { $0.behaves.layout == .sessions }?.tree?.node("sessions").map(PhoneSessions.init)
    }

    /// The list has only the first hundred open sessions: an open one below them can be absent.
    func isOpen(_ session: String) -> Bool {
        guard let list = sessionList else { return false }
        return sessionIDs.contains(session) || list.groups.contains { $0.key == "mine" && $0.part != nil }
    }

    /// The open sessions in the order of the list.
    var sessionIDs: [String] {
        guard let list = sessionList else { return [] }
        var ids: [String] = []
        var seen = Set<String>()
        func collect(_ row: SDUITreeItem) {
            if case .session(let id) = PhoneSessions.destination(row.target), seen.insert(id).inserted { ids.append(id) }
            for child in row.children { collect(child) }
        }
        for group in list.groups where !["closed", "older", "service"].contains(group.key) {
            for row in list.roots(group) { collect(row) }
        }
        return ids
    }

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
        // A successful reply can arrive after the chat seat has closed.
        if case .acted(_, let answer) = effect, let key = answer.answeredKey {
            computer.connection?.acceptedAnswer(key: key, workspace: ref.workspace)
        } else if case .acted(let press, _) = effect, let target = ScreenPress.chatAnswer(press.node, press.action) {
            // Ask in a doc ends the question in the chat, but the person still has to answer.
            computer.connection?.acceptedAnswer(target, workspace: ref.workspace, done: press.action != "elicitationOpen")
        } else if case .acted(let press, _) = effect, press.action == "delete", let page = Destination(model.ref).wikiPage {
            deletedPages.insert(page)
        }
        seats.values.filter { $0.seat?.shows(model) == true }.max { $0.used < $1.used }?.seat?.follow(effect)
    }
}

private extension ScreenActed {
    /// What the action answered: the key of its row in the Inbox.
    var answeredKey: String? { current?["answered"]?["key"]?.stringValue }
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
