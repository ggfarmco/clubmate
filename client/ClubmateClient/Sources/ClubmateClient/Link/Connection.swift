import Foundation
import Network
import Observation

import ClubmateProtocol

@MainActor
@Observable
public final class Connection {
    public enum Change: Sendable {
        case joined(any CoreChannel, ClientSignedIn)
        case left
        case revoked
        /// Nobody can tell if the access is still good.
        case unsure
    }

    static let signInTimeout: Duration = .seconds(5)
    private static let stateTimeout: Duration = .seconds(5)
    private static let tick: Duration = .seconds(60)

    public private(set) var status: LinkStatus
    public private(set) var signedIn: ClientSignedIn?
    public private(set) var path: NetworkPath?
    public private(set) var host: String?
    public private(set) var failure: LinkFailure?
    public private(set) var log: ConnectionLog

    public let device: LinkDevice
    @ObservationIgnored public var background = false
    @ObservationIgnored private let app: ClientApp
    @ObservationIgnored private let far: Far?
    @ObservationIgnored private let socket: String
    @ObservationIgnored private let probe: any NetworkProbe
    @ObservationIgnored private var line: CoreLine?
    @ObservationIgnored private var opening: CoreLine?
    @ObservationIgnored private var confirmation: CoreLine.ConfirmationHandler?

    /// Changing readiness retires the signed-in capability with its transport.
    public func setConfirmationHandler(_ handler: CoreLine.ConfirmationHandler?) {
        guard far != nil, handler != nil || confirmation != nil else { return }
        confirmation = handler
        if task != nil { reopen() }
    }

    /// Waits until the calls on the line have their answers, so that a new line loses none.
    public func settle() async {
        await line?.settle()
    }

    @ObservationIgnored private var listeners: [UUID: @MainActor (Change) -> Void] = [:]
    @ObservationIgnored private var task: Task<Void, Never>?
    @ObservationIgnored private var monitor: NWPathMonitor?
    @ObservationIgnored private var goodHost: String?
    @ObservationIgnored private var networkKnown = false
    @ObservationIgnored private var trying: NetworkPath?
    @ObservationIgnored private var front: Bool?
    /// What this line knows about `front`.
    @ObservationIgnored private var toldFront: Bool?
    @ObservationIgnored private var telling: Task<Void, Never>?

    private struct Far {
        let id: String
        let store: ComputerStore
        let identity: DeviceIdentity
        let transport: any HTTPTransport
        let policy: HostPolicy

        @MainActor var computer: Computer? {
            store.computers.first { $0.id == id }
        }

        @MainActor var replacing: Replacing? {
            store.replacing(id)
        }

        /// A ticket that cannot be read now is there.
        @MainActor var hasTicket: Bool {
            do { return try store.relayTicket(for: id) != nil } catch { return true }
        }
    }

    private struct Opened {
        let line: CoreLine
        let life: Task<LinkFailure, Never>
        let answer: ClientSignedIn
        let path: NetworkPath
        let host: String?
    }

    #if os(macOS)
    public init(socket: String, computer: String, app: ClientApp, log: ConnectionLog = ConnectionLog()) {
        self.socket = socket
        self.app = app
        self.log = log
        device = .mac
        far = nil
        probe = SystemProbe()
        status = LinkStatus(computer: computer, local: true)
    }
    #endif

    public init(computer: Computer, store: ComputerStore, identity: DeviceIdentity, device: LinkDevice, app: ClientApp, transport: any HTTPTransport = URLSessionTransport(), policy: HostPolicy = .tailnet, probe: any NetworkProbe = SystemProbe(), log: ConnectionLog = ConnectionLog()) {
        socket = ""
        self.app = app
        self.log = log
        self.device = device
        self.probe = probe
        far = Far(id: computer.id, store: store, identity: identity, transport: transport, policy: policy)
        status = LinkStatus(computer: computer.name, lastSeen: computer.lastSeen)
    }

    public var words: LinkFailure.Words? {
        failure?.words(computer: status.computer, device: device)
    }

    public func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        guard let line else {
            if status.state == .revoked(relay: false) { throw ChannelError.revoked }
            throw ChannelError.notSent
        }
        return try await line.call(method, params)
    }

    /// A computer sends no push to a device while its line says that the app is in front. The task ends when the computer knows.
    @discardableResult
    public func setFront(_ front: Bool) -> Task<Void, Never> {
        self.front = front
        return tellFront()
    }

    /// One call at a time, each with the state of that moment, so an old state never comes last.
    private func tellFront() -> Task<Void, Never> {
        let task = Task { [weak self, telling] in
            await telling?.value
            await self?.sayFront()
        }
        telling = task
        return task
    }

    private func sayFront() async {
        guard far != nil, let line, let front, front != toldFront else { return }
        // An older computer has no such call: it counts the line itself.
        guard (try? await line.call("client.state", .object(["front": .bool(front)]), timeout: Self.stateTimeout)) != nil, self.line === line else { return }
        toldFront = front
    }

    @discardableResult
    public func observe(_ handler: @escaping @MainActor (Change) -> Void) -> UUID {
        let id = UUID()
        listeners[id] = handler
        if let line, let signedIn { handler(.joined(line, signedIn)) }
        return id
    }

    public func removeObserver(_ id: UUID) {
        listeners[id] = nil
    }

    public var isLocal: Bool { far == nil }

    public func start(background: Bool = false) {
        self.background = background
        guard task == nil, far?.replacing?.isOpen != true else { return }
        task = Task { [weak self] in
            var reconnect = Reconnect()
            while !Task.isCancelled, let lived = await self?.attempt() {
                try? await Task.sleep(for: reconnect.next(lived: lived))
            }
        }
        watchNetwork()
    }

    public func stop() {
        monitor?.cancel()
        monitor = nil
        task?.cancel()
        task = nil
        leave()
        if status.state.isClosed { return }
        status.state = .offline(nil)
    }

    public func retry() {
        guard let line else { return reopen() }
        Task { await line.hurry() }
    }

    public func networkChanged() {
        if status.state == .unpaired { return reopen() }
        guard task != nil else { return }
        retry()
    }

    public func setPath(_ choice: PathChoice) throws {
        guard let far else { return }
        try far.store.setPath(choice, for: far.id)
        guard task != nil, let first = selector.order.first, first != path else { return }
        reopen()
    }

    public var pathChoices: [PathChoice] {
        let paths = selector.paths
        return paths.count > 1 ? PathChoice.allCases.filter { choice in
            choice == .auto || NetworkPath(rawValue: choice.rawValue).map(paths.contains) == true
        } : []
    }

    public func makeCheck(probe: (any NetworkProbe)? = nil) -> ConnectionCheck {
        guard let far else {
            let talker = LineTalker(socket: socket) { [weak self] in
                guard let self else { throw LinkFailure.closed }
                return try await self.localDiagnostics()
            }
            return ConnectionCheck(local: status.computer, talker: talker)
        }
        guard let computer = far.computer else {
            return ConnectionCheck(blocked: status.computer, device: device, failure: .unknownKey)
        }
        let dial: LineDial
        do {
            dial = try self.dial(computer, far, checking: true)
        } catch {
            return ConnectionCheck(blocked: computer.name, device: device, failure: .from(error))
        }
        let ticket = Result { try far.store.relayTicket(for: far.id) }
        let relay: ConnectionCheck.Relay? = if selector.paths.contains(.relay), let route = computer.relay, let key = computer.hostKey, let ticket = try? ticket.get() {
            ConnectionCheck.Relay(url: route.url, macKey: key, kid: Tunnel.keyID(key), ticket: ticket, computer: computer.id)
        } else {
            nil
        }
        let unreachable: LinkFailure = if case .failure = ticket { .keyUnreadable } else { .noAddress }
        return ConnectionCheck(hosts: far.policy.directHosts(computer.hosts), port: computer.port, transport: far.transport, policy: far.policy, probe: probe ?? self.probe, talker: LineTalker(dial: .success(dial)), relay: relay, unreachable: unreachable, computer: computer.name, device: device, first: path ?? selector.order.first ?? .tailnet)
    }

    /// Ping only proves that the socket answers. Read the supervisor on the
    /// existing signed-in line, without signing in or subscribing on the probe.
    private func localDiagnostics() async throws -> [ClientPlugin] {
        guard let line, let signedIn else { throw failure ?? LinkFailure.closed }
        struct Status: Decodable {
            let id, state, lastError: String
        }
        let statuses: [Status]
        do {
            statuses = try await line.call("plugin.list", .object([:]), timeout: ConnectionCheck.streamTimeout)
                .decode([Status].self)
        } catch ChannelError.refused(CoreLine.noMethodCode, _, _) {
            guard self.line === line else { throw failure ?? LinkFailure.closed }
            return signedIn.plugins
        } catch {
            guard self.line === line else { throw failure ?? LinkFailure.closed }
            throw LinkFailure.coreSilent
        }
        guard self.line === line else { throw failure ?? LinkFailure.closed }
        return statuses.map { status in
            var plugin = signedIn.plugins.first { $0.id == status.id } ?? ClientPlugin(id: status.id, state: status.state)
            plugin.state = status.state
            plugin.lastError = status.lastError
            return plugin
        }
    }

    private var selector: PathSelector {
        guard let far, let computer = far.computer else { return PathSelector(choice: .auto, paths: [.local]) }
        var paths: Set<NetworkPath> = far.policy.filter(computer.hosts).isEmpty ? [] : [.tailnet]
        if computer.hosts.contains(where: { far.policy.https($0) != nil }) { paths.insert(.https) }
        if device != .mac, let relay = computer.relay, computer.hostKey != nil, far.policy.allowsRelay(relay.url), far.hasTicket { paths.insert(.relay) }
        return PathSelector(choice: computer.path, paths: paths, answered: computer.answered)
    }

    private func watchNetwork() {
        guard far != nil, monitor == nil else { return }
        let monitor = NWPathMonitor()
        self.monitor = monitor
        networkKnown = false
        monitor.pathUpdateHandler = { [weak self] path in
            let up = path.status == .satisfied
            MainActor.assumeIsolated { self?.networkMoved(up) }
        }
        monitor.start(queue: .main)
    }

    private func networkMoved(_ up: Bool) {
        if networkKnown, up { networkChanged() }
        networkKnown = true
    }

    private func reopen() {
        task?.cancel()
        task = nil
        leave()
        start(background: background)
    }

    private func leave() {
        if let opening {
            self.opening = nil
            opening.retire()
        }
        guard let line else { return }
        hear(line)
        line.retire()
        self.line = nil
        toldFront = nil
        signedIn = nil
        path = nil
        host = nil
        tell(.left)
    }

    private func tell(_ change: Change) {
        for listener in Array(listeners.values) { listener(change) }
    }

    private func attempt() async -> Duration? {
        status.state = .connecting
        let started = ContinuousClock.now
        let trace = HostTrace()
        do {
            let opened = try await open(trace)
            guard !Task.isCancelled else {
                await opened.line.close()
                return nil
            }
            join(opened)
            record(started, trace, path: opened.path)
            let seen = Task { [weak self] in
                while (try? await Task.sleep(for: Self.tick)) != nil { await self?.beat() }
            }
            let up = ContinuousClock.now
            let end = await withTaskCancellationHandler { await opened.life.value } onCancel: { opened.life.cancel() }
            let why = far == nil ? end.onThisMac : end
            seen.cancel()
            guard !Task.isCancelled else { return nil }
            leave()
            failure = why
            let lived = ContinuousClock.now - up
            status.state = .offline(why.words(computer: status.computer, device: device).reason)
            record(started, trace, path: opened.path, failure: why, lived: Int(lived.components.seconds))
            return lived
        } catch {
            guard !Task.isCancelled else { return nil }
            let why = LinkFailure.from(error)
            failure = why
            record(started, trace, path: trying, failure: why)
            let closed: LinkStatus.State? = switch why {
            case .revoked: .revoked(relay: false)
            case .relayRevoked where selector.order == [.relay]: .revoked(relay: true)
            case .unknownKey, .missingProof, .keyMissing, .unrecognised, .replaced: .unpaired
            default: nil
            }
            if let closed {
                status.state = closed
                // Only the word of the computer about the token ends the work that waits.
                if why == .revoked { tell(.revoked) }
                if why == .replaced { tell(.unsure) }
                task = nil
                return nil
            }
            status.state = .offline(why.words(computer: status.computer, device: device).reason)
            return .zero
        }
    }

    private func join(_ opened: Opened) {
        line = opened.line
        opened.line.admitConfirmation()
        signedIn = opened.answer
        path = opened.path
        host = opened.host
        failure = nil
        status.computer = opened.answer.computer.name
        status.state = .online
        hear(opened.line)
        if let far {
            try? far.store.setAnswered(opened.path, for: far.id)
        }
        _ = tellFront()
        tell(.joined(opened.line, opened.answer))
    }

    private func hear(_ line: CoreLine) {
        status.lastSeen = line.lastHeard
        if let far { try? far.store.seen(far.id, at: line.lastHeard) }
    }

    private func beat() async {
        guard let line else { return }
        hear(line)
    }

    private func open(_ trace: HostTrace) async throws -> Opened {
        guard let far else {
            trying = .local
            return try await openLocal(trace)
        }
        guard let computer = far.computer else { throw LinkFailure.keyMissing }
        let dial = try dial(computer, far)
        let order = selector.order
        var failure = LinkFailure.noAddress
        for path in order {
            trying = path
            do {
                return try await path == .relay ? openRelay(computer, far, dial, trace) : openDirect(dial, trace, far, path)
            } catch {
                try Task.checkCancellation()
                let why = LinkFailure.from(error)
                guard why.fallsOver, !dial.retried else { throw why }
                if why.weight > failure.weight { failure = why }
            }
        }
        throw failure
    }

    private func dial(_ computer: Computer, _ far: Far, checking: Bool = false) throws -> LineDial {
        let replacing = far.replacing
        guard replacing?.isOpen != true else { throw LinkFailure.other("\(computer.name) is being paired again") }
        let access: LineAccess
        do {
            guard let key = computer.hostKey else { throw LinkFailure.unknownKey }
            try far.store.verify(far.id, key: key)
            guard let token = try far.store.token(for: far.id) else { throw LinkFailure.keyMissing }
            let signer = try checking ? far.store.existingSigner(for: far.id) : far.store.signer(for: far.id)
            access = LineAccess(token: token, device: far.identity.id, signer: signer, isReplaced: replacing != nil,
                                probe: checking, clientProtocol: app.protocol)
        } catch let problem as AdmissionProblem {
            throw problem == .pending ? LinkFailure.replaced : .from(problem)
        } catch let failure as LinkFailure {
            throw failure
        } catch {
            throw LinkFailure.keyUnreadable
        }
        let ticket: String?
        var unreadable = false
        do { ticket = checking ? nil : try far.store.relayTicket(for: far.id) }
        catch { ticket = nil; unreadable = true }
        return LineDial(hosts: far.policy.directHosts(computer.hosts), port: computer.port, key: computer.hostKey, access: access, transport: far.transport,
                        policy: far.policy, resolver: probe, originalTicket: ticket, ticketUnreadable: unreadable, trust: far.store.trust(for: far.id))
    }

    private func openDirect(_ dial: LineDial, _ trace: HostTrace, _ far: Far, _ path: NetworkPath) async throws -> Opened {
        guard path == .https || far.policy.allowLoopback || !probe.tailnetAddresses().isEmpty else {
            trace.add(HostTry(host: NetworkPath.tailnet.label, milliseconds: 0, outcome: "off", ok: false))
            throw LinkFailure.tailscaleOff
        }
        var failure = LinkFailure.noAddress
        for host in dial.hosts.sorted(by: { a, b in a == goodHost && b != goodHost }) {
            guard (far.policy.https(host) != nil) == (path == .https) else { continue }
            do {
                let opened = try await tried(host, path, trace, trust: dial.trust) { try await dial.direct(host) }
                goodHost = host
                return opened
            } catch {
                try Task.checkCancellation()
                let why = LinkFailure.from(error)
                guard why.fallsOver, !dial.retried else { throw why }
                if why.weight > failure.weight { failure = why }
            }
        }
        throw failure
    }

    private func openRelay(_ computer: Computer, _ far: Far, _ dial: LineDial, _ trace: HostTrace) async throws -> Opened {
        let saved = Result { try far.store.relayTicket(for: far.id) }
        guard case .success(let ticket) = saved else { throw LinkFailure.keyUnreadable }
        guard let route = computer.relay, let key = computer.hostKey, let ticket else { throw LinkFailure.noAddress }
        let tunnel = TunnelTransport(relay: route.url, macKey: key, ticket: ticket, outer: far.transport)
        return try await tried(tunnel.relayHost, .relay, trace, trust: dial.trust) { try await dial.relay(tunnel) }
    }

    private func openLocal(_ trace: HostTrace) async throws -> Opened {
        #if os(macOS)
        return try await tried(NetworkPath.local.label, .local, trace) { [socket] in CoreLine(try UnixChannel(path: socket)) }
        #else
        throw LinkFailure.noAddress
        #endif
    }

    private func tried(_ host: String, _ path: NetworkPath, _ trace: HostTrace, trust: TrustRecord? = nil, _ open: @escaping @Sendable () async throws -> CoreLine) async throws -> Opened {
        let started = ContinuousClock.now
        func add(_ outcome: String, ok: Bool) {
            trace.add(HostTry(host: host, milliseconds: HostTrace.milliseconds(since: started), outcome: outcome, ok: ok))
        }
        do {
            if let far {
                guard let trust, trust == far.store.trust(for: far.id), let key = trust.currentKey else { throw LinkFailure.replaced }
                try far.store.verify(far.id, key: key)
            }
            let line = try await open()
            if Task.isCancelled { await line.close(); throw CancellationError() }
            opening = line
            defer { if opening === line { opening = nil } }
            let life = Task { await line.run() }
            do {
                var client = app
                client.caps.removeAll { $0 == ClientProtocol.uiConfirm }
                if let confirmation, far != nil {
                    try await line.installConfirmationHandler(confirmation)
                    client.caps.append(ClientProtocol.uiConfirm)
                }
                try Task.checkCancellation()
                let answer = try await line.signIn(client, timeout: Self.signInTimeout)
                try Task.checkCancellation()
                if let far {
                    guard let trust, let key = trust.currentKey, trust == far.store.trust(for: far.id),
                          answer.computer.id == far.id, !answer.subject.local, answer.subject.kind == "app",
                          answer.subject.person == "owner", answer.subject.device == far.identity.id,
                          answer.subject.rights.contains("owner"), answer.subject.session?.isEmpty != false,
                          let proof = answer.admission else { throw LinkFailure.replaced }
                    try far.store.acceptSignIn(proof, for: far.id, authenticatedBy: key, current: line.hostKey)
                }
                add("signed in", ok: true)
                return Opened(line: line, life: life, answer: answer, path: path, host: path == .tailnet || path == .https ? host : nil)
            } catch {
                await line.close()
                throw path == .local ? LinkFailure.from(error).onThisMac : error
            }
        } catch {
            if let far, far.store.trust(for: far.id) != trust || far.store.attempt(for: far.id) != nil {
                throw LinkFailure.replaced
            }
            add(LinkFailure.from(error).words(computer: status.computer, device: device).title, ok: false)
            throw error
        }
    }

    private func record(_ started: ContinuousClock.Instant, _ trace: HostTrace, path: NetworkPath?, failure: LinkFailure? = nil, lived: Int? = nil) {
        let words = failure?.words(computer: status.computer, device: device)
        log.record(ConnectionAttempt(at: .now, step: lived == nil ? .hello : .events, ok: failure == nil, milliseconds: HostTrace.milliseconds(since: started), error: words?.detail, tries: trace.values, background: background, lived: lived, path: path, reason: words?.title))
    }
}
