import Foundation
import Observation

public enum LinkLife: Sendable, Equatable {
    case attached(String), detached(String), removed(String), started, stopped, foreground, background, network
    case path(String, PathChoice)
    /// A new pairing with a computer that is paired: its line is closed until the end of it.
    case paused(String), resumed(String)
}

@MainActor
@Observable
public final class CompanionModel {
    public private(set) var computers: [Computer] = []
    public private(set) var connections: [String: ComputerConnection] = [:]
    public var inbox = Inbox()
    @ObservationIgnored public let queue: ActionQueue
    @ObservationIgnored public let hold = AnswerHold()
    @ObservationIgnored public let lists: ListCache
    @ObservationIgnored public let transcripts: TranscriptCache
    /// Keeps the wish to forget before anything goes, so a stop in between is finished at the next start.
    @ObservationIgnored public var willForget: (@MainActor (Computer) throws -> Void)?
    /// True while the work of a forgotten computer may still be on the disk: nothing is asked of that computer or sent to it.
    @ObservationIgnored public var isHeld: (@MainActor (String) -> Bool)? {
        didSet {
            for (id, connection) in connections {
                if isHeld?(id) == true { lists.close(computer: id) }
                connection.recall()
            }
        }
    }
    /// Refuses a pairing that could not be told from a forgotten one.
    @ObservationIgnored public var willPair: (@MainActor () throws -> Void)?
    /// Work made under an access that was revoked, or that nobody can check, must not go out by itself after a new pairing. It fails at once when that cannot be kept; the work that it gives back runs before the new pairing takes the place.
    @ObservationIgnored public var willReplace: (@MainActor (String, _ isRevoked: Bool) async throws -> @MainActor () async throws -> Void)?
    @ObservationIgnored public var posted: (@MainActor (InboxItem) -> Void)?
    @ObservationIgnored public var withdrawn: (@MainActor ([String]) -> Void)?
    @ObservationIgnored public var life: (@MainActor (LinkLife) -> Void)?
    @ObservationIgnored public var received: (@MainActor (String, ConnectionSignal) -> Void)?

    @ObservationIgnored public let device: DeviceIdentity
    @ObservationIgnored public let policy: HostPolicy
    @ObservationIgnored public let store: ComputerStore
    @ObservationIgnored private let transport: any HTTPTransport
    @ObservationIgnored private var wentBackground = false
    @ObservationIgnored private var isStarted = false
    @ObservationIgnored let cursors: UserDefaults?
    @ObservationIgnored let folds: UserDefaults?
    @ObservationIgnored let sleep: @Sendable (Duration) async throws -> Void
    @ObservationIgnored private let bannerGrace: Duration
    @ObservationIgnored private var agents: [String: AgentsStore] = [:]
    @ObservationIgnored private var backlogs: [String: BacklogStore] = [:]
    @ObservationIgnored var captures: [String: CaptureSender] = [:]
    @ObservationIgnored private var docsLists: [String: DocsListStore] = [:]
    @ObservationIgnored private var observers: [String: UUID] = [:]
    @ObservationIgnored private var lastSignal = ContinuousClock.now
    @ObservationIgnored private var receiving = 0
    @ObservationIgnored private var pairing: [String: Int] = [:]
    @ObservationIgnored private var attempts = 0
    @ObservationIgnored private var settling: Set<String> = []
    @ObservationIgnored private var resolvedAt: [String: Int] = [:]
    @ObservationIgnored private var retrying: [String: Task<Void, Never>] = [:]
    @ObservationIgnored public private(set) var pushToken: PushToken?

    public init(store: ComputerStore, transport: any HTTPTransport, device: DeviceIdentity, policy: HostPolicy = .tailnet, cursors: UserDefaults? = nil, folds: UserDefaults? = nil, queueFile: URL? = nil, reportsDir: URL? = nil, listsDir: URL? = nil, sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }, bannerGrace: Duration = ComputerConnection.bannerGrace, now: @escaping @MainActor () -> Date = { Date.now }) {
        self.bannerGrace = bannerGrace
        queue = ActionQueue(file: queueFile, reports: reportsDir, now: now)
        lists = ListCache(dir: listsDir)
        transcripts = TranscriptCache(lists: lists)
        self.store = store
        self.transport = transport
        self.device = device
        self.policy = policy
        self.cursors = cursors
        self.folds = folds
        self.sleep = sleep
        computers = store.computers
        for computer in computers {
            attach(computer)
        }
        queue.isHeld = { [weak self] in self?.holds($0) ?? false }
        queue.onLanded = { [weak self] landed in
            let key = landed.item.computer + "|" + landed.item.workspace
            self?.agents[key]?.landed(landed)
            if landed.item.isCaptured { self?.captures[key]?.landed(landed) }
        }
        queue.onCancelled = { [weak self] item in
            if item.isCaptured { self?.capture(computer: item.computer, workspace: item.workspace)?.cancelled(item) }
        }
        queue.onFailed = { [weak self] item in
            if item.isCaptured { self?.captures[CaptureSender.key(item.computer, item.workspace)]?.adopt() }
        }
        queue.onEvent = { [weak self] item, line in
            self?.connections[item.computer]?.note(.outbox, line)
        }
    }

    /// The pairings could not be read at the start. True when they are here.
    public func load() -> Bool {
        guard store.read() else { return false }
        for computer in store.computers where connections[computer.id] == nil {
            attach(computer)
            if isStarted { connections[computer.id]?.start() }
        }
        if computers != store.computers { computers = store.computers }
        if isStarted { settleReplaced() }
        return true
    }

    public func start() {
        isStarted = true
        for connection in connections.values {
            connection.start()
        }
        life?(.started)
        settleReplaced()
    }

    /// The old queue could be read at last.
    public func openedQueue() {
        for connection in connections.values where connection.state == .online {
            queue.reconnected(computer: connection.computer.id)
            flushQueue(connection)
        }
        giveBack()
    }

    /// The app stopped between an Undo and the return of the text.
    private func giveBack() {
        for item in queue.returned where !holds(item.computer) {
            guard let sender = capture(computer: item.computer, workspace: item.workspace) else { continue }
            sender.returned(item)
            queue.gaveBack(item.id)
        }
    }

    public func enteredBackground() {
        wentBackground = true
        life?(.background)
    }

    public func reconnectAll() {
        let opened = wentBackground
        wentBackground = false
        isStarted = true
        for connection in connections.values {
            connection.background = false
            if opened { connection.restartBannerGrace() }
            connection.reconnectNow()
        }
        life?(.foreground)
        settleReplaced()
    }

    public func networkReturned() {
        for connection in connections.values {
            connection.networkReturned()
        }
        life?(.network)
    }

    public func disconnectAll() {
        isStarted = false
        for connection in connections.values {
            connection.stop()
        }
        life?(.stopped)
    }

    public func registered(_ token: PushToken) {
        guard token != pushToken else { return }
        pushToken = token
        for connection in connections.values where connection.state == .online {
            Task { await connection.sendPushToken(token) }
        }
    }

    public func catchUp(quiet: Duration = .seconds(2), timeout: Duration = .seconds(20)) async {
        for connection in connections.values {
            connection.stop()
            connection.start(background: true)
        }
        settleReplaced()
        lastSignal = .now
        let deadline = ContinuousClock.now + timeout
        while ContinuousClock.now < deadline, !Task.isCancelled {
            let settled = connections.values.allSatisfy { $0.state == .online || $0.state == .unauthorized || holds($0.computer.id) }
            if settled, receiving == 0, ContinuousClock.now - lastSignal >= quiet { return }
            try? await Task.sleep(for: .milliseconds(50))
        }
    }

    public func connection(_ id: String) -> ComputerConnection? {
        connections[id]
    }

    /// One at a time for each Mac: the later answer would not tell whose token the Mac holds.
    public func pair(_ link: PairingLink) async throws -> Computer {
        try willPair?()
        guard store.isRead else { throw NotSaved() }
        let id = link.computerID
        guard pairing[id] == nil else { throw RemoteError.pairingFailed("\(link.computerName) is being paired already. Wait until that ends.") }
        attempts += 1
        let attempt = attempts
        pairing[id] = attempt
        do {
            let computer = try await replace(link, attempt)
            pairing[id] = nil
            return computer
        } catch {
            guard pairing[id] == attempt else {
                // The end of this one says nothing about a newer pairing with the same Mac.
                throw pairing[id] != nil || connections[id] != nil ? CancellationError() : Self.forgotten(link)
            }
            pairing[id] = nil
            resume(id)
            throw error
        }
    }

    private static func forgotten(_ link: PairingLink) -> RemoteError {
        .pairingFailed("\(link.computerName) was forgotten meanwhile. Show a new pairing code on the Mac and scan it again.")
    }

    /// Forget takes the place of a pairing away: what comes back from a wait then changes nothing any more.
    private func replace(_ link: PairingLink, _ attempt: Int) async throws -> Computer {
        let id = link.computerID
        func own() throws {
            guard pairing[id] == attempt else { throw CancellationError() }
        }
        // Work can be left with no pairing: its file can be damaged or gone. Only a Mac that still takes the old token proves that the work may go out.
        let asked = connections[id]
        var access = await asked?.access() ?? .unknown
        try own()
        let doubt = try await willReplace?(id, false)
        try own()
        if access == .revoked {
            let refuse = try await willReplace?(id, true)
            try own()
            try await refuse?()
            try own()
        }
        let old = connections[id]
        if old !== asked || access == .valid && old?.revokedBy == .unauthorized { access = .unknown }
        // From the request on, the Mac can refuse the old token because of it: the old lines are closed before and decide nothing more.
        var before: Replacing?
        if let old {
            do { before = try store.openReplacing(id) } catch { throw NotSaved() }
            old.stop()
            if isStarted { old.start() }
            life?(.paused(id))
        }
        let result: PairResult
        do {
            result = try await RemoteClient.pair(link, device: device, transport: transport, policy: policy)
        } catch let failure as PairFailure {
            try own()
            if failure.isUnchanged { try? store.putBack(before, for: id) }
            throw failure.cause
        }
        try own()
        guard connections[id] === old else { throw Self.forgotten(link) }
        if access == .unknown { try await doubt?() }
        try own()
        guard connections[id] === old else { throw Self.forgotten(link) }
        var computer = result.computer
        if let existing = computers.first(where: { $0.id == computer.id }) { computer.path = existing.path }
        try store.save(computer, token: result.token, relayTicket: result.relayTicket)
        computers = store.computers
        detach(computer.id)
        life?(.detached(computer.id))
        attach(computer)
        connections[computer.id]?.start()
        life?(.attached(computer.id))
        sendMacs(excluding: computer.id)
        return computer
    }

    /// The end of a pairing that gave nothing. When the token can be replaced all the same, the waiting work asks, on the disk, before a line of this Mac starts.
    private func resume(_ id: String) {
        guard pairing[id] == nil, !settling.contains(id) else { return }
        guard store.replacing(id)?.isOpen == true else {
            released(id)
            life?(.resumed(id))
            return
        }
        settling.insert(id)
        Task {
            var wait = Duration.seconds(1)
            while await !settle(id) {
                try? await sleep(wait)
                wait = min(wait * 2, .seconds(30))
            }
            settling.remove(id)
            resume(id)
        }
    }

    private func settle(_ id: String) async -> Bool {
        guard pairing[id] == nil else { return false }
        guard let mark = store.replacing(id), mark.isOpen else { return true }
        // A pairing that began meanwhile has a mark of its own, and none is left after a good one or after Forget.
        func isPresent() -> Bool { pairing[id] == nil && store.replacing(id) == mark }
        do {
            let doubt = try await willReplace?(id, false)
            guard isPresent() else { return false }
            try await doubt?()
            guard isPresent() else { return false }
            try store.closeReplacing(id)
            return true
        } catch {
            return false
        }
    }

    /// The app stopped in the middle of a pairing.
    private func settleReplaced() {
        for computer in store.computers where store.replacing(computer.id)?.isOpen == true { resume(computer.id) }
    }

    private func holds(_ id: String) -> Bool {
        isHeld?(id) == true || store.replacing(id)?.isOpen == true
    }

    /// `again` ends an earlier Forget: a pairing that began after that one goes on.
    public func remove(_ id: String, again: Bool = false) throws {
        // When this fails nothing is forgotten, and a pairing goes on too.
        if let computer = computers.first(where: { $0.id == id }) { try willForget?(computer) }
        if !again { pairing[id] = nil }
        if let connection = connections[id] {
            Task { await connection.leave() }
        }
        for (key, sender) in captures where CaptureSender.belongs(key, to: id) { sender.end() }
        detach(id, forgotten: true)
        life?(.removed(id))
        let left = Result { try clear(id) }
        inbox.remove(computer: id)
        sendMacs(excluding: nil)
        if willForget == nil { try left.get() }
    }

    /// Removes a forgotten computer from the disk. It can run again until it ends well: a new pairing with the same computer and the work made since stay.
    public func clear(_ id: String) throws {
        let next = connections[id] == nil ? nil : computers.first { $0.id == id }
        if next == nil {
            // Before the pairing goes: while it is there, a stop in between leads back to here.
            forgetCaptures(computer: id)
            Task { [transcripts] in await transcripts.forget(computer: id) }
            cursors?.removeObject(forKey: Self.cursorKey(id))
            FoldList.forget(prefix: AgentsStore.foldsKey(computer: id), in: folds)
        }
        let steps: [() throws -> Void] = [
            { [self] in try queue.forget(computer: id, since: next?.pairedAt) },
            { [self] in try lists.forget(computer: id) },
            { [self] in if next == nil { try store.remove(id) } },
        ]
        let ends = steps.map { step in Result { try step() } }
        computers = store.computers
        if next != nil, isHeld?(id) != true { lists.allow(computer: id) }
        for end in ends { try end.get() }
    }

    /// Nothing of a forgotten pairing with this computer is left: the present one may start, and the old queue goes out again.
    public func released(_ id: String) {
        guard !holds(id), let connection = connections[id] else { return }
        lists.allow(computer: id)
        connection.release()
        giveBack()
        if connection.state == .online { flushQueue(connection) }
    }

    public var claudeAccounts: ClaudeAccounts {
        ClaudeAccounts(connections.values.compactMap { connection in
            connection.usage.map { UsageReport(computer: connection.computer.id, mac: connection.computer.name, usage: $0) }
        })
    }

    public var namesMacs: Bool {
        computers.count > 1
    }

    public func tag(_ computer: String) -> MacTag? {
        guard namesMacs else { return nil }
        return (connections[computer]?.computer ?? computers.first { $0.id == computer })?.tag
    }

    public func macs(excluding id: String?) -> [MacTag] {
        computers.filter { $0.id != id }.map { (connections[$0.id]?.computer ?? $0).tag }
    }

    public func setColour(_ colour: MacColour, computer: String) async throws {
        guard let connection = connections[computer] else { return }
        identified(try await connection.setColour(colour))
    }

    public func setName(_ name: String, computer: String) async throws {
        guard let connection = connections[computer] else { return }
        identified(try await connection.setName(name))
    }

    private func identified(_ computer: Computer) {
        let before = computers.first { $0.id == computer.id }?.tag
        try? store.identify(computer.id, as: ComputerInfo(id: computer.id, name: computer.name, colour: computer.colour, model: computer.model))
        computers = store.computers
        if computers.first(where: { $0.id == computer.id })?.tag != before { sendMacs(excluding: computer.id) }
    }

    public func setPath(_ path: PathChoice, computer id: String) throws {
        try store.setPath(path, for: id)
        computers = store.computers
        connections[id]?.setPath(path)
        life?(.path(id, path))
    }

    private func tunnelChanged(_ tunnel: RelayRoute, connection: ComputerConnection) {
        let id = connection.computer.id
        guard let saved = computers.first(where: { $0.id == id })?.relay, saved != tunnel, tunnel.macKey != nil, policy.allowsRelay(tunnel.url) else { return }
        do {
            try store.setRelay(tunnel, for: id)
        } catch {
            connection.note(.state, "relay key not saved err=" + EventLog.code(error))
            return
        }
        computers = store.computers
        connection.setRelay(tunnel)
        connection.note(.state, "relay key kid=" + tunnel.kid)
    }

    private func sendMacs(excluding id: String?) {
        for connection in connections.values where connection.computer.id != id && connection.state == .online {
            let list = macs(excluding: connection.computer.id)
            Task { await connection.sendMacs(list) }
        }
    }

    public func agents(computer: String, workspace: String, settled: Bool = true) -> AgentsStore? {
        let store = agentsStore(computer: computer, workspace: workspace)
        if settled { store?.settle() }
        return store
    }

    private func agentsStore(computer: String, workspace: String) -> AgentsStore? {
        let key = computer + "|" + workspace
        if let existing = agents[key] { return existing }
        guard let connection = connections[computer] else { return nil }
        let store = AgentsStore(workspace: workspace, runner: connection, queue: queue, computer: computer, cache: lists, transcriptCache: transcripts, defaults: folds, queues: { [weak connection] in connection?.queues ?? false }, retry: { [weak self, weak connection] in
            if let self, let connection { self.flushQueue(connection) }
        })
        agents[key] = store
        return store
    }

    public func needsYou() -> [NeedsYouItem] {
        let known = computers.compactMap { connections[$0.id] }.filter { $0.state != .unauthorized }
        let offline = Set(known.filter { $0.state != .online }.map(\.computer.id))
        return NeedsYouItem.collect(known.flatMap { connection in
            connection.workspaces.compactMap { workspace -> NeedsYouItem.Source? in
                let computer = connection.computer.id
                guard !connection.listsWaiting else {
                    return NeedsYouItem.Source(computer: computer, mac: tag(computer), workspace: workspace, rows: connection.waiting(workspace))
                }
                return agentsStore(computer: computer, workspace: workspace.id).map { NeedsYouItem.Source(computer: computer, mac: tag(computer), workspace: workspace, sessions: $0.fetched ? $0.sessions : []) }
            }
        }, offline: offline)
    }

    public func inboxSplit(answered: [NeedsYouItem] = []) -> InboxSplit {
        let items = Dictionary(inbox.items.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        return InboxSplit(rows: needsYou(), answered: answered, notes: inbox.notes) { note in
            guard let item = items[note.id], let connection = connections[item.computerID] else { return nil }
            guard !connection.listsWaiting else { return connection.listedDate }
            return agents[item.computerID + "|" + item.workspace]?.fetched == true ? .distantFuture : nil
        }
    }

    public func awayPages() -> [AwayItem] {
        let known = computers.compactMap { connections[$0.id] }.filter { $0.state != .unauthorized }
        return AwayItem.collect(known.map { ($0.computer.id, tag($0.computer.id), $0.workspaces) }, offline: Set(known.filter { $0.state != .online }.map(\.computer.id)))
    }

    public func target(of entry: String, in place: WorkspaceKey) -> NotifyOpen? {
        connections[place.computer]?.workspaces.first { $0.id == place.workspace }?.activity?.waiting?.first { $0.session.id == entry }?.target
    }

    public func nextWaiting(after session: String, computer: String, workspace: String) -> NeedsYouItem? {
        NeedsYouItem.next(needsYou(), after: session, computer: computer, workspace: workspace)
    }

    public func waitingCount(computer: String, workspace: String, excluding session: String? = nil) -> Int {
        if let connection = connections[computer], connection.listsWaiting {
            return connection.workspaces.first { $0.id == workspace }.map { connection.waiting($0).count { $0.session.id != session } } ?? 0
        }
        guard let store = agentsStore(computer: computer, workspace: workspace), store.fetched else { return 0 }
        return NeedsYouItem.own(store.sessions).count { $0.id != session }
    }

    public func backlog(computer: String, workspace: String, settled: Bool = true) -> BacklogStore? {
        let store = backlogStore(computer: computer, workspace: workspace)
        if settled { store?.settle() }
        return store
    }

    private func backlogStore(computer: String, workspace: String) -> BacklogStore? {
        let key = computer + "|" + workspace
        if let existing = backlogs[key] { return existing }
        guard let connection = connections[computer] else { return nil }
        let store = BacklogStore(workspace: workspace, runner: connection, queue: queue, cache: lists, computer: computer, queues: { [weak connection] in connection?.queues ?? false }, retry: { [weak self, weak connection] in
            if let self, let connection { self.flushQueue(connection) }
        })
        backlogs[key] = store
        return store
    }

    public func docs(computer: String, workspace: String, session: String? = nil) -> DocsListStore? {
        let key = computer + "|" + workspace + "|" + (session ?? "")
        if let existing = docsLists[key] { return existing }
        guard let connection = connections[computer] else { return nil }
        let store = DocsListStore(workspace: workspace, session: session, runner: connection, cache: lists, computer: computer)
        docsLists[key] = store
        return store
    }

    private func attach(_ computer: Computer) {
        let saved = cursors?.object(forKey: Self.cursorKey(computer.id)) as? Int
        if isHeld?(computer.id) != true { lists.allow(computer: computer.id) }
        let connection = ComputerConnection(computer: computer, token: nil, transport: transport, policy: policy, lastEventID: saved, cache: lists, device: device, sleep: sleep, bannerGrace: bannerGrace, recalls: false, keys: { [store] in store.keys(for: computer.id) })
        connection.hold = hold
        connection.isHeld = { [weak self] in self?.holds(computer.id) == true }
        connection.replacing = { [store] in store.replacing(computer.id) }
        connection.onList = { [weak self] in self?.learn(computer.id) }
        if isHeld != nil { connection.recall() }
        connections[computer.id] = connection
        observers[computer.id] = connection.observe { [weak self] signal in
            self?.route(signal, from: computer.id)
        }
    }

    private func learn(_ computer: String) {
        var next = inbox
        next.learn(needsYou().filter { $0.computer == computer })
        if next != inbox { inbox = next }
    }

    private func detach(_ id: String, forgotten: Bool = false) {
        connections[id]?.end(forgotten: forgotten)
        if let observer = observers.removeValue(forKey: id) {
            connections[id]?.removeObserver(observer)
        }
        connections[id] = nil
        agents = agents.filter { !$0.key.hasPrefix(id + "|") }
        backlogs = backlogs.filter { !$0.key.hasPrefix(id + "|") }
        docsLists = docsLists.filter { !$0.key.hasPrefix(id + "|") }
        captures = captures.filter { !CaptureSender.belongs($0.key, to: id) }
    }

    private static let resolvedKind = "resolved"
    private static let endSuffix = "|end"

    private static func resolvedKey(_ computer: String, _ session: String, _ kind: NotificationKind) -> String {
        computer + "|" + session + "|" + kind.rawValue
    }

    private static func cursorKey(_ computer: String) -> String {
        "companion.cursor." + computer
    }

    private func route(_ signal: ConnectionSignal, from computer: String) {
        lastSignal = .now
        if let seen = connections[computer]?.lastSeen {
            try? store.seen(computer, at: seen)
        }
        if case .event = signal, let seq = connections[computer]?.lastEventID {
            cursors?.set(seq, forKey: Self.cursorKey(computer))
        }
        if let connection = connections[computer] {
            switch signal {
            case .online:
                queue.reconnected(computer: computer)
                forgetCaptures(computer: computer, keeping: connection.workspaces.map(\.id))
                identified(connection.computer)
                if let tunnel = connection.hello?.tunnel { tunnelChanged(tunnel, connection: connection) }
                let list = macs(excluding: computer)
                let token = pushToken
                Task {
                    await connection.sendMacs(list)
                    if let token { await connection.sendPushToken(token) }
                }
            case .event(let event) where event.topic == ComputerConnection.identityTopic:
                identified(connection.computer)
            case .event:
                break
            }
            flushQueue(connection)
        }
        if case .event(let event) = signal, event.topic == Topic.agentsChanged, event.payload["kind"]?.stringValue == Self.resolvedKind,
           let session = event.payload["session"]?.stringValue {
            let request = DeliveredNotice.cardRequest(event.payload["requestKind"]?.stringValue, event.payload["request"]?.stringValue)
            let plain = DeliveredNotice.turnEnd(event.payload["requestKind"]?.stringValue)
            let ids = NotificationKind.resolved(by: event.payload["requestKind"]?.stringValue).flatMap { kind in
                resolvedAt[Self.resolvedKey(computer, plain ? session + Self.endSuffix : request ?? session, kind)] = event.seq
                return inbox.resolve(computer: computer, session: session, kind: kind, request: request, plain: plain)
            }
            if !ids.isEmpty { withdrawn?(ids) }
        }
        if case .event(let event) = signal, let connection = connections[computer], let item = InboxItem(event, computerID: computer, received: .now) {
            receiving += 1
            Task {
                await receive(item, seq: event.seq, from: connection)
                receiving -= 1
                lastSignal = .now
            }
        }
        for (key, store) in agents where key.hasPrefix(computer + "|") {
            store.handle(signal)
        }
        for (key, store) in backlogs where key.hasPrefix(computer + "|") {
            store.handle(signal)
        }
        for (key, store) in docsLists where key.hasPrefix(computer + "|") {
            store.handle(signal)
        }
        received?(computer, signal)
    }

    public func reportFiles(computer: String, screenshot: Data?) -> [ReportFile] {
        guard let connection = connections[computer] else { return [] }
        return ProblemReport.files(connection: connection, queue: queue, device: device, appVersion: connection.appVersion, screenshot: screenshot)
    }

    @discardableResult
    public func sendReport(computer: String, text: String, files: [ReportFile], mac: Bool) throws -> QueuedAction {
        let item = try queue.enqueueReport(computer: computer, text: text, files: files, mac: mac)
        if let connection = connections[computer], connection.state == .online { flushQueue(connection) }
        return item
    }

    public func resendReport(_ item: QueuedAction) throws {
        try queue.resendReport(item)
        if let connection = connections[item.computer], connection.state == .online { flushQueue(connection) }
    }

    func flushQueue(_ connection: ComputerConnection) {
        let computer = connection.computer.id
        guard isPresent(connection), queue.isDue(computer: computer) else { return }
        Task {
            let flushed = await queue.flush(computer: computer, runner: connection, pairing: connection.instance, supports: connection.supports, online: connection.state == .online, isCurrent: { isPresent(connection) })
            guard isPresent(connection) else { return }
            for workspace in flushed.touched {
                await agents(computer: computer, workspace: workspace)?.refreshAll()
                await backlogs[computer + "|" + workspace]?.refresh()
            }
            retryLater(connection)
        }
    }

    private func isPresent(_ connection: ComputerConnection) -> Bool {
        connections[connection.computer.id] === connection
    }

    private func retryLater(_ connection: ComputerConnection) {
        let computer = connection.computer.id
        retrying.removeValue(forKey: computer)?.cancel()
        guard let wait = queue.nextWait(computer: computer) else { return }
        retrying[computer] = Task { [sleep] in
            try? await sleep(.seconds(wait + 1))
            guard !Task.isCancelled else { return }
            retrying[computer] = nil
            flushQueue(connection)
        }
    }

    /// What a pairing that is over still sent does not reach the Inbox.
    private func receive(_ item: InboxItem, seq: Int, from connection: ComputerConnection) async {
        guard isPresent(connection) else { return }
        let allowed = item.always ? true : await policy(item, connection).allows(item.kind)
        guard isPresent(connection), inbox.add(item) else { return }
        learn(item.computerID)
        let ended = item.request == nil ? item.session.map { $0 + Self.endSuffix } : nil
        let resolved = ([item.session, item.request, ended].compactMap { $0 }.compactMap { resolvedAt[Self.resolvedKey(item.computerID, $0, item.kind)] }.max() ?? 0) > seq
        if !allowed || resolved {
            inbox.markRead(item)
        } else if !item.pushed {
            posted?(item)
        }
    }

    private func policy(_ item: InboxItem, _ connection: ComputerConnection) async -> NotificationPolicy {
        guard let session = item.session, AgentSessionID.matches(session),
              let sessions = try? await connection.command(AgentCommand.sessions, workspace: item.workspace, args: .object(["session": .string(session)])) else { return .all }
        return NotificationPolicy(session: session, in: sessions)
    }
}
