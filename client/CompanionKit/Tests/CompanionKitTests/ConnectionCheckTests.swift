import Foundation
import XCTest

import CompanionKit

private struct FakeProbe: NetworkProbe {
    var mine: [String] = ["100.64.0.9"]
    var names: [String: ResolveResult] = [:]
    var ports: [String: ConnectResult] = [:]

    func tailnetAddresses() -> [String] { mine }
    func resolve(_ name: String) async -> ResolveResult { names[name] ?? .failed("unknown") }
    func connect(host: String, port: Int, timeout: Duration) async -> ConnectResult { ports[host] ?? .open }
}

@MainActor
final class ConnectionLogTests: XCTestCase {
    func testFailedConnectKeepsEachHostsErrorThenTheSuccessAndSurvivesARelaunch() async throws {
        let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        let computer = Computer(id: "mac1", name: "Mac", hosts: ["100.64.0.1", "fd7a:115c:a1e0::1"], port: 47621)
        let refused = URLError(.cannotConnectToHost, userInfo: [NSUnderlyingErrorKey: NSError(domain: NSPOSIXErrorDomain, code: 61)])
        let up = Recorder<Bool>()
        let transport = FakeTransport(reply: { request in
            guard up.values.count > 0 else { throw request.url?.host() == "100.64.0.1" ? refused : URLError(.timedOut) }
            return (FakeTransport.result(FakeTransport.rpc(request) == "workspaces" ? workspacesJSON : helloJSON), 200)
        }, stream: { _ in (200, AsyncThrowingStream { $0.yield(Data(": connected\n\n".utf8)) }) })
        let connection = ComputerConnection(computer: computer, token: "secret-token", transport: transport, cache: ListCache(dir: dir), sleep: { _ in up.add(true) })
        connection.start()
        try await waitUntil { connection.state == .online }
        connection.stop()

        let attempts = connection.log.attempts
        XCTAssertEqual(attempts.map(\.title), ["Failed at hello", "Connected"])
        XCTAssertEqual(attempts[0].tries.map(\.host), ["100.64.0.1", "fd7a:115c:a1e0::1"])
        XCTAssertTrue(attempts[0].tries[0].outcome.hasPrefix("URLError -1004"), attempts[0].tries[0].outcome)
        XCTAssertTrue(attempts[0].tries[0].outcome.hasSuffix("POSIX 61 · Connection refused"), attempts[0].tries[0].outcome)
        XCTAssertTrue(attempts[0].tries[1].outcome.hasPrefix("URLError -1001"), attempts[0].tries[1].outcome)
        XCTAssertEqual(attempts[0].streak, 1)
        XCTAssertEqual(attempts[1].host, "100.64.0.1")
        XCTAssertFalse(connection.log.text.contains("secret-token"))

        let relaunched = ComputerConnection(computer: computer, token: "secret-token", transport: transport, cache: ListCache(dir: dir))
        XCTAssertEqual(relaunched.log.attempts.map(\.id), attempts.map(\.id))
        XCTAssertEqual(relaunched.log.attempts.map(\.tries), attempts.map(\.tries))
    }

    func testARevokeMidAttemptLeavesNothingForALaterStopToLog() async throws {
        let transport = FakeTransport(reply: { request in
            guard FakeTransport.rpc(request) == "hello" else { return (Data(), 401) }
            try await Task.sleep(for: .seconds(3600))
            return (Data(), 500)
        })
        let connection = ComputerConnection(computer: Computer(id: "mac1", name: "Mac", hosts: ["100.64.0.1"], port: 47621), token: "t", transport: transport)
        connection.start()
        try await waitUntil { transport.requests.count == 1 }
        _ = try? await connection.command("agents.sessions", workspace: nil, args: nil)
        XCTAssertEqual(connection.state, .unauthorized)
        connection.stop()

        XCTAssertEqual(connection.log.attempts, [])
    }

    func testRepeatedFailuresFoldIntoOneEntryAndTheRingKeepsTheNewest() {
        var log = ConnectionLog()
        let failure = ConnectionAttempt(at: .now, step: .hello, ok: false, milliseconds: 4000, error: "URLError -1001", tries: [HostTry(host: "100.64.0.1", milliseconds: 4000, outcome: "URLError -1001", ok: false)])
        for _ in 0..<3 { log.record(failure) }
        XCTAssertEqual(log.attempts.count, 1)
        XCTAssertEqual(log.attempts[0].repeats, 3)
        XCTAssertEqual(log.attempts[0].streak, 3)

        for index in 0..<60 {
            log.record(ConnectionAttempt(at: .now, step: .hello, ok: index.isMultiple(of: 2), milliseconds: index))
        }
        XCTAssertEqual(log.attempts.count, ConnectionLog.capacity)
        XCTAssertEqual(log.attempts.last?.milliseconds, 59)
    }
}

@MainActor
final class ConnectionCheckTests: XCTestCase {
    private let token = "t"

    private func stream() -> FakeTransport {
        FakeTransport(reply: { request in
            request.value(forHTTPHeaderField: "Authorization") == "Bearer t" ? (FakeTransport.result(helloJSON), 200) : (Data(), 401)
        }, stream: { _ in (200, AsyncThrowingStream { $0.yield(Data(": connected\n\n".utf8)) }) })
    }

    private func relayCheck(_ relay: FakeRelay, passed: @escaping @MainActor () -> Void = {}) -> ConnectionCheck {
        let pub = relay.privateKey.publicKey.rawRepresentation
        let route = ConnectionCheck.Relay(url: URL(string: "https://relay.example")!, macKey: pub, kid: Tunnel.keyID(pub), ticket: "cmk_t", computer: "mac1")
        return ConnectionCheck(hosts: [], port: 47621, token: token, transport: relay.transport, policy: .tailnet, probe: FakeProbe(mine: []), relay: route, macName: "Mac Studio", first: .relay, passed: passed)
    }
}
