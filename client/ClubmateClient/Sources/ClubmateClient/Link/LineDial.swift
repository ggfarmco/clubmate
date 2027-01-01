import Foundation
import Synchronization

import ClubmateProtocol

struct LineDial: Sendable {
    /// How long to wait for a computer that does not take the connection.
    static let hostTimeout: Duration = .seconds(4)
    /// A computer that took it has this much more for the handshake and the answer: a slow link needs some seconds for them.
    static let answerTimeout: Duration = .seconds(8)
    /// A link this fast is not asked whether it is there.
    private static let quick: Duration = .milliseconds(500)
    static let relayTimeout: Duration = .seconds(10)

    let hosts: [String]
    let port: Int
    let key: Data?
    var access: LineAccess
    let transport: any HTTPTransport

    var policy = HostPolicy.tailnet
    var resolver: any NetworkProbe = SystemProbe()
    var originalTicket: String?
    var ticketUnreadable = false
    var trust: TrustRecord?
    private final class Retry: Sendable { let used = Mutex(false) }
    private let retry = Retry()
    var retried: Bool { retry.used.withLock { $0 } }

    func authenticated<T: Sendable>(_ open: @Sendable (LineAccess) async throws -> T) async throws -> T {
        do { return try await open(access) }
        catch AdmissionProblem.proofRequired {
            try Task.checkCancellation()
            guard !ticketUnreadable else { throw LinkFailure.keyUnreadable }
            guard !access.probe, access.relayTicket == nil, let originalTicket,
                  originalTicket.hasPrefix("cmk_"), originalTicket.count > 4 else { throw LinkFailure.missingProof }
            guard retry.used.withLock({ used in
                if used { return false }
                used = true
                return true
            }) else { throw LinkFailure.missingProof }
            var retry = access
            retry.relayTicket = originalTicket
            do { return try await open(retry) }
            catch AdmissionProblem.proofRequired { throw LinkFailure.missingProof }
        }
    }

    func direct(_ host: String) async throws -> CoreLine {
        try await Self.reaching(host, port: port, policy: policy, probe: resolver) { url in
            do {
                guard let key else { throw LinkFailure.wrongKey }
                return try await authenticated { proof in
                    CoreLine(try await WebSocketChannel.open(url: url, key: key, access: proof), remote: true)
                }
            } catch let error as URLError {
                throw Self.failure(error, port: port, seconds: Int(Self.hostTimeout.components.seconds))
            }
        }
    }

    /// Gives up after `hostTimeout` on an address where nothing takes the connection, and waits `answerTimeout` more for one that did.
    static func reaching<T: Sendable>(_ host: String, port: Int, policy: HostPolicy, probe: any NetworkProbe, silent: @escaping @Sendable (Int) -> LinkFailure = { .noAnswer($0) },
                                      _ work: @escaping @Sendable (URL) async throws -> T) async throws -> T {
        let clock = ContinuousClock(), dead = clock.now + hostTimeout, late = dead + answerTimeout
        let nobody = LinkFailure.noAnswer(Int(hostTimeout.components.seconds))
        let url = try await within(hostTimeout, or: nobody) { try await policy.endpoint(host, port: port, probe: probe) }
        return try await withThrowingTaskGroup(of: T.self) { group in
            group.addTask { try await work(url) }
            group.addTask {
                try await clock.sleep(for: quick)
                let there = await probe.connect(host: url.host() ?? host, port: url.port ?? 443, timeout: hostTimeout - quick) == .open
                try await clock.sleep(until: there ? late : dead)
                throw there ? silent(Int((hostTimeout + answerTimeout).components.seconds)) : nobody
            }
            defer { group.cancelAll() }
            guard let first = try await group.next() else { throw nobody }
            return first
        }
    }

    func relay(_ tunnel: TunnelTransport) async throws -> CoreLine {
        try await within(Self.relayTimeout, or: .noAnswer(Int(Self.relayTimeout.components.seconds))) {
            do {
                return try await authenticated { proof in
                    CoreLine(try await RelayChannel(tunnel, access: proof), remote: true)
                }
            } catch let error as URLError {
                let why = LinkFailure.from(error)
                throw why == .notAtRelay || !why.fallsOver ? why : .relayDown
            }
        }
    }

    static func failure(_ error: URLError, port: Int, seconds: Int) -> LinkFailure {
        switch error.code {
        case .cannotConnectToHost: .refused(port)
        case .timedOut, .networkConnectionLost: .noAnswer(seconds)
        default: .from(error)
        }
    }
}

func within<T: Sendable>(_ limit: Duration, or failure: LinkFailure, _ work: @escaping @Sendable () async throws -> T) async throws -> T {
    try await withThrowingTaskGroup(of: T.self) { group in
        group.addTask { try await work() }
        group.addTask {
            try await Task.sleep(for: limit)
            throw failure
        }
        defer { group.cancelAll() }
        guard let first = try await group.next() else { throw failure }
        return first
    }
}
