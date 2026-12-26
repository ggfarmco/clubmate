import Foundation
import Observation

import ClubmateProtocol

public enum OutboxError: Error, Sendable, Equatable {
    case sameRequest
    case badRequest
    case alreadySent
    case unknownAction
    case newerDraft(ScreenRef)
    /// It could not be saved here, and the core did not take it either.
    case notKept(mayHaveRun: Bool)
    /// It could not be saved here, and the core refused it.
    case refused(ScreenActed)
}

@MainActor
@Observable
public final class Outbox: ActionQueue {
    public struct Line: Sendable {
        public var channel: any CoreChannel
        public var local: Bool
        public var supports: @Sendable (ScreenAct) -> Bool

        public init(channel: any CoreChannel, local: Bool, supports: @escaping @Sendable (ScreenAct) -> Bool = { _ in true }) {
            self.channel = channel
            self.local = local
            self.supports = supports
        }
    }

    private var all: [QueuedAction] {
        didSet { announce() }
    }

    /// The core answered these, but the disk still has them: they are not sent again and cannot be undone, and they stay in the list until the disk lets them go.
    private var closing: [Closing] = []

    public var actions: [QueuedAction] { (closing.map(\.action) + all).filter { !$0.isQuiet } }

    @ObservationIgnored public var onSettled: (@MainActor (QueuedAction, ScreenActed) -> Void)?

    private static let act = "ui.act"
    private static let atOnce = 4
    private static let unsavedWait: TimeInterval = 30

    @ObservationIgnored private let storage: Storage
    @ObservationIgnored private let now: @MainActor () -> Date
    @ObservationIgnored private var lines: [String: (line: Line, number: Int)] = [:]
    @ObservationIgnored private var lineNumber = 0
    @ObservationIgnored private var inFlight: Set<String> = []
    @ObservationIgnored private var undoing: Set<String> = []
    /// The actions that are not on the disk. The write that saves one also takes its text out of the page, so the disk never holds both or none.
    @ObservationIgnored private var unsaved: [String: Leaving] = [:]
    /// Sent while the first write goes on, which says so itself.
    @ObservationIgnored private var starting: Set<String> = []
    @ObservationIgnored private var lastWrite: Task<Void, any Error>?
    @ObservationIgnored private var alarm: Task<Void, Never>?
    @ObservationIgnored private var listeners: [UUID: (computer: String, stream: AsyncStream<QueueChange>.Continuation)] = [:]
    @ObservationIgnored private var told: [UUID: [QueuedAction]] = [:]
    @ObservationIgnored private var done: [String: [String: ScreenActed]] = [:]
    @ObservationIgnored private var announcing = false

    /// How these end, since their access was revoked or is in doubt. They are not sent any more, and they show it when the disk has it.
    @ObservationIgnored private var ends: [String: QueuedAction] = [:]
    @ObservationIgnored private var cuts: [String: Int] = [:]

    /// The last write of these failed: the disk does not have them as they are.
    @ObservationIgnored private var stale: Set<String> = []
    @ObservationIgnored private var repairing: Task<Void, Never>?
    @ObservationIgnored private let repairWait: Duration

    private struct Leaving {
        var draft: ActionDraft?
        var mark = 0
    }

    private struct Closing {
        var action: QueuedAction
        var leaving: Leaving?
    }

    public static func open(_ storage: Storage, repairWait: Duration = .seconds(5), now: @escaping @MainActor () -> Date = { Date.now }) async throws -> Outbox {
        Outbox(storage: storage, actions: try await storage.queued(), repairWait: repairWait, now: now)
    }

    private init(storage: Storage, actions: [QueuedAction], repairWait: Duration, now: @escaping @MainActor () -> Date) {
        self.storage = storage
        self.repairWait = repairWait
        all = actions
        self.now = now
        age()
        ring()
    }

    public func entries(of computer: String) -> [QueuedAction] {
        actions.filter { $0.computer == computer }
    }

    public func entries(in workspace: WorkspaceRef) -> [QueuedAction] {
        actions.filter { $0.computer == workspace.computer && $0.act.workspace == workspace.workspace }
    }

    public nonisolated func changes(of computer: String) -> AsyncStream<QueueChange> {
        let (stream, continuation) = AsyncStream<QueueChange>.makeStream()
        let id = UUID()
        continuation.onTermination = { _ in
            Task { @MainActor [weak self] in self?.leave(id) }
        }
        Task { @MainActor [weak self] in
            guard let self else { return continuation.finish() }
            join(id, computer, continuation)
        }
        return stream
    }

    public func connect(_ computer: String, _ line: Line) {
        lineNumber += 1
        lines[computer] = (line, lineNumber)
        for index in all.indices where all[index].computer == computer && all[index].state != .retrying {
            all[index].nextTry = nil
        }
        pump()
    }

    public func disconnect(_ computer: String) {
        lines[computer] = nil
        ring()
    }

    public func retry(_ computer: String) {
        for index in all.indices where all[index].computer == computer { all[index].nextTry = nil }
        pump()
    }

    /// Nothing goes out from this moment. The task fails while the disk does not take the end; it is written again until it does.
    @discardableResult
    public func revoked(_ computer: String) -> Task<Void, any Error> {
        end(computer, OutboxRules.cutOff)
    }

    /// The computer is paired again, and nobody knows if the access until now was still good.
    @discardableResult
    public func unsure(_ computer: String) -> Task<Void, any Error> {
        end(computer, OutboxRules.unsure)
    }

    private func end(_ computer: String, _ rule: (QueuedAction) -> QueuedAction) -> Task<Void, any Error> {
        lines[computer] = nil
        cuts[computer, default: 0] += 1
        return end(all.filter { $0.computer == computer && !$0.state.isFinal }, rule)
    }

    private func end(_ actions: [QueuedAction], _ rule: (QueuedAction) -> QueuedAction) -> Task<Void, any Error> {
        // A revoke wins over a doubt, never the other way round.
        let quiet = actions.filter(\.isQuiet), shown = actions.filter { !$0.isQuiet }
        for action in shown where ends[action.id]?.state.isFinal != true { ends[action.id] = rule(action) }
        quiet.forEach(close)
        return actions.isEmpty ? Task {} : write(queued: shown, unqueued: quiet.map(\.id))
    }

    public func enqueue(_ action: QueuedAction) async throws {
        guard Self.isRequest(action.id), !action.object.isEmpty else { throw OutboxError.badRequest }
        guard !all.contains(where: { $0.id == action.id }) else { throw OutboxError.sameRequest }
        var action = action
        (action.state, action.tries, action.failures, action.unanswered, action.nextTry) = (.waiting, 0, 0, false, nil)
        let id = action.id
        let local = lines[action.computer]?.line.local == true
        let replaced = all.filter { OutboxRules.replaces(action, $0, inFlight: inFlight) }.map(\.id)
        replaced.forEach { drop($0) }
        all.append(action)
        unsaved[id] = Leaving(draft: action.draft, mark: action.draft.map(storage.mark) ?? 0)
        if let draft = action.draft { storage.hold(draft.ref, for: id) }
        if local {
            pump()
            if inFlight.contains(id) {
                starting.insert(id)
                action = OutboxRules.sending(action)
            }
        } else {
            inFlight.insert(id)
        }
        let written = write(queued: [action], unqueued: replaced) as Task<Void, any Error>
        defer {
            if !local {
                inFlight.remove(id)
                pump()
            }
        }
        do {
            try await written.value
        } catch {
            if local { await answer(to: id) }
            try await save(id)
        }
    }

    /// An action that is not on the disk counts as sent only when the core answered it: the queue would lose it without a word.
    private func answer(to id: String) async {
        let deadline = now().addingTimeInterval(Self.unsavedWait)
        while unsaved[id] != nil, let action = all.first(where: { $0.id == id }), lines[action.computer] != nil, inFlight.contains(id) || action.tries == 0, now() < deadline {
            try? await Task.sleep(for: .milliseconds(50))
        }
    }

    /// The last try to save an action. It is given up only when the disk says that it is not there; when the disk says nothing, the action stays, `repair` saves it later, and the disk keeps its text in the page until then.
    private func save(_ id: String) async throws {
        let task = Task { [storage, lastWrite] in
            _ = try? await lastWrite?.value
            guard unsaved[id] != nil, let action = all.first(where: { $0.id == id }) else { return }
            do {
                return try await commit(queued: [action])
            } catch {
                guard let kept = try? await storage.queued() else { return }
                guard !kept.contains(where: { $0.id == id }) else { return saved([id]) }
            }
            guard let left = all.first(where: { $0.id == id }) else { return }
            let mayHaveRun = left.unanswered || inFlight.contains(id) && left.tries > 0
            drop(id)
            if let answer = left.answer, !mayHaveRun { throw OutboxError.refused(answer) }
            throw OutboxError.notKept(mayHaveRun: mayHaveRun)
        }
        lastWrite = task
        try await task.value
    }

    public func cancel(_ id: String) async throws {
        guard let action = all.first(where: { $0.id == id }) else { throw OutboxError.unknownAction }
        guard action.canUndo, undoing.insert(id).inserted else { throw OutboxError.alreadySent }
        defer {
            undoing.remove(id)
            pump()
        }
        let task = Task { [storage, lastWrite] in
            _ = try? await lastWrite?.value
            guard let action = all.first(where: { $0.id == id }) else { return }
            // Undone only on the disk: a row that the disk holds without a word would come back after a restart.
            if unsaved[id] != nil { try await commit(queued: [action]) }
            try await storage.undo(action)
            let left = OutboxRules.without(action, in: all)
            drop(id)
            left.forEach(put)
            if !left.isEmpty { _ = write(queued: left) as Task<Void, any Error> }
        }
        lastWrite = task
        try await task.value
    }

    public func dismiss(_ id: String) async throws {
        guard let action = all.first(where: { $0.id == id }) else { return }
        guard action.canDismiss else { throw OutboxError.alreadySent }
        let place = drop(id)
        do {
            try await write(unqueued: [id])
        } catch {
            all.insert(action, at: min(place, all.count))
            throw error
        }
    }

    public func confirm(_ id: String) async throws {
        guard var action = all.first(where: { $0.id == id }), action.state == .asks, ends[id] == nil else { return }
        action.state = .waiting
        action.confirmed = now()
        let cut = cuts[action.computer]
        try await write(queued: [action])
        guard cuts[action.computer] == cut, all.contains(where: { $0.id == id && $0.state == .asks }) else { return }
        put(action)
        pump()
    }

    public func learn(_ id: String, current: JSONValue) async throws {
        guard var action = all.first(where: { $0.id == id }), action.state == .changed else { return }
        action.learn(current)
        put(action)
        try await write(queued: [action])
    }

    @discardableResult
    public func sendAgain(_ id: String, as request: String = UUID().uuidString, current: [String: JSONValue], seen: String?) async throws -> QueuedAction {
        guard Self.isRequest(request) else { throw OutboxError.badRequest }
        guard let old = all.first(where: { $0.id == id }), old.state == .changed else { throw OutboxError.unknownAction }
        let next = OutboxRules.again(old, id: request, current: current, seen: seen, now: now())
        drop(id)
        all.append(next)
        do {
            try await write(queued: [next], unqueued: [id])
        } catch {
            drop(next.id)
            all.append(old)
            throw error
        }
        pump()
        return next
    }

    public func answer(_ answer: OutboxAnswer, to action: QueuedAction) async throws {
        switch answer {
        case .undo: try await cancel(action.id)
        case .sendNow: try await confirm(action.id)
        case .dismiss, .keepCurrent: try await dismiss(action.id)
        case .sendAgain: try await sendAgain(action.id, current: action.answer?.current?.objectValue ?? [:], seen: action.answer?.seen)
        case .copy: break
        }
    }

    /// When it fails the disk still holds the queue of the computer: the caller remembers that and tries again, also after a restart.
    public func forget(_ computer: String) async throws {
        lines[computer] = nil
        for id in all.filter({ $0.computer == computer }).map(\.id) { drop(id) }
        let gone = closing.filter { $0.action.computer == computer }.map(\.action.id)
        closing.removeAll { gone.contains($0.action.id) }
        storage.release(gone)
        ring()
        _ = try? await lastWrite?.value
        try await storage.forget(computer: computer)
    }

    private static func isRequest(_ id: String) -> Bool {
        (1...64).contains(id.utf8.count) && id.utf8.allSatisfy { byte in
            switch byte {
            case UInt8(ascii: "a")...UInt8(ascii: "z"), UInt8(ascii: "A")...UInt8(ascii: "Z"), UInt8(ascii: "0")...UInt8(ascii: "9"), UInt8(ascii: "-"), UInt8(ascii: "_"): true
            default: false
            }
        }
    }

    private static func call(_ line: Line, _ act: ScreenAct) async -> OutboxRules.Outcome {
        guard line.supports(act) else { return .unsupported }
        guard let params = try? JSONValue.encoding(act) else { return .notSent }
        do {
            let reply = try await line.channel.call(Self.act, params)
            guard let answer = try? reply.decode(ScreenActed.self) else { return .passing(.refusal(OutboxRules.unknown, "")) }
            return OutboxRules.outcome(answer)
        } catch {
            return OutboxRules.outcome(error)
        }
    }

    private func pump() {
        age()
        var seen: Set<QueuedAction.Key> = []
        for action in all where seen.insert(action.key).inserted {
            guard let line = lines[action.computer], all.count(where: { $0.computer == action.computer && inFlight.contains($0.id) }) < Self.atOnce else { continue }
            let same = all.filter { $0.key == action.key }
            guard !same.contains(where: { inFlight.contains($0.id) || undoing.contains($0.id) || ends[$0.id] != nil }), case .send(let id) = OutboxRules.head(same, now: now()) else { continue }
            inFlight.insert(id)
            Task { await send(id, line.line, number: line.number) }
        }
        ring()
    }

    private func send(_ id: String, _ line: Line, number: Int) async {
        guard let action = all.first(where: { $0.id == id }), !undoing.contains(id), ends[id] == nil else {
            inFlight.remove(id)
            return
        }
        let sending = OutboxRules.sending(action)
        put(sending)
        let isWritten = starting.remove(id) != nil
        let written = isWritten ? nil : write(queued: [sending]) as Task<Void, any Error>
        if !line.local, let written {
            do {
                try await written.value
            } catch {
                inFlight.remove(id)
                if isSending(id) {
                    var back = action
                    back.nextTry = now().addingTimeInterval(OutboxRules.firstWait)
                    put(back)
                }
                pump()
                return
            }
        }
        guard ends[id] == nil, isSending(id) else {
            inFlight.remove(id)
            return pump()
        }
        let isOver = lines[sending.computer]?.number != number
        let outcome = isOver ? .notSent : await Self.call(line, sending.act)
        if case .revoked = outcome {
            // An answer to a line that is over says nothing about the one that is there now, or about the work made since.
            let isPresent = lines[sending.computer]?.number == number
            try? await (isPresent ? revoked(sending.computer) : end(all.filter { $0.id == id && !$0.state.isFinal }, OutboxRules.cutOff)).value
            inFlight.remove(id)
        } else {
            await settle(id, outcome)
            inFlight.remove(id)
            if outcome == .lost || outcome == .notSent, let present = lines[sending.computer], present.number != number { retryNow(id) }
        }
        pump()
    }

    /// The action can end or go away while a write goes on.
    private func isSending(_ id: String) -> Bool {
        all.contains { $0.id == id && $0.state == .sending }
    }

    private func retryNow(_ id: String) {
        if let index = all.firstIndex(where: { $0.id == id }) { all[index].nextTry = nil }
    }

    private func settle(_ id: String, _ outcome: OutboxRules.Outcome) async {
        guard let action = all.first(where: { $0.id == id }) else { return }
        if case .landed(let answer) = outcome {
            let followers = OutboxRules.followers(of: action, answer: answer, in: all)
            followers.forEach(put)
            done[action.computer, default: [:]][id] = answer
            close(action)
            onSettled?(action, answer)
            try? await write(queued: followers, unqueued: [id])
            return
        }
        guard !action.state.isFinal, ends[id] == nil, let next = OutboxRules.after(outcome, action, now: now()) else { return }
        guard next.state.isFinal else {
            put(next)
            try? await write(queued: [next])
            return
        }
        guard !next.isQuiet else {
            close(next)
            try? await write(unqueued: [id])
            return
        }
        let ended = [next] + OutboxRules.behind(next, in: all)
        do {
            try await write(queued: ended)
        } catch {
            guard all.contains(where: { $0.id == id && !$0.state.isFinal }) else { return }
            return put(OutboxRules.unended(action, next, now: now()))
        }
        ended.forEach(finish)
    }

    /// Nobody waits for this action any more: it goes as soon as the disk lets it go. One that a page sent by itself ends this way too, since nobody is asked about it.
    private func close(_ action: QueuedAction) {
        closing.append(Closing(action: action, leaving: unsaved.removeValue(forKey: action.id)))
        drop(action.id)
    }

    /// Only an end that is on the disk is shown as one: a restart would send the action again behind the person's back.
    private func finish(_ action: QueuedAction) {
        guard let present = all.first(where: { $0.id == action.id }), !present.state.isFinal else { return }
        put(action)
        action.answer.map { onSettled?(action, $0) }
    }

    private func age() {
        let old = all.filter { !inFlight.contains($0.id) }
        let aged = old.map { OutboxRules.aged($0, now: now()) }
        let changed = zip(old, aged).filter { $0 != $1 }.map(\.1)
        guard !changed.isEmpty else { return }
        let quiet = changed.filter(\.isQuiet), shown = changed.filter { !$0.isQuiet }
        shown.forEach(put)
        quiet.forEach(close)
        write(queued: shown, unqueued: quiet.map(\.id))
    }

    private func ring() {
        alarm?.cancel()
        let resting = all.filter { !inFlight.contains($0.id) }
        let tries = Dictionary(grouping: resting.filter { lines[$0.computer] != nil }, by: \.key).values.compactMap { same -> Date? in
            guard case .wait(let next) = OutboxRules.head(same, now: now()) else { return nil }
            return next
        }
        guard let next = (tries + [OutboxRules.nextAge(resting)].compactMap(\.self)).min() else { return }
        let wait = max(next.timeIntervalSince(now()), 0.05)
        alarm = Task { [weak self] in
            try? await Task.sleep(for: .seconds(wait))
            guard !Task.isCancelled else { return }
            self?.pump()
        }
    }

    private func join(_ id: UUID, _ computer: String, _ stream: AsyncStream<QueueChange>.Continuation) {
        tell()
        listeners[id] = (computer, stream)
        told[id] = open(of: computer)
        if case .terminated = stream.yield(QueueChange(computer: computer, entries: open(of: computer))) { leave(id) }
    }

    private func leave(_ id: UUID) {
        listeners[id] = nil
        told[id] = nil
    }

    private func announce() {
        guard !announcing else { return }
        announcing = true
        Task {
            announcing = false
            tell()
        }
    }

    /// What the screens wait for. An action that the core answered is over for them.
    private func open(of computer: String) -> [QueuedAction] {
        all.filter { $0.computer == computer && !$0.isQuiet }
    }

    private func tell() {
        for (id, listener) in listeners {
            let entries = open(of: listener.computer), answers = done[listener.computer] ?? [:]
            guard entries != told[id] || !answers.isEmpty else { continue }
            told[id] = entries
            listener.stream.yield(QueueChange(computer: listener.computer, entries: entries, done: answers))
        }
        done = [:]
    }

    private func put(_ action: QueuedAction) {
        guard let index = all.firstIndex(where: { $0.id == action.id }) else { return }
        all[index] = action
    }

    @discardableResult
    private func drop(_ id: String) -> Int {
        let index = all.firstIndex { $0.id == id }
        if let index { all.remove(at: index) }
        if unsaved.removeValue(forKey: id) != nil { storage.release([id]) }
        stale.remove(id)
        ends[id] = nil
        starting.remove(id)
        return index ?? all.count
    }

    private func write(queued: [QueuedAction] = [], unqueued: [String] = []) async throws {
        let task: Task<Void, any Error> = write(queued: queued, unqueued: unqueued)
        try await task.value
    }

    @discardableResult
    private func write(queued: [QueuedAction] = [], unqueued: [String] = []) -> Task<Void, any Error> {
        // The writes go out in this order, so what is written last is what was meant last. An end is meant from now on, also when an earlier write brings it to the disk.
        let meant = queued.map { ends[$0.id] ?? $0 }
        let task = Task { [lastWrite] in
            _ = try? await lastWrite?.value
            try await commit(queued: meant, unqueued: unqueued)
        }
        lastWrite = task
        return task
    }

    /// The actions that take their text out of the same page are saved together: the disk holds the text of each one time.
    private func commit(queued: [QueuedAction], unqueued: [String] = []) async throws {
        var queued = queued.filter { action in all.contains { $0.id == action.id } }
        var closed = closing.filter { unqueued.contains($0.action.id) }
        let pages = Set((queued.map { unsaved[$0.id] } + closed.map(\.leaving)).compactMap { $0?.draft?.ref })
        queued += all.filter { action in !queued.contains { $0.id == action.id } && unsaved[action.id]?.draft.map { pages.contains($0.ref) } == true }
        closed += closing.filter { entry in !unqueued.contains(entry.action.id) && entry.leaving?.draft.map { pages.contains($0.ref) } == true }
        queued = queued.map { ends[$0.id] ?? $0 }
        let ids = queued.map(\.id), gone = closed.map(\.action.id)
        let leaving = (ids.map { unsaved[$0] } + closed.map(\.leaving)).compactMap(\.self).sorted { $0.mark < $1.mark }

        var change = StorageChange()
        change.queued = queued
        change.unqueued = unqueued + gone
        var marks: [ScreenRef: Int] = [:]
        for left in leaving {
            guard let draft = left.draft else { continue }
            change.drafts[draft.ref] = .some(draft.left)
            marks[draft.ref] = left.mark
        }
        do {
            try await storage.apply(change, typedUpTo: marks, freeing: Set(ids + gone))
        } catch {
            stale.formUnion(ids)
            repair()
            throw error
        }
        saved(ids)
        for action in queued where ends[action.id] == action {
            ends[action.id] = nil
            put(action)
        }
        closing.removeAll { gone.contains($0.action.id) }
    }

    private func saved(_ ids: [String]) {
        for id in ids { unsaved[id] = nil }
        stale.subtract(ids)
        storage.release(ids)
    }

    /// The disk did not take a change: it is written again until it does, with a line or without one.
    private func repair() {
        guard repairing == nil else { return }
        repairing = Task { [weak self, repairWait] in
            try? await Task.sleep(for: repairWait)
            guard let self else { return }
            repairing = nil
            let left = all.filter { self.stale.contains($0.id) }, answered = closing.map(\.action.id)
            guard !left.isEmpty || !answered.isEmpty else { return }
            _ = write(queued: left, unqueued: answered) as Task<Void, any Error>
        }
    }
}
