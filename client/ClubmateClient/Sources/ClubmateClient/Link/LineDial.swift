import Foundation

import ClubmateProtocol

struct LineDial: Sendable {
    static let hostTimeout: Duration = .seconds(4)
    static let relayTimeout: Duration = .seconds(10)

    let hosts: [String]
    let port: Int
    let key: Data?
    var access: LineAccess
    let transport: any HTTPTransport

    func direct(_ host: String) async throws -> CoreLine {
        let seconds = Int(Self.hostTimeout.components.seconds)
        return try await within(Self.hostTimeout, or: .noAnswer(seconds)) {
            do {
                let key = if let key { key } else { try await access.askKey(host, port: port, transport: transport, seconds: seconds) }
                return CoreLine(try await WebSocketChannel.open(host: host, port: port, key: key, access: access))
            } catch let error as URLError {
                throw Self.failure(error, port: port, seconds: seconds)
            }
        }
    }

    func relay(_ tunnel: TunnelTransport) async throws -> CoreLine {
        try await within(Self.relayTimeout, or: .noAnswer(Int(Self.relayTimeout.components.seconds))) {
            do {
                return CoreLine(try await RelayChannel(tunnel, access: access))
            } catch let error as URLError {
                let why = LinkFailure.from(error)
                throw why == .notAtRelay ? why : .relayDown
            }
        }
    }

    static func failure(_ error: URLError, port: Int, seconds: Int) -> LinkFailure {
        switch error.code {
        case .cannotConnectToHost: .refused(port)
        case .timedOut, .cannotFindHost, .dnsLookupFailed, .networkConnectionLost, .notConnectedToInternet: .noAnswer(seconds)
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
