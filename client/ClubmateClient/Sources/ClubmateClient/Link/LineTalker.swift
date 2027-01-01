import Foundation

import ClubmateProtocol

public enum CheckRoute: Sendable {
    case local
    case host(String)
    case relay(TunnelTransport)
}

public protocol CheckTalk: Sendable {
    func live() async throws -> [ClientPlugin]
    func close() async
}

public protocol CheckTalker: Sendable {
    func open(_ route: CheckRoute) async throws -> any CheckTalk
}

struct LineTalker: CheckTalker {
    private let socket: String
    private let dial: Result<LineDial, LinkFailure>
    private let localDiagnostics: (@MainActor @Sendable () async throws -> [ClientPlugin])?

    init(socket: String, diagnostics: @escaping @MainActor @Sendable () async throws -> [ClientPlugin]) {
        localDiagnostics = diagnostics
        self.socket = socket
        dial = .failure(.noAddress)
    }

    init(dial: Result<LineDial, LinkFailure>) {
        localDiagnostics = nil
        socket = ""
        self.dial = dial
    }

    struct Talk: CheckTalk {
        var failure: LinkFailure?
        var plugins: [ClientPlugin] = []
        func live() async throws -> [ClientPlugin] {
            if let failure { throw failure }
            return plugins
        }
        func close() async {}
    }

    func open(_ route: CheckRoute) async throws -> any CheckTalk {
        if case .local = route {
            #if os(macOS)
            let line = CoreLine(try UnixChannel(path: socket))
            Task { _ = await line.run() }
            do {
                _ = try await line.call(CoreLine.pingMethod, .object([:]), timeout: ConnectionCheck.streamTimeout)
                await line.close()
            } catch {
                await line.close()
                throw LinkFailure.coreSilent
            }
            guard let localDiagnostics else { throw LinkFailure.closed }
            return try await Talk(plugins: localDiagnostics())
            #else
            throw LinkFailure.noAddress
            #endif
        }
        let dial = try dial.get()
        guard dial.access.probe, let key = dial.key else { throw LinkFailure.unknownKey }
        switch route {
        case .host(let host):
            // No step before this one reached an HTTPS address, so silence there does not mean a connection.
            let https = dial.policy.https(host) != nil
            return try await LineDial.reaching(host, port: dial.port, policy: dial.policy, probe: dial.resolver, silent: { https ? .noAnswer($0) : .silent($0) }) { url in
                try dial.checked(await WebSocketChannel.call(url, key: key, inner: dial.access.request))
            }
        case .relay(let tunnel):
            return try await within(LineDial.relayTimeout, or: .silent(Int(LineDial.relayTimeout.components.seconds))) {
                try dial.checked(await tunnel.protectedCall(dial.access.request))
            }
        case .local: throw LinkFailure.noAddress
        }
    }

    /// The most that the probe may answer: 32 plugins with a cut error each.
    private static let maxAnswer = 128 << 10

    /// Only an answer that holds the state of the plugins came from the core. Anything less never passes the live step.
    static func result(_ data: Data) throws -> Talk {
        guard data.count <= maxAnswer, let frame = try? JSONDecoder().decode(AdmissionProbe.self, from: data),
              !frame.path.isEmpty, !frame.step.isEmpty else { throw LinkFailure.silent(5) }
        switch frame.reason {
        case "":
            guard frame.step == "events", let plugins = frame.plugins else { return Talk(failure: .computerTooOld) }
            return Talk(plugins: plugins)
        case "appTooOld": throw LinkFailure.appTooOld
        case "coreSilent": return Talk(failure: .farCoreSilent)
        default: throw LinkFailure.closed
        }
    }
}

extension LineDial {
    fileprivate func checked(_ answer: WebSocketChannel.Answer) throws -> LineTalker.Talk {
        try access.accept(answer.1)
        return try LineTalker.result(answer.0)
    }
}
