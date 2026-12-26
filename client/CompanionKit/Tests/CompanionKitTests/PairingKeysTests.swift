import Foundation
import Synchronization
import XCTest

import ClubmateProtocol

@testable import CompanionKit

@MainActor
final class PairingKeysTests: XCTestCase {
    private final class Vault: TokenVault {
        struct Locked: Error {}
        let items = Mutex<[String: String]>([:])
        let isLocked = Mutex(false)

        func token(for id: String) throws -> String? {
            if isLocked.withLock({ $0 }) { throw Locked() }
            return items.withLock { $0[id] }
        }

        func setToken(_ token: String, for id: String) { items.withLock { $0[id] = token } }
        func removeToken(for id: String) { items.withLock { $0[id] = nil } }
    }

    /// An access key that is lost or cannot be read says nothing about the access: the Mac is not asked without it, and waiting work is not refused.
    func testAnAccessKeyThatIsNotThereIsNotARevoke() async throws {
        for isThere in [false, true] {
            let vault = Vault(), store = ComputerStore(file: nil, vault: vault)
            let computer = Computer(id: "mac1", name: "Studio", hosts: ["100.64.0.1"], port: 47621)
            try store.save(computer, token: "t")
            if isThere { vault.isLocked.withLock { $0 = true } } else { vault.removeToken(for: "mac1") }
            let transport = FakeTransport(reply: { request in
                request.value(forHTTPHeaderField: "Authorization") == "Bearer t" ? (FakeTransport.result(helloJSON), 200) : (Data(), 401)
            })
            let device = DeviceIdentity(id: "d", name: "Phone", model: "iPhone")
            let model = CompanionModel(store: store, transport: transport, device: device, sleep: { _ in try await Task.sleep(for: .milliseconds(5)) })
            let link = Connection(computer: computer, store: store, identity: device, device: .phone, app: ClientApp(build: "1"), transport: transport)
            var revokes = 0
            link.observe { if case .revoked = $0 { revokes += 1 } }
            model.start()
            link.start()
            let connection = try XCTUnwrap(model.connection("mac1"))
            try await waitUntil { link.failure != nil }

            _ = try? await connection.uiSections()
            let access = await connection.access()
            XCTAssertEqual(access, .unknown)
            XCTAssertEqual(revokes, 0)
            XCTAssertEqual(transport.requests.count, 0)
            let reason = "This iPhone can't read its access key"
            XCTAssertEqual(connection.link.state, isThere ? .offline(reason) : .unpaired)
            XCTAssertEqual(link.status.state, isThere ? .offline(reason) : .unpaired)

            vault.isLocked.withLock { $0 = false }
            vault.setToken("t", for: "mac1")
            model.reconnectAll()
            let again = await connection.access()
            XCTAssertEqual(again, .valid)
            link.stop()
            model.disconnectAll()
        }
    }

    /// The Mac replaces the token before it answers a new pairing, so it refuses the old one because of that: before the answer arrives, or with an old request that ends after it.
    func testANewPairingIsNotARevoke() async throws {
        let store = ComputerStore(file: nil, vault: Vault())
        let computer = Computer(id: "mac1", name: "Studio", hosts: ["100.64.0.1"], port: 47621)
        try store.save(computer, token: "old")
        let gates = Mutex<[String: CheckedContinuation<Void, Never>]>([:])
        let wait: @Sendable (String) async -> Void = { name in
            await withCheckedContinuation { gate in gates.withLock { $0[name] = gate } }
        }
        let open: (String) -> Void = { name in gates.withLock { $0.removeValue(forKey: name) }?.resume() }
        let holds = Mutex(false)
        let transport = FakeTransport(reply: { request in
            if request.url?.path() == "/v1/pair" {
                await wait("pair")
                return (Data(#"{"token":"new","computer":{"id":"mac1","name":"Studio"}}"#.utf8), 200)
            }
            if FakeTransport.rpc(request) == "hello" { return (FakeTransport.result(helloJSON), 200) }
            if holds.withLock({ hold in defer { hold = false }; return hold }) { await wait("old") }
            return (Data(), 401)
        })
        let device = DeviceIdentity(id: "d", name: "Phone", model: "iPhone")
        let model = CompanionModel(store: store, transport: transport, device: device)
        let link = Connection(computer: computer, store: store, identity: device, device: .phone, app: ClientApp(build: "1"), transport: transport, policy: .tailnetAndLoopback)
        var isRefused = false
        link.observe { if case .revoked = $0 { isRefused = true } }
        model.willReplace = { _, isRevoked in { if isRevoked { isRefused = true } } }
        model.life = { life in
            if case .paused = life { link.stop() }
        }
        let old = try XCTUnwrap(model.connection("mac1"))
        holds.withLock { $0 = true }
        let late = Task { try? await old.uiSections() }
        try await waitUntil { gates.withLock { $0["old"] != nil } }

        let pairing = Task { try await model.pair(PairingLink(code: "ABCDEF", hosts: ["100.64.0.1"], port: 47621, computerID: "mac1", computerName: "Studio", expiresAt: .distantFuture)) }
        try await waitUntil { gates.withLock { $0["pair"] != nil } }
        let asked = transport.requests.count
        model.reconnectAll()
        link.start()
        link.retry()
        _ = try? await old.uiSections()
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(transport.requests.count, asked)

        open("pair")
        _ = try await pairing.value
        open("old")
        _ = await late.value
        XCTAssertFalse(isRefused)
        XCTAssertNil(old.revokedBy)
        XCTAssertNil(store.replacing("mac1"))
        model.disconnectAll()
    }

    /// Forget ends a pairing that has not asked the Mac yet, and a new one works.
    func testAForgottenMacIsNotPairedByAnOlderPairing() async throws {
        let store = ComputerStore(file: nil, vault: Vault())
        try store.save(Computer(id: "mac1", name: "Studio", hosts: ["100.64.0.1"], port: 47621), token: "old")
        let transport = FakeTransport(reply: { _ in (Data(#"{"token":"new","computer":{"id":"mac1","name":"Studio"}}"#.utf8), 200) })
        let model = CompanionModel(store: store, transport: transport, device: DeviceIdentity(id: "d", name: "Phone", model: "iPhone"))
        let link = PairingLink(code: "ABCDEF", hosts: ["100.64.0.1"], port: 47621, computerID: "mac1", computerName: "Studio", expiresAt: .distantFuture)
        var gate: CheckedContinuation<Void, Never>?
        model.willReplace = { _, _ in
            await withCheckedContinuation { gate = $0 }
            return {}
        }
        let pairing = Task { try await model.pair(link) }
        try await waitUntil { gate != nil }
        try model.remove("mac1")
        gate?.resume()
        let older = await pairing.result
        XCTAssertThrowsError(try older.get())
        XCTAssertFalse(transport.requests.contains { $0.url?.path() == "/v1/pair" })
        XCTAssertEqual(store.computers, [])

        model.willReplace = nil
        _ = try await model.pair(link)
        XCTAssertEqual(try store.token(for: "mac1"), "new")
    }
}
