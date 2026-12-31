import Foundation
import Synchronization
import XCTest
import ClubmateProtocol
@testable import ClubmateClient

private final class InterruptedVault: TokenVault {
    let base = MemoryTokenVault()
    let locked = Mutex(false)
    let stop = Mutex<Int?>(nil)
    let change = Mutex<(@Sendable () throws -> Void)?>(nil)

    func token(for id: String) throws -> String? {
        if locked.withLock({ $0 }) { throw CocoaError(.fileReadNoPermission) }
        return base.token(for: id)
    }

    private func boundary() throws {
        try stop.withLock {
            if let count = $0 {
                guard count > 0 else { throw CancellationError() }
                $0 = count - 1
            }
        }
    }

    func setToken(_ token: String, for id: String) throws {
        try boundary()
        base.setToken(token, for: id)
        try change.withLock { try $0?() }
        try boundary()
    }

    func removeToken(for id: String) throws {
        try boundary()
        base.removeToken(for: id)
        try boundary()
    }
}

@MainActor
final class TrustStoreTests: XCTestCase {
    // Encoded by main CompanionKit.Computer using its persist options.
    private let fixture = Data(#"""
[
  {
    "hosts" : [
      "100.64.0.7"
    ],
    "id" : "direct",
    "name" : "Studio",
    "pairedAt" : "2026-12-28T13:32:37Z",
    "path" : "auto",
    "port" : 47621
  },
  {
    "hosts" : [

    ],
    "id" : "relay",
    "name" : "Air",
    "pairedAt" : "2026-12-28T13:32:37Z",
    "path" : "auto",
    "port" : 47621,
    "relay" : {
      "key" : "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA",
      "kid" : "ae216c2ef5247a37",
      "url" : "https:\/\/relay.example.com"
    }
  }
]
"""#.utf8)
    private let key = Data(1...32)
    private let other = Data(2...33)

    private func directory() throws -> URL {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        addTeardownBlock { try FileManager.default.removeItem(at: folder) }
        return folder
    }

    private func candidate(_ id: String = "relay") -> Computer {
        var row = Computer(id: id, name: "Mac", hosts: [], port: 47621)
        row.key = Tunnel.encodeKey(key)
        return row
    }

    private func proof(_ attempt: PairingAttempt) throws -> LineAdmission {
        let json = #"{"machineGeneration":"m","deviceGeneration":"d","operation":"\#(attempt.operation.uuidString)"}"#
        return try JSONDecoder().decode(LineAdmission.self, from: Data(json.utf8))
    }

    func testMainFreezeAndCorruptNeighbor() throws {
        let file = try directory().appending(path: "computers")
        var rows = try XCTUnwrap(JSONSerialization.jsonObject(with: fixture) as? [[String: Any]])
        for (id, field, value) in [("bad", "port", "x" as Any), ("bad-key", "key", 1 as Any),
                                    ("broken", "key", "invalid" as Any), ("bad-route", "relay", false as Any)] {
            var row = rows[1]
            row["id"] = id
            row[field] = value
            rows.append(row)
        }
        let bytes = try JSONSerialization.data(withJSONObject: rows)
        try bytes.write(to: file)
        let vault = InterruptedVault()
        vault.locked.withLock { $0 = true }
        let store = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(store.damagedIDs, ["bad", "bad-key", "bad-route"])
        XCTAssertEqual(store.trust(for: "direct")?.source, .missing)
        XCTAssertEqual(store.trust(for: "broken")?.source, .damaged)
        XCTAssertThrowsError(try store.recoverMissingKey(key, for: "broken", confirmedID: "broken"))
        XCTAssertThrowsError(try store.setKey(key, for: "broken"))
        XCTAssertThrowsError(try store.setKey(key, for: "direct"))
        XCTAssertThrowsError(try store.recoverMissingKey(key, for: "direct", confirmedID: "relay"))
        XCTAssertEqual(try store.witnessKey(for: "relay"), key)
        XCTAssertEqual(store.trust(for: "relay")?.source, .relay)
        XCTAssertEqual(store.keys(for: "relay"), .unreadable)
        XCTAssertThrowsError(try store.signer(for: "relay"))
        XCTAssertNil(vault.base.token(for: "relay#device"))
        vault.locked.withLock { $0 = false }
        let route = try XCTUnwrap(store.computers.first { $0.id == "relay" }?.relay)
        XCTAssertThrowsError(try store.setRelay(route, for: "broken"))
        try store.recoverMissingKey(key, for: "direct", confirmedID: "direct")
        let wire = Data(#"{"machineGeneration":"m","deviceGeneration":"d","operation":"import"}"#.utf8)
        try store.acceptSignIn(JSONDecoder().decode(LineAdmission.self, from: wire), for: "relay", authenticatedBy: key, current: other)
        try store.seen("direct", at: .now)
        let reopened = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(reopened.state.original, bytes)
        XCTAssertEqual(reopened.damagedIDs, store.damagedIDs)
        XCTAssertEqual(reopened.trust(for: "relay")?.historicalKey, key)
        XCTAssertEqual(reopened.trust(for: "relay")?.currentKey, other)
        XCTAssertThrowsError(try reopened.setRelay(route, for: "relay"))
        XCTAssertNil(reopened.trust(for: "direct")?.historicalKey)
        XCTAssertThrowsError(try reopened.witnessKey(for: "direct"))
        try reopened.verify("direct", key: key)
        XCTAssertThrowsError(try reopened.verify("direct", key: other))
        XCTAssertThrowsError(try reopened.verify("broken", key: key))
    }

    func testSignerIsNeverSilentlyReplaced() throws {
        let file = try directory().appending(path: "computers")
        try fixture.write(to: file)
        let vault = MemoryTokenVault()
        let store = ComputerStore(file: file, vault: vault)
        vault.setToken("not base64", for: "relay#device")
        XCTAssertThrowsError(try store.signer(for: "relay"))
        XCTAssertEqual(vault.token(for: "relay#device"), "not base64")
        let first = try store.signer(for: "direct")
        let next = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(try next.signer(for: "direct").rawRepresentation, first.rawRepresentation)
        vault.removeToken(for: "direct#device")
        XCTAssertThrowsError(try next.signer(for: "direct"))
        XCTAssertNil(vault.token(for: "direct#device"))
    }

    private func seeded(_ file: URL, _ vault: InterruptedVault) throws -> ComputerStore {
        try fixture.write(to: file)
        vault.base.setToken("old", for: "relay")
        vault.base.setToken("ticket", for: "relay#relay")
        let store = ComputerStore(file: file, vault: vault)
        _ = try store.signer(for: "relay")
        return store
    }

    func testRestartAtBothSidesOfEveryVaultWrite() throws {
        for cut in 0...6 {
            let file = try directory().appending(path: "computers")
            let vault = InterruptedVault()
            let store = try seeded(file, vault)
            let first = try store.signer(for: "relay").rawRepresentation
            vault.stop.withLock { $0 = cut }
            do {
                let attempt = try store.beginPairing(candidate())
                try store.commit(attempt, proof: proof(attempt), hostKey: key, token: "new", relayTicket: "next")
                XCTAssertEqual(cut, 6)
            } catch is CancellationError { XCTAssertLessThan(cut, 6) }
            vault.stop.withLock { $0 = nil }
            let next = ComputerStore(file: file, vault: vault)
            XCTAssertEqual(try vault.token(for: "relay"), "old")
            XCTAssertEqual(try vault.token(for: "relay#relay"), "ticket")
            if cut < 6 {
                XCTAssertEqual(next.replacing("relay")?.isOpen, true)
                XCTAssertThrowsError(try next.closeReplacing("relay"))
                XCTAssertThrowsError(try next.putBack(nil, for: "relay"))
                XCTAssertThrowsError(try next.verify("relay", key: key))
                XCTAssertThrowsError(try next.token(for: "relay"))
                let pending = try XCTUnwrap(next.attempt(for: "relay"))
                try next.refused(pending)
                XCTAssertEqual(next.keys(for: "relay"), .ready(token: "old", relayTicket: "ticket"))
                XCTAssertEqual(try next.signer(for: "relay").rawRepresentation, first)
            } else {
                XCTAssertNil(next.replacing("relay"))
                XCTAssertEqual(next.keys(for: "relay"), .ready(token: "new", relayTicket: "next"))
                XCTAssertNotEqual(try next.signer(for: "relay").rawRepresentation, first)
                XCTAssertThrowsError(try next.witnessKey(for: "relay"))
            }
        }
    }

    func testProofAndStaleResultsCannotChangePairing() throws {
        let file = try directory().appending(path: "computers")
        let vault = InterruptedVault()
        let store = try seeded(file, vault)
        let a = try store.beginPairing(candidate())
        let b = try store.beginPairing(candidate(), superseding: a.operation)
        XCTAssertThrowsError(try store.refused(a))
        XCTAssertThrowsError(try store.commit(b, proof: proof(a), hostKey: key, token: "bad"))
        XCTAssertThrowsError(try store.commit(b, proof: proof(b), hostKey: other, token: "bad"))
        try store.refused(b)
        let next = ComputerStore(file: file, vault: vault)
        XCTAssertThrowsError(try next.verify("relay", key: key))
        XCTAssertEqual(next.replacing("relay")?.isOpen, true)
        let c = try next.beginPairing(candidate())
        let stale = ComputerStore(file: file, vault: vault)
        let signer = try stale.pairingSigner(c)
        try next.commit(c, proof: proof(c), hostKey: key, token: "current")
        XCTAssertThrowsError(try stale.commit(c, proof: proof(c), hostKey: key, token: "late"))
        XCTAssertEqual(next.keys(for: "relay"), .ready(token: "current", relayTicket: nil))
        XCTAssertEqual(try next.signer(for: "relay").rawRepresentation, signer.rawRepresentation)
        XCTAssertThrowsError(try next.save(candidate(), token: "bypass"))
        XCTAssertThrowsError(try next.verify("relay", key: other))
        try next.verify("relay", key: key)
    }

    func testFileFailureBeforeMarkAndBeforePublish() throws {
        let folder = try directory()
        let file = folder.appending(path: "computers")
        let backup = folder.appending(path: "saved")
        let vault = InterruptedVault()
        let store = try seeded(file, vault)
        try FileManager.default.moveItem(at: file, to: backup)
        XCTAssertThrowsError(try store.beginPairing(candidate()))
        try FileManager.default.moveItem(at: backup, to: file)
        XCTAssertEqual(try store.token(for: "relay"), "old")
        let attempt = try store.beginPairing(candidate())
        vault.change.withLock { $0 = { try FileManager.default.moveItem(at: file, to: backup) } }
        XCTAssertThrowsError(try store.commit(attempt, proof: proof(attempt), hostKey: key, token: "new"))
        vault.change.withLock { $0 = nil }
        try FileManager.default.moveItem(at: backup, to: file)
        let next = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(next.attempt(for: "relay"), attempt)
        XCTAssertThrowsError(try next.verify("relay", key: key))
        try next.commit(attempt, proof: proof(attempt), hostKey: key, token: "new")
        for cut in 0..<6 {
            vault.stop.withLock { $0 = cut }
            XCTAssertThrowsError(try next.cleanUp("relay"))
            let after = ComputerStore(file: file, vault: vault)
            XCTAssertEqual(try after.token(for: "relay"), "new")
        }
        vault.stop.withLock { $0 = nil }
        try next.cleanUp("relay")
        XCTAssertNil(try vault.token(for: "relay"))
        XCTAssertEqual(try next.token(for: "relay"), "new")
    }
}

extension TrustStoreTests {
    private func storage(_ folder: URL) throws -> Storage {
        try Storage(folder: folder, draftDelay: .seconds(600), fold: { screen, _ in screen })
    }

    private func typeAndQueue(_ storage: Storage, _ id: String) async throws -> ScreenRef {
        let ref = ScreenRef(workspace: WorkspaceRef(computer: id, workspace: "w"), route: "chat")
        let act = ScreenAct(workspace: "w", route: "chat", node: "send", action: "send", requestId: "request-" + id)
        var change = StorageChange()
        change.queued = [QueuedAction(act: act, computer: id, object: "session", title: "Send", at: .now, text: "queue\n" + id)]
        try await storage.apply(change)
        storage.type(ref, .string("draft\n" + id))
        return ref
    }

    func testWaitingThenConfirmOrStartFresh() async throws {
        for destination in ["original", "new"] {
            let folder = try directory()
            let known = folder.appending(path: "computer")
            try "original".write(to: known, atomically: true, encoding: .utf8)
            let first = try storage(folder)
            let old = try await typeAndQueue(first, "original")
            let history = try await first.localHistory()
            let waiting = try await first.switchLocal(from: history, to: "waiting", pending: true)
            XCTAssertEqual(waiting.references, LocalReferences(pending: "waiting", retired: ["original"]))
            let second = try storage(folder)
            let resumed = try await second.localHistory()
            XCTAssertEqual(resumed, waiting)
            _ = try await typeAndQueue(second, "waiting")
            let before = try await second.unsent(of: "waiting")
            XCTAssertEqual(before.drafts.map(\.value), [.string("draft\nwaiting")])
            let after = try await second.switchLocal(from: resumed, to: destination, pending: false)
            let third = try storage(folder)
            let saved = try await third.localHistory()
            XCTAssertEqual(saved, after)
            XCTAssertEqual(saved.active, destination)
            XCTAssertEqual(saved.references, LocalReferences(retired: ["original", "waiting"]))
            XCTAssertEqual(saved.retiredRequests, ["request-original", "request-waiting"])
            XCTAssertEqual(try String(contentsOf: known, encoding: .utf8), destination)
            let currentDraft = try await third.draft(old)
            XCTAssertNil(currentDraft)
            for id in saved.references.retired {
                let unsent = try await third.unsent(of: id)
                XCTAssertEqual(unsent.drafts.map(\.value), [.string("draft\n" + id)])
                XCTAssertEqual(unsent.actions.map(\.text), ["queue\n" + id])
                XCTAssertEqual(unsent.actions.map(\.id), ["request-" + id])
            }
            if destination == "original" {
                third.type(old, .string("fresh"))
                let both = try await third.unsent(of: "original")
                XCTAssertEqual(both.drafts.count, 2)
                let archived = try await third.retiredUnsent(of: "original")
                XCTAssertEqual(archived.drafts.map(\.value), [.string("draft\noriginal")])
                XCTAssertTrue(both.drafts.contains { $0.value == .string("draft\noriginal") })
            }
        }
    }

    func testReferenceAndKnownWriteFailures() async throws {
        let folder = try directory()
        let known = folder.appending(path: "computer")
        let store = try storage(folder)
        let history = try await store.localHistory()
        let previous = try await store.switchLocal(from: history, to: "waiting", pending: true)
        let ref = try await typeAndQueue(store, "waiting")
        let db = try Database(folder.appending(path: KeptStore.name), version: 1, schema: "", synchronous: "FULL")
        try db.run("CREATE TRIGGER stop BEFORE INSERT ON meta BEGIN SELECT RAISE(ABORT,'write failure'); END")
        do {
            try await store.switchLocal(from: previous, to: "new", pending: false)
            XCTFail("reference write succeeded")
        } catch is DatabaseError {}
        XCTAssertEqual(try String(contentsOf: known, encoding: .utf8), "waiting")
        let reopened = try storage(folder)
        let unchanged = try await reopened.localHistory()
        XCTAssertEqual(unchanged, previous)
        let draft = try await reopened.draft(ref)
        XCTAssertEqual(draft, .string("draft\nwaiting"))
        try db.run("DROP TRIGGER stop")
        let backup = folder.appending(path: "old")
        try FileManager.default.moveItem(at: known, to: backup)
        try FileManager.default.createDirectory(at: known, withIntermediateDirectories: false)
        do {
            try await reopened.switchLocal(from: previous, to: "new", pending: false)
            XCTFail("invalid known file")
        } catch is CocoaError {}
        try FileManager.default.removeItem(at: known)
        try FileManager.default.moveItem(at: backup, to: known)
        let retry = try storage(folder)
        let committed = try await retry.localHistory()
        XCTAssertEqual(committed.active, "new")
        XCTAssertEqual(committed.references.retired, ["waiting"])
        let repaired = try await retry.switchLocal(from: previous, to: "new", pending: false)
        XCTAssertEqual(repaired, committed)
        XCTAssertEqual(try String(contentsOf: known, encoding: .utf8), "new")
        let unsent = try await retry.unsent(of: "waiting")
        XCTAssertEqual(unsent.actions.first?.text, "queue\nwaiting")
        XCTAssertEqual(unsent.drafts.first?.value, .string("draft\nwaiting"))
    }
}

#if os(macOS)
private struct DiskVault: TokenVault {
    let directory: URL
    let cut: String?

    private func file(_ id: String) -> URL {
        directory.appending(path: Data(id.utf8).map { String(format: "%02x", $0) }.joined())
    }

    func token(for id: String) throws -> String? {
        do { return try String(contentsOf: file(id), encoding: .utf8) }
        catch let error as CocoaError where error.code == .fileReadNoSuchFile { return nil }
    }

    func stop(_ boundary: String) {
        if cut == boundary { kill(getpid(), SIGKILL) }
    }

    func setToken(_ token: String, for id: String) throws {
        let field = id.hasSuffix("#device") ? "signer" : id.hasSuffix("#relay") ? "ticket" : "token"
        stop("before-" + field)
        try token.write(to: file(id), atomically: true, encoding: .utf8)
        stop("after-" + field)
    }

    func removeToken(for id: String) throws { try FileManager.default.removeItem(at: file(id)) }
}

extension TrustStoreTests {
    func testProcessDeath() throws {
        let env = ProcessInfo.processInfo.environment
        if let root = env["CLUBMATE_TEST_PAIR_FOLDER"], let cut = env["CLUBMATE_TEST_PAIR_CUT"] {
            let folder = URL(filePath: root, directoryHint: .isDirectory)
            let vault = DiskVault(directory: folder, cut: cut)
            let store = ComputerStore(file: folder.appending(path: "computers"), vault: vault)
            vault.stop("before-mark")
            let attempt = try store.beginPairing(candidate())
            try store.commit(attempt, proof: proof(attempt), hostKey: key, token: "new", relayTicket: "next")
            vault.stop("after-switch")
            return XCTFail("No interruption")
        }
        for cut in ["before-mark", "before-signer", "after-signer", "before-token", "after-token",
                    "before-ticket", "after-ticket", "after-switch"] {
            let folder = try directory()
            let file = folder.appending(path: "computers")
            try fixture.write(to: file)
            let vault = DiskVault(directory: folder, cut: nil)
            try vault.setToken("old", for: "relay")
            try vault.setToken("ticket", for: "relay#relay")
            let before = ComputerStore(file: file, vault: vault)
            let signer = try before.signer(for: "relay").rawRepresentation
            let child = Process()
            child.executableURL = URL(filePath: "/usr/bin/xcrun")
            child.arguments = ["xctest", "-XCTest", "ClubmateClientTests.TrustStoreTests/testProcessDeath",
                               Bundle(for: TrustStoreTests.self).bundlePath]
            child.environment = env.merging(["CLUBMATE_TEST_PAIR_FOLDER": folder.path,
                                              "CLUBMATE_TEST_PAIR_CUT": cut]) { _, new in new }
            child.standardOutput = FileHandle.nullDevice
            try child.run()
            child.waitUntilExit()
            XCTAssertEqual(child.terminationStatus, SIGKILL, cut)
            let after = ComputerStore(file: file, vault: vault)
            XCTAssertTrue(after.isRead)
            XCTAssertEqual(try vault.token(for: "relay"), "old")
            switch cut {
            case "before-mark":
                XCTAssertEqual(try after.signer(for: "relay").rawRepresentation, signer)
                XCTAssertEqual(try after.token(for: "relay"), "old")
            case "after-switch":
                XCTAssertNotEqual(try after.signer(for: "relay").rawRepresentation, signer)
                XCTAssertEqual(after.keys(for: "relay"), .ready(token: "new", relayTicket: "next"))
            default:
                XCTAssertTrue(after.replacing("relay")?.isOpen == true, cut)
                XCTAssertThrowsError(try after.verify("relay", key: key))
                XCTAssertThrowsError(try after.token(for: "relay"))
            }
        }
    }
}
#endif

extension TrustStoreTests {
    func testDamagedModernRowAndExplicitRemoval() throws {
        let file = try directory().appending(path: "computers")
        let vault = InterruptedVault()
        let store = try seeded(file, vault)
        var snapshot = store.state
        snapshot.rows["direct"] = .bool(false)
        try JSONEncoder().encode(snapshot).write(to: file)
        let next = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(next.damagedIDs, ["direct"])
        try next.setPath(.relay, for: "relay")
        XCTAssertEqual(next.state.rows["direct"], .bool(false))
        try next.remove("relay")
        let reopened = ComputerStore(file: file, vault: vault)
        XCTAssertTrue(reopened.isRead)
        XCTAssertEqual(reopened.damagedIDs, ["direct"])
        XCTAssertNil(reopened.trust(for: "relay"))
        XCTAssertNil(try vault.token(for: "relay"))
        let original = try XCTUnwrap(reopened.state.original)
        let rows = try XCTUnwrap(JSONSerialization.jsonObject(with: original) as? [[String: Any]])
        XCTAssertEqual(rows.compactMap { $0["id"] as? String }, ["direct"])
    }

    func testNewPairingAndImportNeverBecomeWitnesses() throws {
        let file = try directory().appending(path: "computers")
        let vault = InterruptedVault()
        let store = ComputerStore(file: file, vault: vault)
        try store.save(candidate("import"), token: "imported")
        let refused = try store.beginPairing(candidate())
        try store.refused(refused)
        XCTAssertNil(store.trust(for: "relay"))
        let attempt = try store.beginPairing(candidate())
        try store.commit(attempt, proof: proof(attempt), hostKey: key, token: "paired")
        let next = ComputerStore(file: file, vault: vault)
        for id in ["import", "relay"] {
            XCTAssertThrowsError(try next.witnessKey(for: id))
            XCTAssertNil(next.trust(for: id)?.historicalKey)
            try next.verify(id, key: key)
        }
        XCTAssertEqual(try next.token(for: "import"), "imported")
        XCTAssertEqual(try next.token(for: "relay"), "paired")
    }
}

extension TrustStoreTests {
    func testReadOnlyProbeAndCancellationAfterSend() async throws {
        let file = try directory().appending(path: "computers")
        try fixture.write(to: file)
        let vault = MemoryTokenVault()
        let store = ComputerStore(file: file, vault: vault)
        let snapshot = try Data(contentsOf: file)
        XCTAssertThrowsError(try store.existingSigner(for: "relay"))
        XCTAssertNil(vault.token(for: "relay#device"))
        XCTAssertEqual(try Data(contentsOf: file), snapshot)
        let attempt = try store.beginPairing(candidate())
        let result = try proof(attempt)
        let task = Task { @MainActor in
            withUnsafeCurrentTask { $0?.cancel() }
            try store.commit(attempt, proof: result, hostKey: self.key, token: "new")
        }
        do {
            try await task.value
            XCTFail("Cancelled task published credentials")
        } catch is CancellationError {}
        let after = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(after.attempt(for: "relay"), attempt)
        XCTAssertThrowsError(try after.verify("relay", key: key))
        try after.commit(attempt, proof: result, hostKey: key, token: "new")
        let finished = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(finished.trust(for: "relay")?.operation, attempt.operation)
        XCTAssertEqual(finished.trust(for: "relay")?.generation, "d")
        XCTAssertEqual(finished.trust(for: "relay")?.machineGeneration, "m")
        XCTAssertEqual(try finished.existingSigner(for: "relay").rawRepresentation, try finished.signer(for: "relay").rawRepresentation)
    }
}

extension TrustStoreTests {
    private func damagedStore(_ vault: MemoryTokenVault) throws -> URL {
        let file = try directory().appending(path: "computers")
        var rows = try XCTUnwrap(JSONSerialization.jsonObject(with: fixture) as? [[String: Any]])
        var broken = rows[1]
        broken["id"] = "studio"
        broken["relay"] = false
        broken["activeBundle"] = "relay"
        rows.append(broken)
        try JSONSerialization.data(withJSONObject: rows).write(to: file)
        for id in ["studio", "relay"] {
            for suffix in ["", "#relay", "#device"] { vault.setToken(id + suffix, for: id + suffix) }
        }
        return file
    }

    func testRemoveDamagedAndPairAgain() throws {
        let vault = MemoryTokenVault()
        let file = try damagedStore(vault)
        let store = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(store.damagedIDs, ["studio"])
        try store.remove("studio")
        let next = ComputerStore(file: file, vault: vault)
        XCTAssertTrue(next.damagedIDs.isEmpty)
        for suffix in ["", "#relay", "#device"] {
            XCTAssertNil(vault.token(for: "studio" + suffix))
            XCTAssertEqual(vault.token(for: "relay" + suffix), "relay" + suffix)
        }
        let attempt = try next.beginPairing(candidate("studio"))
        try next.commit(attempt, proof: proof(attempt), hostKey: key, token: "fresh")
        XCTAssertEqual(try next.token(for: "studio"), "fresh")
    }
}

extension TrustStoreTests {
    func testFreshInvitationForSelectedDamageAcrossRestart() async throws {
        let vault = MemoryTokenVault()
        let file = try damagedStore(vault)
        let original = try Data(contentsOf: file)
        let folder = file.deletingLastPathComponent()
        let texts = try storage(folder)
        _ = try await typeAndQueue(texts, "studio")
        let before = try await texts.unsent(of: "studio")
        let store = ComputerStore(file: file, vault: vault)
        let fresh = candidate("studio")
        XCTAssertThrowsError(try store.beginPairing(fresh))
        XCTAssertThrowsError(try store.beginPairing(fresh, recovering: "relay"))
        XCTAssertThrowsError(try store.beginPairing(candidate(), recovering: "studio"))
        XCTAssertThrowsError(try store.save(fresh, token: "bypass"))
        let a = try store.beginPairing(fresh, recovering: "studio")
        let pending = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(pending.damagedIDs, ["studio"])
        XCTAssertEqual(pending.attempt(for: "studio"), a)
        XCTAssertThrowsError(try pending.verify("studio", key: key))
        XCTAssertThrowsError(try pending.token(for: "studio"))
        XCTAssertThrowsError(try pending.witnessKey(for: "studio"))
        try pending.setPath(.relay, for: "relay")
        try pending.refused(a)
        let refused = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(refused.damagedIDs, ["studio"])
        try refused.cleanUp("studio")
        XCTAssertNil(vault.token(for: ComputerStore.deviceKey(a.pendingBundle)))
        XCTAssertEqual(refused.state.original, original)
        XCTAssertNil(refused.trust(for: "studio"))
        XCTAssertEqual(vault.token(for: "studio"), "studio")
        let b = try refused.beginPairing(fresh, recovering: "studio")
        XCTAssertThrowsError(try refused.commit(a, proof: proof(a), hostKey: key, token: "late"))
        XCTAssertThrowsError(try refused.commit(b, proof: proof(b), hostKey: other, token: "wrong"))
        let resumed = ComputerStore(file: file, vault: vault)
        try resumed.commit(b, proof: proof(b), hostKey: key, token: "fresh")
        try resumed.cleanUp("studio")
        let after = ComputerStore(file: file, vault: vault)
        XCTAssertTrue(after.damagedIDs.isEmpty)
        XCTAssertNil(after.trust(for: "studio")?.historicalKey)
        XCTAssertThrowsError(try after.witnessKey(for: "studio"))
        XCTAssertEqual(after.trust(for: "studio")?.operation, b.operation)
        XCTAssertEqual(try after.token(for: "studio"), "fresh")
        XCTAssertNil(vault.token(for: "studio"))
        XCTAssertEqual(try after.token(for: "relay"), "relay")
        XCTAssertEqual(after.computers.first { $0.id == "relay" }?.path, .relay)
        try after.verify("studio", key: key)
        let recovered = try await storage(folder).unsent(of: "studio")
        XCTAssertEqual(recovered, before)
    }

    func testDamagedModernInputStaysOpaqueUntilExplicitRemoval() throws {
        let vault = MemoryTokenVault()
        let file = try damagedStore(vault)
        var snapshot = ComputerStore(file: file, vault: vault).state
        let untrusted = JSONValue.object(["activeBundle": .string("relay")])
        snapshot.rows["direct"] = untrusted
        try JSONEncoder().encode(snapshot).write(to: file)
        let store = ComputerStore(file: file, vault: vault)
        let attempt = try store.beginPairing(candidate("direct"), recovering: "direct")
        let next = ComputerStore(file: file, vault: vault)
        try next.refused(attempt)
        XCTAssertEqual(next.state.rows["direct"], untrusted)
        let retry = try next.beginPairing(candidate("direct"), recovering: "direct")
        try next.remove("direct")
        let final = ComputerStore(file: file, vault: vault)
        XCTAssertNil(final.state.rows["direct"])
        XCTAssertEqual(final.damagedIDs, ["studio"])
        XCTAssertNil(vault.token(for: ComputerStore.deviceKey(retry.pendingBundle)))
        XCTAssertEqual(try final.token(for: "relay"), "relay")
        XCTAssertThrowsError(try final.commit(retry, proof: proof(retry), hostKey: key, token: "late"))
    }
}
