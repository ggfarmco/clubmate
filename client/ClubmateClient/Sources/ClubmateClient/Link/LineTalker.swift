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
        let timeout: Duration = if case .relay = route { LineDial.relayTimeout } else { ConnectionCheck.streamTimeout }
        let seconds = Int(timeout.components.seconds)
        // No step before this one reached an HTTPS address, so silence there does not mean a connection.
        let nothing: LinkFailure = if case .host(let host) = route, dial.policy.https(host) != nil { .noAnswer(seconds) } else { .silent(seconds) }
        return try await within(timeout, or: nothing) {
            let response: WebSocketChannel.Answer
            switch route {
            case .host(let host):
                let url = try await dial.policy.endpoint(host, port: dial.port, probe: dial.resolver)
                response = try await WebSocketChannel.call(url, key: key, inner: dial.access.request)
            case .relay(let tunnel):
                response = try await tunnel.protectedCall(dial.access.request)
            case .local: throw LinkFailure.noAddress
            }
            try dial.access.accept(response.1)
            return try Self.result(response.0)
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
        case "coreSilent": return Talk(failure: .other("Clubmate's core didn't answer."))
        default: throw LinkFailure.closed
        }
    }
}
