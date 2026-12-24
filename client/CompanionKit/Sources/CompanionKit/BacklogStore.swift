import Foundation
import Observation

import ClubmateProtocol

@MainActor
@Observable
public final class BacklogStore {
    public static let doneLimit = 50

    public let workspace: String
    public let queue: ActionQueue
    private var list = SyncedList<BacklogTask>()
    private var settling: [Landed] = []
    public private(set) var loaded = false
    public private(set) var error: String?
    public private(set) var syncedAt: Date?
    public private(set) var fetched = false
    public private(set) var hasBoards = false
    public var newDraft = BacklogDraft()
    public var searchQuery = "" {
        didSet { if searchQuery != oldValue { scheduleSearch() } }
    }
    public private(set) var search: BacklogSearch?
    public private(set) var searchError: String?
    public var arrival: Arrival?
    public private(set) var cardChanges = 0

    public struct Arrival: Equatable, Sendable {
        public let task: Int
        public let session: String
    }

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
    @ObservationIgnored private var searchTask: Task<Void, Never>?
    @ObservationIgnored private let cached = CacheAdoption<Cached>()

    public static let searchDelay: Duration = .milliseconds(250)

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
        loaded = true
    }

    public func ageLine(now: Date = .now) -> String? {
        ListCache.ageLine(syncedAt: syncedAt, error: error, empty: tasks.isEmpty, now: now)
    }

    public var tasks: [BacklogTask] {
        let edits = writes.filter { $0.command == BacklogCommand.update }
        guard !edits.isEmpty else { return list.items }
        return list.items.map { task in
            let mine = edits.filter { $0.target == Self.target(task.id) }
            guard !mine.isEmpty, let base = list.row(task.id) else { return task }
            let merged = mine.reduce(base) { $0.overlaid($1.args) }
            return (try? merged.decode(BacklogTask.self)) ?? task
        }
    }

    public var outbox: [QueuedAction] {
        queue.items.filter { $0.computer == computer && $0.workspace == workspace && $0.kind == .command && $0.command.hasPrefix(Self.prefix) }
    }

    public func queued(_ id: Int) -> [QueuedAction] {
        outbox.filter { $0.target == Self.target(id) }
    }

    public func landed(_ landed: Landed) {
        guard landed.item.workspace == workspace, landed.item.command.hasPrefix(Self.prefix) else { return }
        settling.append(landed)
        if Self.opens(landed.item.command), let id = landed.item.args?["id"]?.numberValue, let session = landed.result["session"]?.stringValue {
            arrival = Arrival(task: Int(id), session: session)
        }
    }

    private static let prefix = "backlog."

    private static func opens(_ command: String) -> Bool {
        command == BacklogCommand.start || command == BacklogCommand.discuss
    }

    private var writes: [QueuedAction] {
        outbox.filter { $0.failure == nil } + settling.map(\.item)
    }

    static func target(_ id: Int) -> String {
        "task/\(id)"
    }

    public var groups: [(status: BacklogStatus, tasks: [BacklogTask])] {
        BacklogTask.grouped(tasks).map { ($0.status, $0.status.closed ? Array($0.tasks.prefix(Self.doneLimit)) : $0.tasks) }
    }

    public var searchText: String {
        searchQuery.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private func scheduleSearch() {
        searchTask?.cancel()
        searchError = nil
        let query = searchText
        guard !query.isEmpty else { return search = nil }
        searchTask = Task { [weak self, sleep] in
            do {
                try await sleep(Self.searchDelay)
            } catch {
                return
            }
            await self?.find(query)
        }
    }

    private func find(_ query: String) async {
        guard let runner else { return }
        do {
            let reply = try await runner.command(BacklogCommand.list, workspace: workspace, args: .object(["query": .string(query), "slim": .bool(true)]))
            let results = try await offMain.run("search") { try (reply["tasks"]?.arrayValue ?? []).map { try $0.decode(BacklogTask.self) } }
            guard query == searchText else { return }
            search = BacklogSearch(query, results: results)
        } catch {
            guard query == searchText, !Task.isCancelled else { return }
            searchError = (error as? RemoteError)?.message ?? error.localizedDescription
        }
    }

    public func seen(_ id: Int) -> String? {
        let mine = settling.last { $0.item.target == Self.target(id) }?.result["cursor"]?.stringValue
        return SyncCursor.newer(mine, current: list.cursor)
    }

    public var inProgressCount: Int {
        tasks.filter { $0.status == .inProgress }.count
    }

    public func task(_ id: Int) -> BacklogTask? {
        tasks.first { $0.id == id }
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
            if event.payload["kind"]?.stringValue == "cards" { cardChanges += 1 }
            Task { await refresh() }
        case .event:
            break
        }
    }

    public func refreshIfStale(now: Date = .now) async {
        if fetched, error == nil, let syncedAt, now.timeIntervalSince(syncedAt) < AgentsStore.listFresh { return }
        await refresh()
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

    public func get(_ id: Int) async throws -> BacklogTask? {
        guard let runner else { return nil }
        let result = try await runner.command(BacklogCommand.get, workspace: workspace, args: .object(["id": .number(Double(id))]))
        guard let task = try? await offMain.run("task/\(id)", { try result.decode(BacklogTask.self) }) else { return nil }
        cache.store(result, taskKey(id))
        return task
    }

    public func saved(_ id: Int) -> BacklogTask? {
        cache.load(taskKey(id), as: JSONValue.self).flatMap { try? $0.decode(BacklogTask.self) }
    }

    private func taskKey(_ id: Int) -> ListCache.Key {
        ListCache.Key(computer: key.computer, workspace: workspace, collection: "task", scope: String(id))
    }

    @discardableResult
    public func addNew() async throws -> BacklogTask? {
        let draft = newDraft
        let result = try await submit(BacklogCommand.add, draft.addArgs(), target: "add/" + UUID().uuidString, title: "Add “\(draft.trimmedTitle)”", text: draft.typed)
        newDraft = BacklogDraft()
        guard let result else { return nil }
        await refresh()
        return try? result.decode(BacklogTask.self)
    }

    @discardableResult
    public func update(_ id: Int, _ changes: [String: JSONValue], seen: String? = nil, replacing: QueuedAction? = nil) async throws -> QueuedAction? {
        guard !changes.isEmpty else {
            if let replacing { queue.cancel(replacing) }
            return nil
        }
        let typed = ["title", "description"].compactMap { changes[$0]?.stringValue }.joined(separator: "\n\n")
        let item = try await replace(replacing) {
            try await mutate(BacklogCommand.update, id, changes, title: "Edit #\(id)", text: typed.isEmpty ? nil : typed, seen: seen).item
        }
        return queue.items.first { $0.id == item.id && $0.canResend }
    }

    public func sendAgain(_ item: QueuedAction) async throws {
        guard item.canResend, let id = item.args?["id"]?.numberValue else { return }
        if !queues() { await refresh() }
        guard let live = queue.items.first(where: { $0.id == item.id && $0.canResend }) else { return }
        let resent = QueuedAction(computer: live.computer, workspace: live.workspace, command: live.command, args: live.args ?? .object([:]), target: live.target, title: live.title, text: live.text, seen: seen(Int(id)) ?? live.seen)
        guard let result = try await replace(live, { try await submit(resent) }) else { return }
        if Self.opens(live.command), let session = result["session"]?.stringValue {
            arrival = Arrival(task: Int(id), session: session)
        }
        await refresh()
    }

    private func replace<T>(_ old: QueuedAction?, _ body: () async throws -> T) async throws -> T {
        let removed = runner == nil ? nil : old.flatMap { old in queue.items.first { $0.id == old.id && $0.canDismiss } }
        if let removed { queue.cancel(removed) }
        do {
            return try await body()
        } catch {
            if let removed { queue.enqueue(removed) }
            throw error
        }
    }

    public func move(_ id: Int, to status: BacklogStatus) async throws {
        try await update(id, ["status": .string(status.rawValue)])
    }

    public func claim(_ id: Int) async throws {
        try await mutate(BacklogCommand.claim, id, title: "Start #\(id)")
    }

    @discardableResult
    public func start(_ id: Int, agent: String? = nil, model: String? = nil, effort: String? = nil, mode: String? = nil, where place: String? = nil, prompt: String? = nil) async throws -> String? {
        let args = Self.filled([("agent", agent), ("model", model), ("effort", effort), ("mode", mode), ("where", place), ("prompt", prompt)])
        let result = try await mutate(BacklogCommand.start, id, args, title: "Start an agent on #\(id)", text: prompt.flatMap { $0.isEmpty ? nil : $0 }).result
        return result?["session"]?.stringValue
    }

    @discardableResult
    public func discuss(_ id: Int, agent: String? = nil, model: String? = nil, effort: String? = nil, where place: String? = nil, prompt: String? = nil) async throws -> String? {
        let words = prompt?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let args = Self.filled([("agent", agent), ("model", model), ("effort", effort), ("where", place), ("prompt", words)])
        let result = try await mutate(BacklogCommand.discuss, id, args, title: "Discuss #\(id)", text: words.isEmpty ? nil : words).result
        return result?["session"]?.stringValue
    }

    public func workHere(_ id: Int) async throws {
        try await mutate(BacklogCommand.workHere, id, title: "Start work on #\(id)")
    }

    public func keep(_ id: Int) async throws {
        try await mutate(BacklogCommand.keep, id, title: "End the discussion of #\(id)")
    }

    public func send(_ id: Int, to board: BacklogBoard) async throws {
        try await mutate(BacklogCommand.send, id, ["board": .string(board.id)], title: "Send #\(id) to \(board.title)")
    }

    public func returnToBacklog(_ id: Int) async throws {
        try await mutate(BacklogCommand.returnToBacklog, id, title: "Return #\(id) to the backlog")
    }

    private static func filled(_ pairs: [(String, String?)]) -> [String: JSONValue] {
        pairs.reduce(into: [:]) { args, pair in
            if let value = pair.1, !value.isEmpty { args[pair.0] = .string(value) }
        }
    }

    public func takeBack(_ id: Int) async throws {
        try await mutate(BacklogCommand.takeBack, id, title: "Take back #\(id)")
    }

    public func release(_ id: Int) async throws {
        try await mutate(BacklogCommand.release, id, title: "Release #\(id)")
    }

    public func done(_ id: Int) async throws {
        try await mutate(BacklogCommand.done, id, title: "Mark #\(id) done")
    }

    public func close(_ id: Int, reason: String) async throws {
        let reason = reason.trimmingCharacters(in: .whitespacesAndNewlines)
        try await mutate(BacklogCommand.close, id, ["reason": .string(reason)], title: "Won't do #\(id)", text: reason)
    }

    public func detach(card: BacklogCard, from id: Int) async throws {
        _ = try await submit(BacklogCommand.detachCard, .object(["card": .string(card.id), "kind": .string("task"), "ref": .string(String(id))]), target: Self.target(id), title: "Detach \(card.label)", text: nil)
        cardChanges += 1
    }

    @discardableResult
    private func mutate(_ command: String, _ id: Int, _ args: [String: JSONValue] = [:], title: String, text: String? = nil, seen: String? = nil) async throws -> (item: QueuedAction, result: JSONValue?) {
        var args = args
        args["id"] = .number(Double(id))
        let item = QueuedAction(computer: computer, workspace: workspace, command: command, args: .object(args), target: Self.target(id), title: title, text: text, seen: seen ?? self.seen(id))
        let result = try await submit(item)
        if result != nil { await refresh() }
        return (item, result)
    }

    private func submit(_ command: String, _ args: JSONValue, target: String, title: String, text: String?) async throws -> JSONValue? {
        try await submit(QueuedAction(computer: computer, workspace: workspace, command: command, args: args, target: target, title: title, text: text))
    }

    private func submit(_ item: QueuedAction) async throws -> JSONValue? {
        guard let runner else { return nil }
        let offline = queues()
        guard let result = try await queue.submit(item, runner: runner, queues: offline) else {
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
        settling.append(Landed(item: item, result: result, at: .now))
        return result
    }

    private func load() async {
        await awaitCache()
        guard let runner else { return }
        let started = Date.now
        do {
            var open: [JSONValue]?
            if !legacy {
                let reply = try await runner.command(BacklogCommand.list, workspace: workspace, args: .object(["since": .string(list.cursor ?? ""), "slim": .bool(true)]))
                hasBoards = reply["boards"]?.boolValue == true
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
                for (status, limit) in [("open", 0), (BacklogStatus.notNow.rawValue, 0), (BacklogStatus.done.rawValue, Self.doneLimit)] {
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
            settling.removeAll { $0.at <= started }
            error = nil
            fetched = true
            syncedAt = .now
            saves.request { [weak self] in
                guard let self, let at = self.syncedAt else { return }
                self.cache.store(Snapshot(tasks: .array(self.list.rows), cursor: self.list.cursor, at: at), self.key)
            }
        } catch is CancellationError {
        } catch {
            self.error = (error as? RemoteError)?.message ?? error.localizedDescription
        }
        loaded = true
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
