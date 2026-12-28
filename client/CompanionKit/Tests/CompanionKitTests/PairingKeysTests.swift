import Foundation
import Synchronization
import XCTest

import ClubmateProtocol
import ClubmateClient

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
            model.line = { _ in TestLine { _, _ in .array([]) } }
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
            if request.url?.path() == "/v2/pair" {
                await wait("pair")
                return (Data(#"{"token":"new","computer":{"id":"mac1","name":"Studio"}}"#.utf8), 200)
            }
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
        model.line = { _ in TestLine { _, _ in
            if holds.withLock({ hold in defer { hold = false }; return hold }) {
                await wait("old")
                throw ChannelError.revoked
            }
            return .array([])
        } }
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
        try await model.remove("mac1")
        gate?.resume()
        let older = await pairing.result
        XCTAssertThrowsError(try older.get())
        XCTAssertFalse(transport.requests.contains { $0.url?.path() == "/v2/pair" })
        XCTAssertEqual(store.computers, [])

        model.willReplace = nil
        _ = try await model.pair(link)
        XCTAssertEqual(try store.token(for: "mac1"), "new")
    }
}

extension PairingKeysTests {
    private func phone() throws -> CompanionModel {
        let store = ComputerStore(file: nil, vault: Vault())
        try store.save(Computer(id: "mac", name: "Studio", hosts: [], port: 47621), token: "t")
        return CompanionModel(store: store, transport: FakeTransport(), device: DeviceIdentity(id: "phone", name: "Phone", model: "iPhone"))
    }

    private func join(_ model: CompanionModel) throws -> ComputerConnection {
        let signedIn = try JSONDecoder().decode(ClientSignedIn.self, from: Data("""
        {"computer":{"id":"mac","name":"Studio"},"core":{"version":"1","protocol":1,"minProtocol":1},
         "subject":{"person":"owner","device":"phone","local":false,"kind":"client","rights":["work.see"]},"plugins":[],"caps":[]}
        """.utf8))
        let connection = try XCTUnwrap(model.connection("mac"))
        connection.received(signedIn, commands: [], sections: [], workspaces: [Workspace(id: "w", name: "First")])
        return connection
    }

    func testForgetClearsOriginalPushBeforeDetach() async throws {
        let phone = try phone()
        let calls = Recorder<String>()
        let channel = TestLine { _, args in
            if let value = args["args"]?["token"]?.stringValue { calls.add(value) }
            return .object([:])
        }
        phone.line = { _ in channel }
        phone.life = { if $0 == .removed("mac") { calls.add("removed") } }
        let connection = try join(phone)
        await connection.sendPushToken(PushToken(token: "abc", environment: "sandbox"))
        try await phone.remove("mac")
        await connection.sendPushToken(PushToken(token: "late", environment: "sandbox"))
        XCTAssertEqual(calls.values, ["abc", "", "removed"])
    }

    func testOfflineReportAndForget() async throws {
        let phone = try phone()
        let draft = ReportDraft(text: "New", files: [], mac: true)
        try phone.reports.save(draft, for: "mac")
        do {
            try await phone.sendReport(computer: "mac", draft: draft)
            XCTFail("offline")
        } catch RemoteError.notSent { }
        XCTAssertEqual(try phone.reports.load("mac"), draft)
        XCTAssertTrue(phone.queue.old.isEmpty)
        try await phone.remove("mac")
        XCTAssertNil(try phone.reports.load("mac"))
    }

    func testWaitingAtLaunchAndChangesOnOneLine() throws {
        let phone = try phone()
        let connection = try join(phone)
        let row = try XCTUnwrap(JSONDecoder().decode([JSONValue].self, from: fixture("agents-sessions")).first)
        let pending = JSONValue.object(["w": .object(["waiting": .array([row])])])
        XCTAssertNil(connection.listedAt)
        for _ in 0..<2 {
            let event: JSONValue = .object(["id": .string("n"), "workspace": .string("w"), "session": .string("agt_0000000000000001"),
                "request": .string("permission-3"), "ts": .string("2026-10-30T09:41:30Z"), "listed": .bool(true), "kind": .string("permission")])
            phone.inbox.replaceNotices([event], computer: "mac")
            connection.inboxActivity(pending, live: true)
            XCTAssertEqual(phone.inboxSplit().count, 1)
            XCTAssertTrue(phone.inboxSplit().past.isEmpty)
            XCTAssertNotNil(connection.listedAt)
            XCTAssertEqual(phone.needsYou().map { $0.session.id }, ["agt_0000000000000001"])
            XCTAssertEqual(phone.waitingCount(computer: "mac", workspace: "w"), 1)
            connection.inboxActivity(.object([:]), live: true)
            XCTAssertTrue(phone.needsYou().isEmpty)
            XCTAssertEqual(phone.inboxSplit().past.count, 1)
            phone.inbox.replaceNotices([], computer: "mac")
            XCTAssertEqual(phone.inboxSplit().count, 0)
            XCTAssertEqual(phone.waitingCount(computer: "mac", workspace: "w"), 0)
        }
    }
}
