import Foundation
import Observation

import ClubmateProtocol

/// The numbers of the tasks for the links of a chat, and Send again for an entry of the old queue. Backlog itself is screens of the plugin.
@MainActor
@Observable
public final class BacklogStore {
    private static let doneLimit = 50

    private let workspace: String
    private let queue: ActionQueue
    private var list = SyncedList<BacklogTask>()
    private var syncedAt: Date?
    public private(set) var fetched = false
    @ObservationIgnored private weak var runner: (any CommandRunner)?
    @ObservationIgnored private let cache: ListCache
    @ObservationIgnored private let key: ListCache.Key
    @ObservationIgnored private let offMain = OffMain()
    @ObservationIgnored private let computer: String
    @ObservationIgnored private let queues: @MainActor () -> Bool
    @ObservationIgnored private let retry: @MainActor () -> Void
    @ObservationIgnored private let sleep: @Sendable (Duration) async throws -> Void
    @ObservationIgnored private let saves = SaveThrottle()
    @ObservationIgnored private var legacy = false
    @ObservationIgnored private var inflight = false
    @ObservationIgnored private var again = false
    @ObservationIgnored private var waiters: [CheckedContinuation<Void, Never>] = []
    @ObservationIgnored private let cached = CacheAdoption<Cached>()

    public init(workspace: String, runner: any CommandRunner, queue: ActionQueue = ActionQueue(file: nil), cache: ListCache = ListCache(dir: nil), computer: String = "", queues: @escaping @MainActor () -> Bool = { false }, retry: @escaping @MainActor () -> Void = {}, sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }) {
        self.workspace = workspace
        self.runner = runner
        self.queue = queue
        self.cache = cache
        self.computer = computer
        self.queues = queues
        self.retry = retry
        self.sleep = sleep
        key = ListCache.Key(computer: computer, workspace: workspace, collection: "backlog")
        cached.expect(cache.loadOffMain(key, as: Snapshot.self) { saved in
            (try? SyncedList<BacklogTask>(rows: saved.tasks.arrayValue ?? [], cursor: saved.cursor)).map { Cached(list: $0, at: saved.at) }
        })
        if cached.pending { Task { [weak self] in await self?.awaitCache() } }
    }

    public func settle() {
        cached.settle(adopt)
    }

    private func awaitCache() async {
        await cached.wait(adopt)
    }

    private func adopt(_ value: Cached?) {
        guard let value, !fetched else { return }
        list = value.list
        syncedAt = value.at
    }

    public func task(_ id: Int) -> BacklogTask? {
        list.items.first { $0.id == id }
    }

    public func detail(link target: String) -> String? {
        guard let id = MarkdownTaskLink.id(target), !fetched || task(id) != nil else { return nil }
        return String(id)
    }

    public func handle(_ signal: ConnectionSignal) {
        switch signal {
        case .online:
            legacy = false
            Task { await refresh() }
        case .event(let event) where event.topic == Topic.backlogChanged:
            let target = event.payload["workspace"]?.stringValue ?? event.workspace
            guard target.isEmpty || target == workspace else { return }
            Task { await refresh() }
        case .event:
            break
        }
    }

    public func refresh() async {
        guard !inflight else {
            again = true
            await withCheckedContinuation { waiters.append($0) }
            return
        }
        inflight = true
        repeat {
            again = false
            await load()
        } while again
        inflight = false
        let done = waiters
        waiters = []
        done.forEach { $0.resume() }
    }

    public func sendAgain(_ item: QueuedAction) async throws {
        guard item.canResend else { return }
        if !queues() { await refresh() }
        guard let live = queue.items.first(where: { $0.id == item.id && $0.canResend }) else { return }
        let resent = QueuedAction(computer: live.computer, workspace: live.workspace, command: live.command, args: live.args ?? .object([:]), target: live.target, title: live.title, text: live.text, seen: SyncCursor.newer(live.seen, current: list.cursor) ?? live.seen)
        guard try await replace(live, by: resent) != nil else { return }
        await refresh()
    }

    private func replace(_ old: QueuedAction, by item: QueuedAction) async throws -> JSONValue? {
        do {
            return try await submit(item, replacing: old.id)
        } catch {
            queue.restore(old)
            throw error
        }
    }

    private func submit(_ item: QueuedAction, replacing old: String) async throws -> JSONValue? {
        guard let runner else { return nil }
        let offline = queues()
        guard let result = try await queue.submit(item, runner: runner, queues: offline, replacing: old) else {
            if queue.items.contains(where: { $0.id == item.id && $0.failure != nil }) {
                await refresh()
                return nil
            }
            if !offline {
                Task { [sleep, retry] in
                    try? await sleep(ActionQueue.retryDelay)
                    retry()
                }
            }
            return nil
        }
        return result
    }

    private func load() async {
        await awaitCache()
        guard let runner else { return }
        do {
            var open: [JSONValue]?
            if !legacy {
                let reply = try await runner.command(BacklogCommand.list, workspace: workspace, args: .object(["since": .string(list.cursor ?? ""), "slim": .bool(true)]))
                if SyncedList<BacklogTask>.synced(reply) {
                    let base = list
                    list = try await offMain.run("list") {
                        var next = base
                        try next.apply(reply)
                        return next
                    }
                } else {
                    legacy = true
                    open = reply["tasks"]?.arrayValue
                }
            }
            if legacy {
                var raw: [JSONValue] = []
                for (status, limit) in [("open", 0), ("not_now", 0), ("done", Self.doneLimit)] {
                    if status == "open", let open {
                        raw += open
                        continue
                    }
                    var args: [String: JSONValue] = ["status": .string(status), "slim": .bool(true)]
                    if limit > 0 { args["limit"] = .number(Double(limit)) }
                    guard let tasks = try await runner.command(BacklogCommand.list, workspace: workspace, args: .object(args))["tasks"]?.arrayValue else { throw RemoteError.badResponse }
                    raw += tasks
                }
                let rows = raw
                list = try await offMain.run("list") {
                    var next = SyncedList<BacklogTask>()
                    try next.replace(rows)
                    return next
                }
            }
            fetched = true
            syncedAt = .now
            saves.request { [weak self] in
                guard let self, let at = self.syncedAt else { return }
                self.cache.store(Snapshot(tasks: .array(self.list.rows), cursor: self.list.cursor, at: at), self.key)
            }
        } catch {}
    }

    private struct Cached: Sendable {
        let list: SyncedList<BacklogTask>
        let at: Date
    }

    private struct Snapshot: Codable, Sendable {
        let tasks: JSONValue
        var cursor: String?
        let at: Date
    }
}
