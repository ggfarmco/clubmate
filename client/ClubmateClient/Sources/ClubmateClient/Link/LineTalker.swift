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
    private let app: ClientApp

    init(socket: String, app: ClientApp) {
        self.socket = socket
        self.app = app
        dial = .failure(.noAddress)
    }

    init(dial: Result<LineDial, LinkFailure>, app: ClientApp) {
        socket = ""
        self.app = app
        self.dial = dial.map { dial in
            var dial = dial
            dial.access.probe = true
            return dial
        }
    }

    private struct Talk: CheckTalk {
        let line: CoreLine
        let app: ClientApp
        let life: Task<LinkFailure, Never>
        let plugins: [ClientPlugin]?

        func live() async throws -> [ClientPlugin] {
            if let plugins { return plugins }
            return try await line.signIn(app, timeout: ConnectionCheck.streamTimeout).plugins
        }

        func close() async {
            await line.close()
        }
    }

    func open(_ route: CheckRoute) async throws -> any CheckTalk {
        switch route {
        case .local: return try await openLocal()
        case .host(let host): return try await talk { try await $0.direct(host) }
        case .relay(let tunnel): return try await talk { try await $0.relay(tunnel) }
        }
    }

    private func talk(_ open: (LineDial) async throws -> CoreLine) async throws -> any CheckTalk {
        let line = try await open(try dial.get())
        return Talk(line: line, app: app, life: Task { await line.run() }, plugins: nil)
    }

    private func openLocal() async throws -> any CheckTalk {
        #if os(macOS)
        let line = CoreLine(try UnixChannel(path: socket))
        let life = Task { await line.run() }
        do {
            let answer = try await line.signIn(app, timeout: ConnectionCheck.streamTimeout)
            return Talk(line: line, app: app, life: life, plugins: answer.plugins)
        } catch {
            await line.close()
            throw LinkFailure.from(error).onThisMac
        }
        #else
        throw LinkFailure.noAddress
        #endif
    }
}
