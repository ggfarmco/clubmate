import Foundation
import Observation

import ClubmateShared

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
    @ObservationIgnored public let queue: PreviousQueue
    @ObservationIgnored public let reports: ReportDrafts
    @ObservationIgnored public let hold = AnswerHold()
    @ObservationIgnored public let lists: ListCache
    @ObservationIgnored public let transcripts: TranscriptCache
    /// Keeps the wish to forget before anything goes, so a stop in between is finished at the next start.
    @ObservationIgnored public var willForget: (@MainActor (Computer) throws -> Void)?
    /// The line of the new protocol, when it is up.
    @ObservationIgnored public var line: (@MainActor (String) -> (any CoreChannel)?)?
    /// Its state, while it is down for longer than a short break.
    @ObservationIgnored public var lineStatus: (@MainActor (String) -> LinkStatus?)?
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
    /// Also true at the launch: iOS can start the app in the background, long before the user opens it.
    @ObservationIgnored private var wentBackground = true
    @ObservationIgnored private var isStarted = false
    @ObservationIgnored let cursors: UserDefaults?
    @ObservationIgnored let folds: UserDefaults?
    /// The requests of this device to join a workspace of another person.
    @ObservationIgnored public let joining: Joining
    @ObservationIgnored let sleep: @Sendable (Duration) async throws -> Void
    @ObservationIgnored private let bannerGrace: Duration
    @ObservationIgnored private var media: [String: SessionMedia] = [:]
    @ObservationIgnored private var docsLists: [String: DocsListStore] = [:]
    @ObservationIgnored private var observers: [String: UUID] = [:]
    @ObservationIgnored private var lastSignal = ContinuousClock.now
    @ObservationIgnored private var receiving = 0
    @ObservationIgnored private var pairing: [String: Int] = [:]
    @ObservationIgnored private var attempts = 0
    /// The Mac is asked now. Until its answer the old lines are closed: it can refuse the old token because of this pairing.
    @ObservationIgnored private var exchanging: Set<String> = []
    @ObservationIgnored private var resolvedAt: [String: Int] = [:]
    @ObservationIgnored public private(set) var pushToken: PushToken?

    public init(store: ComputerStore, device: DeviceIdentity, policy: HostPolicy = .tailnet, cursors: UserDefaults? = nil, folds: UserDefaults? = nil, queueFile: URL? = nil, reportsDir: URL? = nil, listsDir: URL? = nil, sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }, bannerGrace: Duration = ComputerConnection.bannerGrace, now: @escaping @MainActor () -> Date = { Date.now }) {
        self.bannerGrace = bannerGrace
        queue = PreviousQueue(file: queueFile, reports: reportsDir)
        reports = ReportDrafts(folder: reportsDir?.deletingLastPathComponent().appending(path: "report-drafts"))
        lists = ListCache(dir: listsDir)
        transcripts = TranscriptCache(lists: lists)
        self.store = store
        self.device = device
        self.policy = policy
        self.cursors = cursors
        self.folds = folds
        self.sleep = sleep
        joining = Joining(store: store, identity: device, device: device.link, policy: policy)
        computers = store.computers
        for computer in computers {
            attach(computer)
        }
        joining.admitted = { [weak self] id in Task { await self?.admitted(id) } }
    }

    /// The first step of a join. A forgotten computer can still have work on this disk: then nothing new begins.
    public func join(_ offer: JoinOffer, recovering: Bool = false) async throws -> JoinWait.ID {
        try willPair?()
        guard store.isRead else { throw NotSaved() }
        return try await joining.join(offer, recovering: recovering)
    }

    /// The store has a pairing that came with no invitation of the user's own device. What was made under an access that ended does not go out with it.
    private func admitted(_ id: String) async {
        if connections[id]?.revokedBy != nil, let refuse = try? await willReplace?(id, true) { try? await refuse() }
        computers = store.computers
        guard pairing[id] == nil, let computer = computers.first(where: { $0.id == id }) else { return }
        if connections[id] != nil {
            detach(id)
            life?(.detached(id))
        }
        exchanging.remove(id)
        attach(computer)
        if isStarted { connections[id]?.start() }
        life?(.attached(id))
        sendMacs(excluding: id)
    }

    /// The pairings could not be read at the start. True when they are here.
    public func load() -> Bool {
        guard store.read() else { return false }
        for computer in store.computers where connections[computer.id] == nil {
            attach(computer)
            if isStarted { connections[computer.id]?.start() }
        }
        if computers != store.computers { computers = store.computers }
        joining.resume()
        return true
    }

    public func start() {
        isStarted = true
        for connection in connections.values {
            connection.start()
        }
        joining.resume()
        life?(.started)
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
        joining.resume()
        life?(.foreground)
    }

    public func networkReturned() {
        for connection in connections.values {
            connection.networkReturned()
        }
        joining.resume()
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
        for connection in connections.values where connection.state == .online || line?(connection.computer.id) != nil {
            Task { await connection.sendPushToken(token) }
        }
    }

    public func catchUp(quiet: Duration = .seconds(2), timeout: Duration = .seconds(20)) async {
        for connection in connections.values {
            connection.stop()
            connection.start(background: true)
        }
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

    public typealias Exchange = @MainActor (PairingLink, _ recovering: String?, _ superseding: UUID?) async throws -> Computer

    /// Sample data takes the place of the network here. It keeps the answer in the same store.
    @ObservationIgnored public var exchange: Exchange?

    private func ask(_ link: PairingLink, recovering: String?) async throws -> Computer {
        let pending = store.attempt(for: link.computerID)?.operation
        if let exchange { return try await exchange(link, recovering, pending) }
        // The user agreed to this link. The Mac can still hold a pairing that this device forgot, so it always learns that this one takes the place.
        return try await link.pair(in: store, identity: device, device: device.link, replace: true, recovering: recovering, superseding: pending, policy: policy)
    }

    /// One at a time for each Mac: the later answer would not tell whose token the Mac holds. `recovering` is a computer that the user picked, whose saved pairing is damaged.
    public func pair(_ link: PairingLink, recovering: String? = nil) async throws -> Computer {
        try willPair?()
        guard store.isRead else { throw NotSaved() }
        let id = link.computerID
        guard recovering == nil || recovering == id else { throw AdmissionProblem.unknownKey }
        guard pairing[id] == nil else { throw RemoteError.pairingFailed("\(link.computerName) is being paired already. Wait until that ends.") }
        attempts += 1
        let attempt = attempts
        pairing[id] = attempt
        do {
            let computer = try await replace(link, recovering, attempt)
            pairing[id] = nil
            return computer
        } catch {
            guard pairing[id] == attempt else {
                // The end of this one says nothing about a newer pairing with the same Mac.
                throw pairing[id] != nil || connections[id] != nil ? CancellationError() : Self.forgotten(link)
            }
            pairing[id] = nil
            resume(id)
            throw store.attempt(for: id) == nil ? error : AdmissionProblem.pending
        }
    }

    private static func forgotten(_ link: PairingLink) -> RemoteError {
        .pairingFailed("\(link.computerName) was forgotten meanwhile. Show a new pairing code on the Mac and scan it again.")
    }

    /// Forget takes the place of a pairing away: what comes back from a wait then changes nothing any more.
    private func replace(_ link: PairingLink, _ recovering: String?, _ attempt: Int) async throws -> Computer {
        let id = link.computerID
        func own() throws {
            guard pairing[id] == attempt else { throw CancellationError() }
            try Task.checkCancellation()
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
        exchanging.insert(id)
        if let old {
            old.stop()
            if isStarted { old.start() }
            life?(.paused(id))
        }
        let before = store.computers.first { $0.id == id }
        let paired = try await ask(link, recovering: recovering)
        guard pairing[id] == attempt, connections[id] === old else { throw Self.forgotten(link) }
        // The Mac and this device hold the new access from here on, so nothing below can undo the pairing.
        if access == .unknown { try? await doubt?() }
        guard pairing[id] == attempt, connections[id] === old else { throw Self.forgotten(link) }
        if let before {
            try? store.setPath(before.path, for: id)
            try? store.identify(id, as: ComputerInfo(id: id, name: paired.name, colour: before.colour, model: before.model))
        }
        computers = store.computers
        guard let computer = computers.first(where: { $0.id == id }) else { throw NotSaved() }
        detach(id)
        life?(.detached(id))
        exchanging.remove(id)
        attach(computer)
        if isStarted { connections[id]?.start() }
        life?(.attached(id))
        sendMacs(excluding: id)
        return computer
    }

    /// The end of a pairing that gave nothing. With no answer from the Mac its lines and the waiting work stay closed until one more pairing.
    private func resume(_ id: String) {
        exchanging.remove(id)
        computers = store.computers
        if connections[id] == nil, let computer = computers.first(where: { $0.id == id }) {
            attach(computer)
            life?(.attached(id))
        } else if connections[id] != nil, !computers.contains(where: { $0.id == id }) {
            // The earlier pairing, which got no answer, is over too.
            detach(id)
            life?(.detached(id))
        }
        guard !isUnfinished(id) else { connections[id]?.pairingUnfinished(); return }
        released(id)
        life?(.resumed(id))
    }

    /// The Mac may hold a new access that this device did not get.
    public func isUnfinished(_ id: String) -> Bool { store.replacing(id)?.isOpen == true }

    /// What a computer that lost its proof can use to get it back.
    public enum Proof: Sendable, Identifiable {
        case witness, recovery

        public var id: Self { self }
    }

    /// Only for a computer that the user picked: a code that was opened or scanned elsewhere never comes here.
    public func proof(of id: String) -> Proof? {
        guard !isUnfinished(id), let trust = store.trust(for: id) else { return nil }
        if trust.source == .missing, trust.currentKey == nil { return .recovery }
        return (try? store.witnessKey(for: id)) == nil ? nil : .witness
    }

    /// A witness code only proves to the Mac which computer it is. A recovery code gives this device the key that it had never kept.
    public func verify(_ url: URL, computer id: String) async throws {
        switch proof(of: id) {
        case .witness: try await WitnessAddress(url).witness(in: store, selected: id, identity: device)
        case .recovery:
            try RecoveryLink(url).recover(in: store, selected: id)
            computers = store.computers
            life?(.resumed(id))
            connections[id]?.reconnectNow()
        case nil: throw AdmissionProblem.missingProof
        }
    }

    private func holds(_ id: String) -> Bool {
        isHeld?(id) == true || exchanging.contains(id) || isUnfinished(id)
    }

    /// `again` ends an earlier Forget: a pairing that began after that one goes on.
    public func remove(_ id: String, again: Bool = false) async throws {
        // When this fails nothing is forgotten, and a pairing goes on too.
        if let computer = computers.first(where: { $0.id == id }) { try willForget?(computer) }
        if !again { (pairing[id], _) = (nil, exchanging.remove(id)) }
        if let connection = connections[id] {
            await connection.leave()
            guard connections[id] === connection else { return }
        }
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
            Task { [transcripts] in await transcripts.forget(computer: id) }
            cursors?.removeObject(forKey: Self.cursorKey(id))
            FoldList.forget(prefix: "listFolds/" + id + "/", in: folds)
        }
        let steps: [() throws -> Void] = [
            { [self] in try queue.forget(computer: id, since: next?.pairedAt) },
            { [self] in if next == nil { try reports.clear(id) } },
            { [self] in try lists.forget(computer: id) },
            { [self] in if next == nil { try store.remove(id) } },
        ]
        let ends = steps.map { step in Result { try step() } }
        computers = store.computers
        if next != nil, isHeld?(id) != true { lists.allow(computer: id) }
        for end in ends { try end.get() }
    }

    /// Start the current pairing after all data of the forgotten pairing is gone.
    public func released(_ id: String) {
        guard !holds(id), let connection = connections[id] else { return }
        lists.allow(computer: id)
        connection.release()
    }

    /// The limits of all Macs, those of `computer` first.
    public func limits(first computer: String) -> UsageBoard {
        let order = computers.filter { $0.id == computer } + computers.filter { $0.id != computer }
        return UsageBoard(order.compactMap { connections[$0.id] }.map {
            UsageSource(id: $0.computer.id, name: $0.computer.name, report: $0.usage, online: !$0.isOffline)
        })
    }

    /// The Macs of this person that can be asked now. A Mac of somebody else tells no limits.
    public var limitReaders: [ComputerConnection] {
        connections.values.filter { $0.state == .online && $0.usage?.quotas.isEmpty == false }
    }

    /// Returns the names of the Macs that did not answer.
    public func refreshLimits() async -> [String] {
        await withTaskGroup(of: String?.self) { group in
            for connection in limitReaders { group.addTask { await connection.refreshUsage() ? nil : connection.computer.name } }
            var failed: [String] = []
            for await name in group { if let name { failed.append(name) } }
            return failed.sorted()
        }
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
        // Only an authenticated sign-in brings another key.
        guard let saved = store.computers.first(where: { $0.id == id })?.relay, saved.url != tunnel.url, tunnel.macKey == saved.macKey, policy.allowsRelay(tunnel.url) else { return }
        do {
            try store.setRelay(tunnel, for: id)
        } catch {
            connection.note(.state, "relay not saved err=" + EventLog.code(error))
            return
        }
        computers = store.computers
        connection.setRelay(tunnel)
        connection.note(.state, "relay changed")
    }

    private func sendMacs(excluding id: String?) {
        for connection in connections.values where connection.computer.id != id && connection.link.state == .online {
            let list = macs(excluding: connection.computer.id)
            Task { await connection.sendMacs(list) }
        }
    }

    public func media(computer: String, workspace: String) -> SessionMedia? {
        let key = computer + "|" + workspace
        if let existing = media[key] { return existing }
        guard let connection = connections[computer] else { return nil }
        let value = SessionMedia(workspace: workspace, runner: connection)
        media[key] = value
        return value
    }

    /// The computer is online again, or a plugin of it started.
    public func reloadImages(of computer: String) {
        for (key, images) in media where key.hasPrefix(computer + "|") { images.reloadUnread() }
    }

    public func needsYou() -> [NeedsYouItem] {
        let known = computers.compactMap { connections[$0.id] }.filter { $0.state != .unauthorized }
        let offline = Set(known.filter { $0.state != .online }.map(\.computer.id))
        return NeedsYouItem.collect(known.flatMap { connection in
            connection.workspaces.compactMap { workspace -> NeedsYouItem.Source? in
                let computer = connection.computer.id
                return NeedsYouItem.Source(computer: computer, mac: tag(computer), workspace: workspace, rows: connection.waiting(workspace))
            }
        }, offline: offline)
    }

    public func inboxSplit(answered: [NeedsYouItem] = []) -> InboxSplit {
        let items = Dictionary(inbox.items.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        return InboxSplit(rows: needsYou(), answered: answered, notes: inbox.notes) { note in
            guard let item = items[note.id], let connection = connections[item.computerID] else { return nil }
            return connection.listedDate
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
        guard let connection = connections[computer] else { return 0 }
        return connection.workspaces.first { $0.id == workspace }.map { connection.waiting($0).count { $0.session.id != session } } ?? 0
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
        let connection = ComputerConnection(computer: computer, lastEventID: saved, cache: lists, device: device, sleep: sleep, bannerGrace: bannerGrace, recalls: false, keys: { [store] in
            store.computers.first { $0.id == computer.id }?.replacing == nil ? store.keys(for: computer.id) : .missing
        })
        connection.hold = hold
        connection.isHeld = { [weak self] in self?.holds(computer.id) == true }
        connection.line = { [weak self] in self?.line?(computer.id) }
        connection.lineStatus = { [weak self] in self?.lineStatus?(computer.id) }
        connection.isReplacing = { [weak self] in self.map { $0.exchanging.contains(computer.id) || $0.isUnfinished(computer.id) } ?? false }
        connection.onTunnel = { [weak self, weak connection] tunnel in
            if let connection, self?.connections[computer.id] === connection {
                self?.tunnelChanged(tunnel, connection: connection)
            }
        }
        connection.onIdentity = { [weak self, weak connection] in
            if let connection, self?.connections[computer.id] === connection { self?.identified(connection.computer) }
        }
        connection.onList = { [weak self] in self?.learn(computer.id) }
        if isHeld != nil { connection.recall() }
        connections[computer.id] = connection
        observers[computer.id] = connection.observe { [weak self] signal in
            self?.route(signal, from: computer.id)
        }
    }

    /// What the line of the screens brought.
    public func heard(_ event: BusEvent, from computer: String) {
        connections[computer]?.heard(event)
    }

    /// Repeat registration whenever the device opens a new channel.
    public func joined(_ computer: String) {
        guard let connection = connections[computer] else { return }
        // A sign-in can bring the next key of the computer.
        if computers != store.computers { computers = store.computers }
        introduce(connection)
    }

    private func introduce(_ connection: ComputerConnection) {
        let list = macs(excluding: connection.computer.id)
        let token = pushToken
        Task {
            await connection.sendMacs(list)
            if let token { await connection.sendPushToken(token) }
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
        media = media.filter { !$0.key.hasPrefix(id + "|") }
        docsLists = docsLists.filter { !$0.key.hasPrefix(id + "|") }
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
                identified(connection.computer)
                if let tunnel = connection.hello?.tunnel { tunnelChanged(tunnel, connection: connection) }
                reloadImages(of: computer)
            case .event(let event) where event.topic == ComputerConnection.identityTopic:
                identified(connection.computer)
            case .event:
                break
            }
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
        for (key, store) in docsLists where key.hasPrefix(computer + "|") {
            store.handle(signal)
        }
        received?(computer, signal)
    }

    public func reportFiles(computer: String, screenshot: Data?) -> [ReportFile] {
        guard let connection = connections[computer] else { return [] }
        return ProblemReport.files(connection: connection, device: device, appVersion: connection.appVersion, screenshot: screenshot)
    }

    public func sendReport(computer: String, draft: ReportDraft) async throws {
        guard let connection = connections[computer], connection.state == .online else {
            throw RemoteError.notSent("Connect to the Mac to send this report.")
        }
        _ = try await connection.report(text: draft.text, mac: draft.mac, files: draft.files.filter(\.checked).map { ($0.name, $0.data) }, requestId: draft.id)
        if isPresent(connection) { try reports.clear(computer, matching: draft.id) }
    }

    private func isPresent(_ connection: ComputerConnection) -> Bool {
        connections[connection.computer.id] === connection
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
