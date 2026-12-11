import Foundation
import XCTest

import CompanionKit

@MainActor
final class ListCacheTests: XCTestCase {
    private let dir = URL.temporaryDirectory.appending(path: "list-cache-" + UUID().uuidString, directoryHint: .isDirectory)

    override func tearDown() {
        try? FileManager.default.removeItem(at: dir)
    }

    func testForgetDropsOneMacAndRefusesItsLateSaves() {
        let cache = ListCache(dir: dir)
        let keys = [ListCache.Key(computer: "m", workspace: "w", collection: "backlog"), ListCache.Key(computer: "m", workspace: "w2", collection: "backlog"), ListCache.Key(computer: "m2", workspace: "w", collection: "backlog")]
        for (value, key) in keys.enumerated() { cache.save(value, key) }
        XCTAssertEqual(keys.map { cache.load($0, as: Int.self) }, [0, 1, 2])
        cache.forget(computer: "m")
        cache.save(9, keys[0])
        XCTAssertEqual(keys.map { cache.load($0, as: Int.self) }, [nil, nil, 2])
        cache.allow(computer: "m")
        cache.save(9, keys[0])
        XCTAssertEqual(cache.load(keys[0], as: Int.self), 9)
    }

    func testStoredWritesLandInOrderBeforeALoadFromAnotherInstance() {
        let cache = ListCache(dir: dir)
        let key = ListCache.Key(computer: "m", workspace: "w", collection: "backlog")
        for value in 0..<50 { cache.store(value, key) }
        XCTAssertEqual(ListCache(dir: dir).load(key, as: Int.self), 49)
        cache.remove(key)
        XCTAssertNil(ListCache(dir: dir).load(key, as: Int.self))
    }

    func testRefreshAsksSinceTheCachedCursorBeforeTheCacheIsShown() async throws {
        let cache = ListCache(dir: dir)
        let sessions = ScriptedRunner(replies: [], sessions: [#"{"sessions":[{"id":"a","status":"done"}],"removed":[],"cursor":"e.3"}"#, #"{"sessions":[],"removed":[],"cursor":"e.4","delta":true}"#])
        await AgentsStore(workspace: "w", runner: sessions, computer: "m", cache: cache).refresh()
        let backlog = ScriptedRunner(replies: [], sessions: [#"{"tasks":[{"id":7,"title":"t","status":"todo"}],"removed":[],"cursor":"b.5"}"#, #"{"tasks":[],"removed":[],"cursor":"b.6","delta":true}"#])
        await BacklogStore(workspace: "w", runner: backlog, cache: cache, computer: "m").refresh()

        await AgentsStore(workspace: "w", runner: sessions, computer: "m", cache: cache).refresh()
        await BacklogStore(workspace: "w", runner: backlog, cache: cache, computer: "m").refresh()
        XCTAssertEqual(sessions.sessionArgs.last?["since"], .string("e.3"))
        XCTAssertEqual(backlog.sessionArgs.last?["since"], .string("b.5"))
    }

    func testAReplyIsNotReplacedByTheOlderCache() async throws {
        let cache = ListCache(dir: dir)
        let runner = ScriptedRunner(replies: [], sessions: [
            #"{"sessions":[{"id":"a","title":"Old","status":"done"}],"removed":[],"cursor":"e.1"}"#,
            #"{"sessions":[{"id":"a","title":"New","status":"done"}],"removed":[],"cursor":"e.2"}"#,
        ])
        await AgentsStore(workspace: "w", runner: runner, computer: "m", cache: cache).refresh()
        let store = AgentsStore(workspace: "w", runner: runner, computer: "m", cache: cache)
        await store.refresh()
        store.settle()
        XCTAssertEqual(store.session("a")?.title, "New")
    }

    func testRunRowsOfAListReplyShowAfterRestart() async throws {
        let cache = ListCache(dir: dir)
        let rows = #"[{"id":"a","status":"done"},{"id":"gr_1","kind":"run","workspace":"w","title":"Review gate","status":"waiting","run":{"id":"gr_1","title":"Review gate"}}]"#
        let runner = ScriptedRunner(replies: [], sessions: [rows, rows])
        await AgentsStore(workspace: "w", runner: runner, computer: "m", cache: cache).refresh()
        let store = AgentsStore(workspace: "w", runner: runner, computer: "m", cache: cache)
        await store.refresh()
        XCTAssertEqual(store.sessions.map(\.id), ["a", "gr_1"])
    }
}

@MainActor
private func settled(_ store: BacklogStore) -> BacklogStore {
    store.settle()
    return store
}

private struct Envelope: Codable {
    let tasks: JSONValue
    let at: Date
}
