import Foundation
import Synchronization
import XCTest

@testable import ClubmateKit

@MainActor
final class HealTests: XCTestCase {
    func testAStoreKeepsRetryingWhileTheCoreIsAliveButFailing() async throws {
        let base = try TestCore.makeTempDir()
        defer { try? FileManager.default.removeItem(at: base) }
        let paths = ClubmatePaths(state: base.appending(path: "state"), runtime: base.appending(path: "run"))
        for dir in [paths.runtime, paths.sessionsSocketDir] {
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        }
        let sections = Mutex(0)
        let core = try ScriptedCore(path: paths.coreSocket.path(percentEncoded: false)) { method in
            switch method {
            case "ui.sections":
                let call = sections.withLock { $0 += 1; return $0 }
                return call <= 2 ? #""error":{"code":-32000,"message":"plugins are restarting"}"# : #""result":[]"#
            case "ui.get": return #""result":[]"#
            case "ui.subscribe": return #""result":{"subscription":"sub_1"}"#
            case "ui.unsubscribe": return #""result":{}"#
            default: return ScriptedCore.notFound
            }
        }
        defer { withExtendedLifetime(core) {} }
        let client = CoreClient(connection: try await RPCConnection.connect(paths: paths))
        let store = WorkspaceUIStore(client: client, workspaceID: "")

        await store.attach(client)

        XCTAssertFalse(store.connected)
        try await waitUntil { store.connected }
        XCTAssertNil(store.failure)
        XCTAssertEqual(sections.withLock { $0 }, 3)
        await store.stop()
        await client.close()
    }
}
