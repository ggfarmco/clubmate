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
        fileprivate var client: ClientLine?
        fileprivate var admissionID: UUID?

        @MainActor
        func permits(_ action: QueuedAction) -> Bool {
            guard let client, Outbox.valid(action) else { return false }
            let ref = WorkspaceRef(computer: action.computer, workspace: action.act.workspace)
            guard let proof = try? client.admission(for: ref) else { return false }
            return proof.line == admissionID
        }

        public var channel: any CoreChannel
        public var local: Bool
        public var supports: @Sendable (ScreenAct) -> Bool

        public init(channel: any CoreChannel, local: Bool, supports: @escaping @Sendable (ScreenAct) -> Bool = { _ in true }) {
            self.channel = channel
            self.local = local
            self.supports = supports
        }
    }

    /// Every action in its order, with all that goes on with it. `apply` changes it, and nothing else does.
    private var rows: [OutboxEntry] {
        didSet { announce() }
    }

    private var live: [OutboxEntry] { rows.filter(\.isLive) }

    public var actions: [QueuedAction] { rows.filter(\.isShown).map(\.action) }

    @ObservationIgnored public var onSettled: (@MainActor (QueuedAction, ScreenActed) -> Void)?

    private static let act = "ui.act"
    private static let atOnce = 4
    private static let unsavedWait: TimeInterval = 30

    @ObservationIgnored private var joining: [String: ClientLine] = [:]
    @ObservationIgnored private var retiredRequests: Set<String> = []
    @ObservationIgnored private var binding: Set<String> = []
    @ObservationIgnored private var frozen: Set<String> = []
    @ObservationIgnored let storage: Storage
    @ObservationIgnored private let now: @MainActor () -> Date
    @ObservationIgnored private var lines: [String: (line: Line, number: Int)] = [:]
    @ObservationIgnored private var lineNumber = 0
    @ObservationIgnored private var attempts = 0
    @ObservationIgnored private var lastWrite: Task<Void, any Error>?
    @ObservationIgnored private var alarm: Task<Void, Never>?
    @ObservationIgnored private var listeners: [UUID: (computer: String, stream: AsyncStream<QueueChange>.Continuation)] = [:]
    @ObservationIgnored private var told: [UUID: [QueuedAction]] = [:]
    @ObservationIgnored private var done: [String: [String: ScreenActed]] = [:]
    @ObservationIgnored private var announcing = false

    /// How many times the line to a computer was cut: a join that started before a cut is over.
    @ObservationIgnored private var cuts: [String: Int] = [:]
    @ObservationIgnored private var repairing: Task<Void, Never>?
    @ObservationIgnored private let repairWait: Duration

    public static func open(_ storage: Storage, repairWait: Duration = .seconds(5), now: @escaping @MainActor () -> Date = { Date.now }) async throws -> Outbox {
        let actions = try await storage.queued()
        let retired = try await storage.localHistory().retiredRequests
        return Outbox(storage: storage, actions: actions, retired: retired, repairWait: repairWait, now: now)
    }

    private init(storage: Storage, actions: [QueuedAction], retired: Set<String>, repairWait: Duration, now: @escaping @MainActor () -> Date) {
        self.storage = storage
        self.repairWait = repairWait
        retiredRequests = retired
        rows = actions.filter { !retired.contains($0.id) }.map { OutboxEntry(action: $0) }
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
        continuation.onTermination = { [weak self] _ in
            Task { @MainActor [weak self] in self?.leave(id) }
        }
        Task { @MainActor [weak self] in
            guard let self else { return continuation.finish() }
            join(id, computer, continuation)
        }
        return stream
    }

    /// Compatibility for the local-only Mac host. A raw remote channel never opens the queue.
    public func connect(_ computer: String, _ line: Line) {
        disconnect(computer)
        guard line.local, let client = ClientLine.joiningLocal, client.signedIn.computer.id == computer,
              (line.channel as? CoreLine) === (client.channel as? CoreLine) else { return }
        ClientLine.joiningLocal = nil
        connectLocal(computer, client)
    }

    private func connectLocal(_ computer: String, _ client: ClientLine) {
        let cut = cuts[computer]
        Task { [weak self, weak client] in
            guard let self, let client, cuts[computer] == cut else { return }
            guard (try? await connect(computer, client: client) { .local }) != nil else { return }
            client.access?.refresh = { [weak self, weak client] in
                if let client { self?.connectLocal(computer, client) }
            }
        }
    }

    /// Call on join and on every workspace refresh. The host can decode the
    /// returned list for its catalog. An event or disconnect cancels the read.
    @discardableResult
    public func connect(_ computer: String, client: ClientLine,
                        trust: @escaping @MainActor () -> QueueTrust?) async throws -> JSONValue {
        guard client.isUp, !Task.isCancelled, !frozen.contains(computer), !binding.contains(computer) else { throw AdmissionProblem.pending }
        if ClientLine.joiningLocal === client { ClientLine.joiningLocal = nil }
        disconnect(computer)
        let access = Admission(computer, trust: trust)
        client.access = access
        joining[computer] = client
        defer {
            if joining[computer] === client, client.access == nil || client.access === access {
                joining[computer] = nil
                client.invalidateAdmission()
            }
        }
        _ = try access.check(client)
        try await client.watchWorkspaces()
        _ = try access.check(client)
        let list = try await client.channel.call("workspace.list", .object([:]))
        try Task.checkCancellation()
        let rows = try list.decode([Admission.Row].self)
        guard Set(rows.map(\.id)).count == rows.count, rows.allSatisfy({ !$0.id.isEmpty }) else { throw AdmissionProblem.denied }
        let proof = try access.check(client)
        try await bind(proof, client: client, access: access)
        try Task.checkCancellation()
        _ = try access.check(client)
        access.workspaces = Set(rows.filter { $0.hidden != true }.map(\.id))
        joining[computer] = nil
        var line = Line(channel: client.channel, local: client.signedIn.subject.local)
        line.client = client
        line.admissionID = proof.line
        install(computer, line)
        client.admitted()
        return list
    }

    private func bind(_ proof: WorkspaceAdmission, client: ClientLine, access: Admission) async throws {
        let computer = proof.workspace.computer
        let ref = ScreenRef(workspace: proof.workspace, route: "#queue-generation")
        let current = QueueOrigin(proof, client: client.signedIn, trust: access.initial)
        if client.signedIn.subject.local, let active = try await storage.localHistory().active, active != computer {
            throw AdmissionProblem.replaced
        }
        let saved = try await storage.local(ref)
        _ = try access.check(client)
        let previous = try? saved?.decode(QueueOrigin.self)
        guard previous != current else { return }
        guard binding.insert(computer).inserted else { throw AdmissionProblem.pending }
        defer { binding.remove(computer) }

        let waiting = unended(of: computer)
        // Before the first signed remote join, a cached id alone cannot
        // establish which machine owned a message. Local upgrades keep their
        // queue. The original, independently pinned legacy key also suffices.
        let original: Bool
        if case let .remote(key, _, _, _, _, record) = access.initial {
            original = record?.historicalKey == key && record?.operation == nil
        } else {
            original = client.signedIn.subject.local
        }
        let continuous = previous.map(current.continues) ?? (saved == nil && original)
        if !continuous {
            try await end(waiting, OutboxRules.unverified).value
        } else if !(previous.map(current.sameJournal) ?? client.signedIn.subject.local) {
            try await end(waiting.filter { $0.unanswered || $0.state == .sending }, OutboxRules.unsure).value
        }
        _ = try access.check(client)
        try await storage.write(local: .encoding(current), of: ref)
        guard try await storage.local(ref) == JSONValue.encoding(current) else { throw StorageError.notKept }
    }

    private func install(_ computer: String, _ line: Line) {
        lineNumber += 1
        lines[computer] = (line, lineNumber)
        apply(rows.filter { $0.action.computer == computer && $0.action.state != .retrying }.map { ($0.id, .tryNow) })
        pump()
    }

    public func disconnect(_ computer: String) {
        joining.removeValue(forKey: computer)?.invalidateAdmission()
        lines.removeValue(forKey: computer)?.line.client?.invalidateAdmission()
        cuts[computer, default: 0] += 1
        apply(rows.filter { $0.action.computer == computer }.map { ($0.id, .cut) })
        ring()
    }

    /// Freeze synchronously before saving live input or changing the known id.
    public func freeze(_ computer: String) {
        frozen.insert(computer)
        disconnect(computer)
    }

    /// Freeze before ending the screens. Drain their writes, then let Storage
    /// retire the original rows and advance the known id in a single transition.
    /// On failure the old queue stays frozen until this same switch succeeds.
    public func switchLocal(from previous: LocalHistory, to id: String, pending: Bool) async throws -> LocalHistory {
        if let old = previous.active {
            freeze(old)
            _ = try? await lastWrite?.value
            let held = live.filter { $0.action.computer == old && $0.disk != .kept }
            if !held.isEmpty { try await write(queued: held.map(\.id)).value }
        }
        let history = try await storage.switchLocal(from: previous, to: id, pending: pending)
        retiredRequests.formUnion(history.retiredRequests)
        apply(rows.filter { $0.step != .closing && retiredRequests.contains($0.id) }.map { ($0.id, .left) })
        frozen.remove(id)
        return history
    }

    public func retry(_ computer: String) {
        apply(rows.filter { $0.action.computer == computer }.map { ($0.id, .tryNow) })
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
        disconnect(computer)
        return end(unended(of: computer), rule)
    }

    private func end(_ actions: [QueuedAction], _ rule: (QueuedAction) -> QueuedAction) -> Task<Void, any Error> {
        apply(actions.map { ($0.id, .end(rule($0))) }) ?? Task {}
    }

    /// Also those that a newer action replaced: they can come back.
    private func unended(of computer: String) -> [QueuedAction] {
        rows.filter { $0.step != .closing && $0.action.computer == computer && !$0.action.state.isFinal }.map(\.action)
    }

    public func enqueue(_ action: QueuedAction) async throws {
        try await enqueue(action, leaving: action.draft)
    }

    /// Quick entry has its own field. Its cancellation target may already contain an unrelated draft.
    public func enqueueFromQuickEntry(_ action: QueuedAction) async throws {
        try await enqueue(action, leaving: nil)
    }

    /// Waits while the action can still go out. False: it ended without a success.
    public func delivered(_ action: QueuedAction) async -> Bool {
        for await change in changes(of: action.computer) {
            guard let entry = change.entries.first(where: { $0.id == action.id }) else { return true }
            if entry.state.isFinal { return false }
        }
        return false
    }

    private func enqueue(_ action: QueuedAction, leaving: ActionDraft?) async throws {
        guard !retiredRequests.contains(action.id) else { throw OutboxError.sameRequest }
        guard !frozen.contains(action.computer), !binding.contains(action.computer) else { throw AdmissionProblem.pending }
        guard Self.valid(action) else { throw OutboxError.badRequest }
        guard entry(action.id) == nil else { throw OutboxError.sameRequest }
        var action = action
        (action.state, action.tries, action.failures, action.unanswered, action.nextTry) = (.waiting, 0, 0, false, nil)
        let id = action.id
        let local = lines[action.computer]?.line.local == true && lines[action.computer]?.line.permits(action) == true
        let replaced = Set(live.filter { OutboxRules.replaces(action, $0) }.map(\.id))
        rows.append(OutboxEntry(action: action, disk: .new(.init(draft: leaving, mark: leaving.map(storage.mark) ?? 0, waits: !local))))
        apply(rows.filter { replaced.contains($0.id) || $0.isReplaced(by: replaced) }.map { ($0.id, .replace(by: id)) })
        if let leaving { storage.hold(leaving.ref, for: id) }
        if local {
            pump()
            apply(id, .firstWriteSends)
        }
        let written = write(queued: [id])
        defer {
            apply(id, .firstWriteOver)
            pump()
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
        while let entry = entry(id), entry.isLive, entry.leaving != nil, lines[entry.action.computer] != nil, entry.isBusy || entry.action.tries == 0, now() < deadline {
            try? await Task.sleep(for: .milliseconds(50))
        }
    }

    /// The last try to save an action. It is given up only when the disk says that it is not there; when the disk says nothing, the action stays, `repair` saves it later, and the disk keeps its text in the page until then.
    private func save(_ id: String) async throws {
        let task = Task { [storage, lastWrite] in
            _ = try? await lastWrite?.value
            guard let entry = entry(id), entry.isLive, entry.leaving != nil else { return }
            do {
                return try await commit(queued: [id])
            } catch {
                guard let kept = try? await storage.queued() else { return }
                if let found = kept.first(where: { $0.id == id }) {
                    apply(id, .saved(found))
                    return
                }
            }
            guard let left = self.entry(id), left.isLive else { return }
            let mayHaveRun = left.action.unanswered || left.isBusy && left.action.tries > 0
            apply(id, .left)
            if let answer = left.action.answer, !mayHaveRun { throw OutboxError.refused(answer) }
            throw OutboxError.notKept(mayHaveRun: mayHaveRun)
        }
        lastWrite = task
        try await task.value
    }

    public func cancel(_ id: String) async throws {
        guard let entry = entry(id), entry.isLive else { throw OutboxError.unknownAction }
        guard !frozen.contains(entry.action.computer), let returned = apply(id, .undo) else { throw OutboxError.alreadySent }
        defer { pump() }
        try await returned.value
    }

    private func giveBack(_ id: String) -> Task<Void, any Error> {
        let task = Task { [storage, lastWrite] in
            _ = try? await lastWrite?.value
            guard let entry = entry(id), entry.isLive, entry.step == .undoing || !entry.action.state.isFinal else { return }
            do {
                // Undone only on the disk: a row that the disk holds without a word would come back after a restart.
                if entry.leaving != nil { try await commit(queued: [id]) }
                try await storage.undo(entry.action)
            } catch {
                apply(id, .notReturned)
                throw error
            }
            apply(id, .returned)
        }
        lastWrite = task
        return task
    }

    public func dismiss(_ id: String) async throws {
        guard let entry = entry(id), entry.isLive else { return }
        guard !frozen.contains(entry.action.computer), let removed = apply(id, .dismiss) else { throw OutboxError.alreadySent }
        try await removed.value
    }

    public func confirm(_ id: String) async throws {
        guard let action = entry(id)?.action, lines[action.computer]?.line.permits(action) == true,
              let written = apply(id, .confirm(now())) else { return }
        do {
            try await written.value
        } catch {
            apply(id, .notRecorded(now()))
            throw error
        }
        apply(id, .recorded)
        pump()
    }

    public func answer(_ answer: OutboxAnswer, to action: QueuedAction) async throws {
        guard live.contains(where: { $0.id == action.id && $0.action.key == action.key && $0.action.act == action.act }) else { return }
        switch answer {
        case .undo: try await cancel(action.id)
        case .sendNow: try await confirm(action.id)
        case .dismiss: try await dismiss(action.id)
        case .copy: break
        }
    }

    /// When it fails the disk still holds the queue of the computer: the caller remembers that and tries again, also after a restart.
    public func forget(_ computer: String) async throws {
        freeze(computer)
        defer { frozen.remove(computer) }
        apply(rows.filter { $0.action.computer == computer }.map { ($0.id, .left) })
        ring()
        _ = try? await lastWrite?.value
        try await storage.forget(computer: computer)
    }

    private static func valid(_ action: QueuedAction) -> Bool {
        isRequest(action.id) && !action.object.isEmpty && !action.computer.isEmpty
            && action.act.seen == action.act.value?["seen"]?.stringValue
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
        for key in live.map(\.action.key) where seen.insert(key).inserted {
            guard let line = lines[key.computer]?.line, rows.count(where: { $0.action.computer == key.computer && $0.isBusy }) < Self.atOnce else { continue }
            let same = live.filter { $0.action.key == key }
            guard same.allSatisfy(\.rests), case .send(let id) = OutboxRules.head(same.map(\.action), now: now()),
                  let head = same.first(where: { $0.id == id }), line.permits(head.action) else { continue }
            attempts += 1
            apply(id, .pick(attempt: attempts))
        }
        ring()
    }

    private func send(_ id: String, _ attempt: Int, _ line: Line, number: Int) async {
        defer {
            apply(id, .callOver(attempt: attempt))
            pump()
        }
        guard let action = entry(id)?.action, lines[action.computer]?.number == number, line.permits(action),
              OutboxRules.aged(action, now: now()) == action else { return }
        let written = apply(id, .begin(attempt: attempt))
        /// The action can end or go away while a write or the call goes on.
        func current() -> QueuedAction? {
            guard let entry = entry(id), case .sending(attempt, .calling) = entry.step, entry.end == nil, entry.action.state == .sending,
                  lines[action.computer]?.number == number, line.permits(action) else { return nil }
            return entry.action
        }
        if !line.local, let written {
            do {
                try await written.value
            } catch {
                apply(id, .notWritten(now()))
                return
            }
        }
        guard let sending = current(), OutboxRules.aged(action, now: now()) == action else { return }
        let outcome = await Self.call(line, sending.act)
        guard current() != nil else { return }
        if case .revoked = outcome {
            try? await revoked(sending.computer).value
        } else {
            await settle(id, outcome)
        }
    }

    private func settle(_ id: String, _ outcome: OutboxRules.Outcome) async {
        guard let action = entry(id)?.action else { return }
        var events: [(String, OutboxEvent)] = [(id, .answered(outcome, now()))]
        if case .landed(let answer) = outcome, !answer.existingSession(for: action.act) {
            events += OutboxRules.later(than: action, answer, in: live.map(\.action)).map { ($0.id, .rebase($0)) }
        }
        do {
            try await apply(events)?.value
            apply(id, .recorded)
        } catch {
            guard case .sending(_, .returning) = entry(id)?.step else {
                apply(id, .notRecorded(now()))
                return
            }
            // A newer draft or a failed write must leave the unsent text in the queue.
            await settle(id, .refused(.refusal("answered", "This report already has a session. Your message was not sent.")))
        }
    }

    private func age() {
        apply(rows.filter { !frozen.contains($0.action.computer) }.map { ($0.id, .age(now())) })
    }

    private func ring() {
        alarm?.cancel()
        let resting = live.filter { !frozen.contains($0.action.computer) && $0.rests }.map(\.action)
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
        live.map(\.action).filter { $0.computer == computer && !$0.isQuiet }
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

    private func entry(_ id: String) -> OutboxEntry? {
        rows.first { $0.id == id }
    }

    @discardableResult
    private func apply(_ id: String, _ event: OutboxEvent) -> Task<Void, any Error>? {
        apply([(id, event)])
    }

    /// Changes the entries by the rules, then does what the rules ask for. What goes to the disk goes in one write. Nil: there was nothing to write.
    @discardableResult
    private func apply(_ events: [(String, OutboxEvent)]) -> Task<Void, any Error>? {
        var after = rows, effects: [(entry: OutboxEntry, effect: OutboxEffect)] = []
        func take(_ index: Int, _ event: OutboxEvent) {
            let (entry, asked) = OutboxRules.next(after[index], event)
            after[index] = entry
            effects += asked.map { (entry, $0) }
        }
        for (id, event) in events {
            if let index = after.firstIndex(where: { $0.id == id }) { take(index, event) }
        }
        after.removeAll { $0.step == .gone }
        let ids = Set(after.map(\.id))
        for index in after.indices {
            if case .replaced(let id) = after[index].step, !ids.contains(id) { take(index, .restore) }
        }
        if after != rows { rows = after }

        var queued: [String] = [], unqueued: [String] = [], released: [String] = []
        var work: Task<Void, any Error>?
        for (entry, effect) in effects {
            switch effect {
            case .send(let attempt):
                if let (line, number) = lines[entry.action.computer] { Task { await send(entry.id, attempt, line, number: number) } }
            case .write: queued.append(entry.id)
            case .remove: unqueued.append(entry.id)
            case .giveBack: work = giveBack(entry.id)
            case .release: released.append(entry.id)
            case .report(let answer): done[entry.action.computer, default: [:]][entry.id] = answer
            case .settled(let answer): onSettled?(entry.action, answer)
            }
        }
        if !released.isEmpty { storage.release(released) }
        return queued.isEmpty && unqueued.isEmpty ? work : write(queued: queued, unqueued: unqueued)
    }

    @discardableResult
    private func write(queued: [String] = [], unqueued: [String] = []) -> Task<Void, any Error> {
        let task = Task { [lastWrite] in
            _ = try? await lastWrite?.value
            try await commit(queued: queued, unqueued: unqueued)
        }
        lastWrite = task
        return task
    }

    /// The actions that take their text out of the same page are saved together: the disk holds the text of each one time.
    private func commit(queued: [String], unqueued: [String] = []) async throws {
        var ids = Set(rows.filter { $0.isLive && queued.contains($0.id) }.map(\.id))
        var gone = Set(rows.filter { !$0.isLive && unqueued.contains($0.id) }.map(\.id))
        func page(_ row: OutboxEntry) -> ScreenRef? { row.leaving?.draft?.ref }
        let pages = Set(rows.filter { ids.contains($0.id) || $0.step == .closing && gone.contains($0.id) }.compactMap(page))
        for row in rows where page(row).map(pages.contains) == true {
            if row.isLive { ids.insert(row.id) } else if row.step == .closing { gone.insert(row.id) }
        }
        // What a newer action replaced goes when the disk gets the newer one, not before.
        gone.formUnion(rows.filter { $0.isReplaced(by: ids.union(gone)) }.map(\.id))
        // The disk keeps the order in which it got them. One that it gets late goes in front of those that came after it, so a restart does not send them the other way round.
        let first = rows.firstIndex { $0.leaving != nil && ids.contains($0.id) } ?? rows.endIndex
        let after = rows[first...].filter { $0.leaving == nil && $0.step != .closing && $0.step != .dismissing && !gone.contains($0.id) }.map(\.id)
        ids.formUnion(after)
        let kept = rows.filter { ids.contains($0.id) }.map(\.meant)
        let leaving = rows.filter { ids.contains($0.id) || $0.step == .closing && gone.contains($0.id) }.compactMap(\.leaving).sorted { $0.mark < $1.mark }

        var change = StorageChange()
        change.queued = kept
        change.unqueued = unqueued.filter { entry($0) == nil } + gone + after
        var marks: [ScreenRef: Int] = [:]
        for left in leaving {
            guard let draft = left.draft else { continue }
            change.drafts[draft.ref] = .some(draft.left)
            marks[draft.ref] = left.mark
        }
        do {
            try await storage.apply(change, typedUpTo: marks, freeing: ids.union(gone))
        } catch {
            apply(ids.map { ($0, .notSaved) } + gone.map { ($0, .notLeft) })
            repair()
            throw error
        }
        apply(kept.map { ($0.id, .saved($0)) } + gone.map { ($0, .left) })
    }

    /// The disk did not take a change: it is written again until it does, with a line or without one.
    private func repair() {
        guard repairing == nil else { return }
        repairing = Task { [weak self, repairWait] in
            try? await Task.sleep(for: repairWait)
            guard let self else { return }
            repairing = nil
            let left = live.filter { $0.disk != .kept }.map(\.id)
            let kept = Set(live.filter { $0.disk == .kept }.map(\.id))
            let leaving = rows.filter { $0.step == .closing || $0.isReplaced(by: kept) }.map(\.id)
            guard !left.isEmpty || !leaving.isEmpty else { return }
            try? await write(queued: left, unqueued: leaving).value
            pump()
        }
    }
}
