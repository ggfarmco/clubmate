import Foundation
import Synchronization

import ClubmateProtocol

struct LineDial: Sendable {
    static let hostTimeout: Duration = .seconds(4)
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
        let seconds = Int(Self.hostTimeout.components.seconds)
        return try await within(Self.hostTimeout, or: .noAnswer(seconds)) {
            do {
                guard let key else { throw LinkFailure.wrongKey }
                let url = try await policy.endpoint(host, port: port, probe: resolver)
                return try await authenticated { proof in
                    CoreLine(try await WebSocketChannel.open(url: url, key: key, access: proof), remote: true)
                }
            } catch let error as URLError {
                throw Self.failure(error, port: port, seconds: seconds)
            }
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
