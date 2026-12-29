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
            var computer = mac
            computer.key = try link().publicKey.map(Tunnel.encodeKey)
            try store.save(computer, token: "t")
            let kept = vault.items.withLock { $0 }
            if isThere { vault.isLocked.withLock { $0 = true } } else { vault.items.withLock { $0 = [:] } }
            let transport = FakeTransport(reply: { request in
                request.value(forHTTPHeaderField: "Authorization") == "Bearer t" ? (FakeTransport.result(helloJSON), 200) : (Data(), 401)
            })
            let model = CompanionModel(store: store, device: device, sleep: { _ in try await Task.sleep(for: .milliseconds(5)) })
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
            vault.items.withLock { $0 = kept }
            model.reconnectAll()
            model.line = { _ in TestLine { _, _ in .array([]) } }
            let again = await connection.access()
            XCTAssertEqual(again, .valid)
            link.stop()
            model.disconnectAll()
        }
    }

    private let device = DeviceIdentity(id: "d", name: "Phone", model: "iPhone")
    private let mac = Computer(id: "mac1", name: "Studio", hosts: ["100.64.0.1"], port: 47621)

    private func link() throws -> PairingLink {
        try PairingLink.parse("clubmate://pair?v=3&c=ABCDEF&h=100.64.0.1&id=mac1&n=Studio&k=B6N8vBQgk8i3VdwbEOhstCY3StFqqFPtC9_AsrhtHHw&e=\(Int(Date.now.timeIntervalSince1970) + 200)")
    }

    private func begin(_ link: PairingLink, _ pending: UUID?, _ store: ComputerStore) throws -> PairingAttempt {
        var computer = Computer(id: link.computerID, name: link.computerName, hosts: link.hosts, port: link.port)
        computer.key = Tunnel.encodeKey(try XCTUnwrap(link.publicKey))
        return try store.beginPairing(computer, superseding: pending)
    }

    private func commit(_ attempt: PairingAttempt, _ link: PairingLink, _ store: ComputerStore) throws -> Computer {
        let proof = try JSONDecoder().decode(LineAdmission.self, from: Data(#"{"machineGeneration":"m","deviceGeneration":"g","operation":"\#(attempt.operation)"}"#.utf8))
        try store.commit(attempt, proof: proof, hostKey: try XCTUnwrap(link.publicKey), token: "new")
        return try XCTUnwrap(attempt.candidate)
    }

    /// The Mac replaces the token before it answers a new pairing, so it refuses the old one because of that: before the answer arrives, or with an old request that ends after it.
    func testANewPairingIsNotARevoke() async throws {
        let store = ComputerStore(file: nil, vault: Vault()), link = try link()
        try store.save(mac, token: "old")
        try store.setPath(.tailnet, for: "mac1")
        let model = CompanionModel(store: store, device: device)
        var gates: [String: CheckedContinuation<Void, Never>] = [:]
        model.exchange = { [self] link, _, pending in
            let attempt = try begin(link, pending, store)
            await withCheckedContinuation { gates["pair"] = $0 }
            return try commit(attempt, link, store)
        }
        var isRefused = false, lives: [LinkLife] = []
        model.willReplace = { _, isRevoked in { if isRevoked { isRefused = true } } }
        model.life = { lives.append($0) }
        let old = try XCTUnwrap(model.connection("mac1"))
        let holds = Mutex(true), asked = Mutex(0)
        let gate = AsyncStream<Void>.makeStream()
        model.line = { _ in TestLine { _, _ in
            asked.withLock { $0 += 1 }
            if holds.withLock({ hold in defer { hold = false }; return hold }) {
                for await _ in gate.stream { break }
                throw ChannelError.revoked
            }
            return .array([])
        } }
        let late = Task { try? await old.uiSections() }
        try await waitUntil { asked.withLock { $0 } == 1 }

        let pairing = Task { try await model.pair(link) }
        try await waitUntil { gates["pair"] != nil }
        XCTAssertEqual(lives, [.paused("mac1")])
        let before = asked.withLock { $0 }
        _ = try? await old.uiSections()
        XCTAssertEqual(asked.withLock { $0 }, before)

        gates["pair"]?.resume()
        _ = try await pairing.value
        gate.continuation.yield()
        _ = await late.value
        XCTAssertFalse(isRefused)
        XCTAssertNil(old.revokedBy)
        XCTAssertFalse(model.isUnfinished("mac1"))
        XCTAssertEqual(model.computers.first?.path, .tailnet)
        XCTAssertEqual(try store.token(for: "mac1"), "new")
    }

    /// With no answer nobody knows which token the Mac holds: the lines and the waiting work stay closed, also after a restart, until one more pairing.
    func testAPairingWithNoAnswerStaysClosedUntilTheNextOne() async throws {
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: file) }
        let vault = Vault()
        var store = ComputerStore(file: file, vault: vault)
        try store.save(mac, token: "old")
        for isRestarted in [false, true] {
            if isRestarted { store = ComputerStore(file: file, vault: vault) }
            let model = CompanionModel(store: store, device: device)
            var lives: [LinkLife] = []
            model.life = { lives.append($0) }
            model.line = { _ in TestLine { _, _ in .array([]) } }
            model.start()
            XCTAssertEqual(model.connection("mac1")?.link.state == .unpaired, isRestarted)
            model.exchange = { [self, store] link, _, pending in
                _ = try begin(link, pending, store)
                throw URLError(.timedOut)
            }
            do {
                _ = try await model.pair(try link())
                XCTFail("no answer")
            } catch { XCTAssertEqual(error as? AdmissionProblem, .pending) }
            XCTAssertFalse(lives.contains(.resumed("mac1")))
            XCTAssertEqual(model.connection("mac1")?.link.state, .unpaired)
            do {
                _ = try await model.connection("mac1")?.uiSections()
                XCTFail("closed")
            } catch {}
            guard isRestarted else { continue }
            model.exchange = { [self, store] link, _, pending in try commit(begin(link, pending, store), link, store) }
            _ = try await model.pair(try link())
            XCTAssertTrue(lives.contains(.attached("mac1")))
            _ = try await model.connection("mac1")?.uiSections()
        }
    }

    /// Forget ends a pairing that has not asked the Mac yet, and a new one works.
    func testAForgottenMacIsNotPairedByAnOlderPairing() async throws {
        let store = ComputerStore(file: nil, vault: Vault()), link = try link()
        try store.save(mac, token: "old")
        let model = CompanionModel(store: store, device: device)
        var asked = 0
        model.exchange = { [self] link, _, pending in
            asked += 1
            return try commit(begin(link, pending, store), link, store)
        }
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
        XCTAssertEqual(asked, 0)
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
        return CompanionModel(store: store, device: DeviceIdentity(id: "phone", name: "Phone", model: "iPhone"))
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
