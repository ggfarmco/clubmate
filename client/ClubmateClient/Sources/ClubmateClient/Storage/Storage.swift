import Foundation
import Synchronization

import ClubmateProtocol

public enum StorageLimits {
    public static let screens: Int64 = 64 << 20
    public static let draftDelay: Duration = .milliseconds(300)
    static let smallLog: Int64 = 256 << 10
}

public struct Unsent: Sendable, Equatable {
    public var actions: [QueuedAction]
    public var drafts: [ActionDraft]
    public var older: [LegacyEntry]
    public var unreadable = 0

    public var count: Int { actions.count + drafts.count + older.count + unreadable }
    public var isEmpty: Bool { count == 0 }
}

public enum StorageError: Error, Sendable {
    case notKept, forgotten, changed
}

public actor Storage: ClientStorage {
    public nonisolated let setAside: URL?
    /// False for the folder that stands in when the real one does not open: it takes no queue, since a restart loses it.
    public nonisolated let isLasting: Bool

    private let screens: ScreenCopies
    /// The copies that did not open at the start. They are read again after a restart, so a removal takes the whole file.
    private let unopened: URL?
    private let screenLimit: Int64
    private let known: URL
    private let kept: KeptStore
    private let now: @Sendable () -> Date
    private nonisolated let typed: TypedDrafts
    private nonisolated let forgotten = Mutex(Forgotten())

    private struct Forgotten {
        /// Forgotten and not paired again: nothing is written for them.
        var closed: Set<String> = []
        var times: [String: Int] = [:]
    }

    public init(folder: URL, isLasting: Bool = true, screenLimit: Int64 = StorageLimits.screens, draftDelay: Duration = StorageLimits.draftDelay, now: @escaping @Sendable () -> Date = { Date.now }, fold: @escaping FrameFold) throws {
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let kept = try KeptStore(folder: folder, now: now())
        known = folder.appending(path: "computer")
        self.kept = kept
        setAside = kept.setAside
        self.isLasting = isLasting
        do {
            screens = try ScreenCopies(folder: folder, limit: screenLimit, fold: fold)
            unopened = nil
        } catch {
            let other = FileManager.default.temporaryDirectory.appending(path: "clubmate-screens-\(UUID().uuidString)")
            try FileManager.default.createDirectory(at: other, withIntermediateDirectories: true)
            screens = try ScreenCopies(folder: other, limit: screenLimit, fold: fold)
            unopened = folder.appending(path: ScreenCopies.name)
        }
        self.screenLimit = screenLimit
        self.now = now
        typed = TypedDrafts(delay: draftDelay)
    }

    public func screen(_ ref: ScreenRef) throws -> StoredScreen? {
        try screens.read(ref, now: now())
    }

    public func documentCopy(_ ref: ScreenRef) throws -> (screen: StoredScreen, exact: Bool)? {
        try screens.documentCopy(ref, now: now())
    }

    public func keep(_ screen: StoredScreen, for ref: ScreenRef) throws {
        guard !isForgotten(ref.workspace.computer) else { return }
        try screens.keep(screen, for: ref, now: now())
    }

    public func size(of workspace: WorkspaceRef) throws -> Int64 {
        try screens.size(of: workspace)
    }

    public func hasRoom(for workspace: WorkspaceRef) throws -> Bool {
        try screens.size(of: workspace) < screenLimit / 10 * 9
    }

    private nonisolated func isForgotten(_ computer: String) -> Bool {
        forgotten.withLock { $0.closed.contains(computer) }
    }

    /// The store for the screens of a computer that is paired now. It closes when the computer is forgotten: what those screens write later does not reach the next pairing.
    public nonisolated func pairing(with computer: String) -> any ClientStorage {
        let number = forgotten.withLock {
            $0.closed.remove(computer)
            return $0.times[computer, default: 0]
        }
        return PairingStorage(storage: self, computer: computer, number: number)
    }

    fileprivate nonisolated func type(_ ref: ScreenRef, _ value: JSONValue?, _ computer: String, _ number: Int) {
        forgotten.withLock { if $0.times[computer, default: 0] == number { put(ref, value) } }
    }

    fileprivate func during(_ computer: String, _ number: Int, _ work: @Sendable (isolated Storage) throws -> Void) throws {
        guard forgotten.withLock({ $0.times[computer, default: 0] == number }) else { throw StorageError.forgotten }
        try work(self)
    }

    public nonisolated func type(_ ref: ScreenRef, _ value: JSONValue?) {
        guard !isForgotten(ref.workspace.computer) else { return }
        put(ref, value)
    }

    private nonisolated func put(_ ref: ScreenRef, _ value: JSONValue?) {
        typed.put(ref, value) { [weak self] in try? await self?.flush() }
    }

    public func flush() throws {
        try writeDrafts([:], queue: [], unqueue: [])
    }

    public func draft(_ ref: ScreenRef) throws -> JSONValue? {
        if let waiting = typed.peek(ref) { return waiting.value }
        return try kept.draft(ref)
    }

    public func queued(of computer: String) throws -> [QueuedAction] {
        try kept.queued().filter { $0.computer == computer }
    }

    public func queued() throws -> [QueuedAction] {
        try kept.queued()
    }

    public func apply(_ change: StorageChange) throws {
        try apply(change, typedUpTo: [:])
    }

    nonisolated func mark(_ draft: ActionDraft) -> Int {
        typed.mark(draft.ref, holding: draft.value)
    }

    /// Until the action is on the disk, the disk keeps the text that it takes out of the page. The store that stands in never takes an action.
    nonisolated func hold(_ ref: ScreenRef, for action: String) {
        if isLasting { typed.hold(ref, for: action) }
    }

    nonisolated func release(_ actions: [String]) {
        typed.release(actions) { [weak self] in try? await self?.flush() }
    }

    func apply(_ change: StorageChange, typedUpTo marks: [ScreenRef: Int], freeing actions: Set<String> = []) throws {
        guard isLasting || change.queued.isEmpty else { throw StorageError.notKept }
        guard !change.queued.contains(where: { isForgotten($0.computer) }) else { throw StorageError.forgotten }
        let drafts = change.drafts.filter { ref, _ in !isForgotten(ref.workspace.computer) && marks[ref].map { !typed.isNewer(ref, than: $0) } ?? true }
        try writeDrafts(drafts, queue: change.queued, unqueue: change.unqueued, freeing: actions)
        try? screens.apply(change.frames.filter { !isForgotten($0.ref.workspace.computer) }, now: now())
    }

    public func unsent(of computer: String) throws -> Unsent {
        try flush()
        return Unsent(actions: try queued(of: computer).filter { !$0.isQuiet }, drafts: try kept.drafts(of: computer), older: try kept.legacy().filter { $0.computer == computer }, unreadable: try kept.unreadable(of: computer))
    }

    /// When a local id returns, exclude new work on the same screen from
    /// the read-only archive. Unsent still reports all text for disconnect.
    public func retiredUnsent(of computer: String) throws -> Unsent {
        let history = try localHistory()
        guard history.references.retired.contains(computer) else { throw StorageError.changed }
        var result = try unsent(of: computer)
        result.actions.removeAll { !history.retiredRequests.contains($0.id) }
        result.drafts = try kept.drafts(of: computer, retiredOnly: true)
        return result
    }

    public func forget(computer: String) throws {
        forgotten.withLock {
            $0.closed.insert(computer)
            $0.times[computer, default: 0] += 1
        }
        typed.drop { $0.workspace.computer == computer }
        try kept.forget(computer: computer)
        try screens.forget(computer: computer)
        if let unopened { try ScreenCopies.remove(unopened) }
    }

    public func place(_ window: String, _ workspace: WorkspaceRef?) throws -> WindowPlace? {
        guard let workspace else { return try kept.lastPlace(window) }
        return try kept.place(window, workspace)
    }

    public func write(_ place: WindowPlace, window: String) throws {
        guard !isForgotten(place.workspace.computer) else { return }
        try kept.write(place, window: window, now: now())
    }

    public func dropPlaces(window: String) throws {
        try kept.dropPlaces(window: window)
    }

    public func local(_ ref: ScreenRef) throws -> JSONValue? {
        try kept.local(ref)
    }

    public func write(local value: JSONValue, of ref: ScreenRef) throws {
        guard !isForgotten(ref.workspace.computer) else { return }
        try kept.write(local: value, of: ref)
    }

    func legacy() throws -> [LegacyEntry] {
        try kept.legacy()
    }

    func importLegacy(_ entries: [LegacyEntry], once mark: String?) throws {
        try kept.importLegacy(entries.filter { !isForgotten($0.computer) }, once: mark)
    }

    func write(_ entry: LegacyEntry) throws -> Bool {
        try kept.write(entry)
    }

    /// Only a committed dismissal or removal of a computer releases its old report files.
    public func dismissedLegacyIDs() throws -> [String] {
        try kept.dismissedLegacyIDs()
    }

    func dismissLegacy(_ id: String) throws {
        try kept.dismissLegacy(id)
    }

    func has(_ mark: String) throws -> Bool {
        try kept.has(mark)
    }

    func set(_ mark: String) throws {
        try kept.set(mark)
    }

    /// What was typed while `other` stood in for this store. It stays in its page, since it is newer; other text that this store holds for the page goes to the older drafts.
    /// `taken` are the pages of an earlier call for the same `other`: what they hold here came from it.
    public func take(from other: Storage, computers: [String], after taken: Set<ScreenRef> = []) async throws -> Set<ScreenRef> {
        var drafts: [ScreenRef: JSONValue?] = [:], older: [LegacyEntry] = []
        for computer in computers {
            let present = try await other.unsent(of: computer).drafts
            for ref in taken where ref.workspace.computer == computer && !present.contains(where: { $0.ref == ref }) { drafts[ref] = .some(nil) }
            for typed in present {
                guard !taken.contains(typed.ref) else {
                    drafts[typed.ref] = .some(typed.value)
                    continue
                }
                let new = LocalState(draft: typed.value), old = LocalState(draft: try kept.draft(typed.ref) ?? .null)
                drafts[typed.ref] = .some(new.after(old).draft)
                guard !new.holds(old) else { continue }
                let page = try? screens.read(typed.ref, now: now()).flatMap { try ScreenCopy(body: $0.body) }?.tree
                let text = old.text(on: page)
                guard !text.isEmpty else { continue }
                older.append(LegacyEntry(id: "older/" + UUID().uuidString, computer: computer, workspace: typed.ref.workspace.workspace, kind: .older, title: LegacyWords.page(typed.ref, page), text: text, at: now()))
            }
        }
        try kept.write(drafts: drafts, queue: [], unqueue: [], older: older, now: now())
        return taken.union(drafts.keys)
    }

    /// Two equal numbers: nobody typed or cleared anything between them.
    public nonisolated var edits: Int { typed.edits }

    func undo(_ action: QueuedAction) throws {
        try flush()
        var drafts: [ScreenRef: JSONValue?] = [:]
        if let draft = action.draft { drafts[draft.ref] = .some(try draft.returned(to: try kept.draft(draft.ref))) }
        try kept.write(drafts: drafts, queue: [], unqueue: [action.id], now: now())
    }

    private func writeDrafts(_ drafts: [ScreenRef: JSONValue?], queue: [QueuedAction], unqueue: [String], freeing actions: Set<String> = []) throws {
        let waiting = typed.snapshot(freeing: actions)
        let all = waiting.mapValues(\.value).merging(drafts) { $1 }
        guard !all.isEmpty || !queue.isEmpty || !unqueue.isEmpty else { return }
        do {
            try kept.write(drafts: all, queue: queue, unqueue: unqueue, now: now())
        } catch {
            typed.again { [weak self] in try? await self?.flush() }
            throw error
        }
        typed.written(waiting)
    }
}

private struct PairingStorage: ClientStorage {
    let storage: Storage
    let computer: String
    let number: Int

    func screen(_ ref: ScreenRef) async throws -> StoredScreen? { try await storage.screen(ref) }
    func documentCopy(_ ref: ScreenRef) async throws -> (screen: StoredScreen, exact: Bool)? {
        try await storage.documentCopy(ref)
    }
    func draft(_ ref: ScreenRef) async throws -> JSONValue? { try await storage.draft(ref) }
    func flush() async throws { try await storage.flush() }
    func queued(of computer: String) async throws -> [QueuedAction] { try await storage.queued(of: computer) }
    func hasRoom(for workspace: WorkspaceRef) async throws -> Bool { try await storage.hasRoom(for: workspace) }
    func local(_ ref: ScreenRef) async throws -> JSONValue? { try await storage.local(ref) }
    func place(_ window: String, _ workspace: WorkspaceRef?) async throws -> WindowPlace? { try await storage.place(window, workspace) }

    func type(_ ref: ScreenRef, _ value: JSONValue?) {
        storage.type(ref, value, computer, number)
    }

    func keep(_ screen: StoredScreen, for ref: ScreenRef) async throws {
        try await storage.during(computer, number) { try $0.keep(screen, for: ref) }
    }

    func apply(_ change: StorageChange) async throws {
        try await storage.during(computer, number) { try $0.apply(change) }
    }

    func write(local value: JSONValue, of ref: ScreenRef) async throws {
        try await storage.during(computer, number) { try $0.write(local: value, of: ref) }
    }

    func write(_ place: WindowPlace, window: String) async throws {
        try await storage.during(computer, number) { try $0.write(place, window: window) }
    }

    func dropPlaces(window: String) async throws {
        try await storage.during(computer, number) { try $0.dropPlaces(window: window) }
    }
}

extension Storage {
    private func knownID() throws -> String? {
        do {
            let id = try String(contentsOf: known, encoding: .utf8)
            guard !id.isEmpty else { throw StorageError.changed }
            return id
        } catch let error as CocoaError where error.code == .fileReadNoSuchFile { return nil }
    }

    public func localHistory() throws -> LocalHistory {
        if let saved = try kept.history() { return saved }
        return try LocalHistory(active: knownID())
    }

    /// The caller disconnects delivery and captures live input first. Publish
    /// the new shell only on success. A retry also repairs a stale known file.
    @discardableResult
    public func switchLocal(from previous: LocalHistory, to id: String, pending: Bool) throws -> LocalHistory {
        guard isLasting, !id.isEmpty else { throw StorageError.notKept }
        try flush()
        let stored = try kept.history()
        var next = try stored ?? LocalHistory(active: knownID())
        let pendingID = pending ? id : nil
        let already = next.active == id && next.references.pending == pendingID
        if !already || stored == nil {
            guard next.active == previous.active, stored == nil || stored == previous else { throw StorageError.changed }
            let retiring = next.active == id ? nil : next.active
            if let retiring {
                guard !typed.hasHeldDrafts(of: retiring) else { throw StorageError.notKept }
                if !next.references.retired.contains(retiring) { next.references.retired.append(retiring) }
                next.retiredRequests.formUnion(try queued(of: retiring).map(\.id))
            }
            next.active = id
            next.references.pending = pendingID
            next.revision = UUID()
            try kept.advance(next, retiring: retiring, expected: stored?.revision)
        }
        if try knownID() != id { try id.write(to: known, atomically: true, encoding: .utf8) }
        return next
    }
}
