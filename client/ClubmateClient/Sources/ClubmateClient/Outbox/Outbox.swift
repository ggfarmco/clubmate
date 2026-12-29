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

    @ObservationIgnored private var joining: [String: ClientLine] = [:]
    @ObservationIgnored private var retiredRequests: Set<String> = []
    @ObservationIgnored private var binding: Set<String> = []
    @ObservationIgnored private var frozen: Set<String> = []
    @ObservationIgnored let storage: Storage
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
        let actions = try await storage.queued()
        let retired = try await storage.localHistory().retiredRequests
        return Outbox(storage: storage, actions: actions, retired: retired, repairWait: repairWait, now: now)
    }

    private init(storage: Storage, actions: [QueuedAction], retired: Set<String>, repairWait: Duration, now: @escaping @MainActor () -> Date) {
        self.storage = storage
        self.repairWait = repairWait
        retiredRequests = retired
        all = actions.filter { !retired.contains($0.id) }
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

        let waiting = all.filter { $0.computer == computer && !$0.state.isFinal }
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
        for index in all.indices where all[index].computer == computer && all[index].state != .retrying {
            all[index].nextTry = nil
        }
        pump()
    }

    public func disconnect(_ computer: String) {
        joining.removeValue(forKey: computer)?.invalidateAdmission()
        lines.removeValue(forKey: computer)?.line.client?.invalidateAdmission()
        cuts[computer, default: 0] += 1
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
            let held = all.filter { $0.computer == old && (unsaved[$0.id] != nil || stale.contains($0.id)) }
            if !held.isEmpty { try await write(queued: held) }
        }
        let history = try await storage.switchLocal(from: previous, to: id, pending: pending)
        retiredRequests.formUnion(history.retiredRequests)
        for action in all where retiredRequests.contains(action.id) { drop(action.id) }
        frozen.remove(id)
        return history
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
        disconnect(computer)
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
        guard !inFlight.contains(action.id), !closing.contains(where: { $0.action.id == action.id }),
              !all.contains(where: { $0.id == action.id }) else { throw OutboxError.sameRequest }
        var action = action
        (action.state, action.tries, action.failures, action.unanswered, action.nextTry) = (.waiting, 0, 0, false, nil)
        let id = action.id
        let local = lines[action.computer]?.line.local == true && lines[action.computer]?.line.permits(action) == true
        let replaced = all.filter { OutboxRules.replaces(action, $0, inFlight: inFlight) }.map(\.id)
        replaced.forEach { drop($0) }
        all.append(action)
        unsaved[id] = Leaving(draft: leaving, mark: leaving.map(storage.mark) ?? 0)
        if let leaving { storage.hold(leaving.ref, for: id) }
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
        guard !frozen.contains(action.computer), action.canUndo, undoing.insert(id).inserted else { throw OutboxError.alreadySent }
        defer {
            undoing.remove(id)
            pump()
        }
        try await returnDraft(id)
    }

    private func returnDraft(_ id: String, answer: ScreenActed? = nil) async throws {
        let task = Task { [storage, lastWrite] in
            _ = try? await lastWrite?.value
            guard let action = all.first(where: { $0.id == id && (answer == nil || !$0.state.isFinal) }) else { return }
            // Undone only on the disk: a row that the disk holds without a word would come back after a restart.
            if unsaved[id] != nil { try await commit(queued: [action]) }
            try await storage.undo(action)
            if let answer { done[action.computer, default: [:]][id] = answer }
            drop(id)
        }
        lastWrite = task
        try await task.value
    }

    public func dismiss(_ id: String) async throws {
        guard let action = all.first(where: { $0.id == id }) else { return }
        guard !frozen.contains(action.computer), action.canDismiss else { throw OutboxError.alreadySent }
        let place = drop(id)
        do {
            try await write(unqueued: [id])
        } catch {
            all.insert(action, at: min(place, all.count))
            throw error
        }
    }

    public func confirm(_ id: String) async throws {
        guard var action = all.first(where: { $0.id == id }), action.state == .asks, ends[id] == nil,
              lines[action.computer]?.line.permits(action) == true else { return }
        action.state = .waiting
        action.confirmed = now()
        let cut = cuts[action.computer]
        try await write(queued: [action])
        guard cuts[action.computer] == cut, all.contains(where: { $0.id == id && $0.state == .asks }) else { return }
        put(action)
        pump()
    }

    public func answer(_ answer: OutboxAnswer, to action: QueuedAction) async throws {
        guard all.contains(where: { $0.id == action.id && $0.key == action.key && $0.act == action.act }) else { return }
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
        for id in all.filter({ $0.computer == computer }).map(\.id) { drop(id) }
        let gone = closing.filter { $0.action.computer == computer }.map(\.action.id)
        closing.removeAll { gone.contains($0.action.id) }
        storage.release(gone)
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
        for action in all where seen.insert(action.key).inserted {
            guard let line = lines[action.computer], all.count(where: { $0.computer == action.computer && inFlight.contains($0.id) }) < Self.atOnce else { continue }
            let same = all.filter { $0.key == action.key }
            guard !same.contains(where: { inFlight.contains($0.id) || undoing.contains($0.id) || ends[$0.id] != nil }), case .send(let id) = OutboxRules.head(same, now: now()),
                  let head = same.first(where: { $0.id == id }), line.line.permits(head) else { continue }
            inFlight.insert(id)
            Task { await send(id, line.line, number: line.number) }
        }
        ring()
    }

    private func send(_ id: String, _ line: Line, number: Int) async {
        defer {
            starting.remove(id)
            inFlight.remove(id)
            pump()
        }
        guard let action = all.first(where: { $0.id == id }), !undoing.contains(id), ends[id] == nil,
              lines[action.computer]?.number == number, line.permits(action),
              OutboxRules.aged(action, now: now()) == action else { return }
        let sending = OutboxRules.sending(action)
        put(sending)
        let isWritten = starting.remove(id) != nil
        let written = isWritten ? nil : write(queued: [sending]) as Task<Void, any Error>
        if !line.local, let written {
            do {
                try await written.value
            } catch {
                if isSending(id), lines[action.computer]?.number == number {
                    var back = action
                    back.nextTry = now().addingTimeInterval(OutboxRules.firstWait)
                    put(back)
                }
                return
            }
        }
        func current() -> Bool {
            lines[action.computer]?.number == number && line.permits(action) && ends[id] == nil && isSending(id)
        }
        guard current(), OutboxRules.aged(action, now: now()) == action else { return }
        let outcome = await Self.call(line, sending.act)
        guard current() else { return }
        if case .revoked = outcome {
            try? await revoked(sending.computer).value
        } else {
            await settle(id, outcome)
        }
    }

    /// The action can end or go away while a write goes on.
    private func isSending(_ id: String) -> Bool {
        all.contains { $0.id == id && $0.state == .sending }
    }

    private func settle(_ id: String, _ outcome: OutboxRules.Outcome) async {
        guard let action = all.first(where: { $0.id == id }) else { return }
        if case .landed(let answer) = outcome {
            if answer.existingSession(for: action.act) {
                do {
                    try await returnDraft(id, answer: answer)
                } catch {
                    // A newer draft or a failed write must leave the unsent text in the queue.
                    await settle(id, .refused(.refusal("answered", "This report already has a session. Your message was not sent.")))
                }
                return
            }
            done[action.computer, default: [:]][id] = answer
            close(action)
            onSettled?(action, answer)
            let later = OutboxRules.later(than: action, answer, in: all)
            later.forEach(put)
            try? await write(queued: later, unqueued: [id])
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
        do {
            try await write(queued: [next])
        } catch {
            guard all.contains(where: { $0.id == id && !$0.state.isFinal }) else { return }
            return put(OutboxRules.unended(action, next, now: now()))
        }
        finish(next)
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
        let old = all.filter { !frozen.contains($0.computer) && !inFlight.contains($0.id) }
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
        let resting = all.filter { !frozen.contains($0.computer) && !inFlight.contains($0.id) }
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
