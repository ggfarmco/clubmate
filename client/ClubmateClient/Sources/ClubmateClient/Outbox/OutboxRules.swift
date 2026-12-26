import Foundation

import ClubmateProtocol

enum OutboxRules {
    static let life: TimeInterval = 7 * 24 * 3600
    static let maxFailures = 8
    static let firstWait: TimeInterval = 30
    static let longestWait: TimeInterval = 1800
    static let lostWait: TimeInterval = 5

    static let stale = "stale"
    static let unknown = "unknown"
    static let revoked = "revoked"
    static let refused = "refused"
    private static let final: Set<String> = [stale, unknown, "answered", gone, "needs", "repeat", "not_open"]
    private static let gone = "gone"
    private static let pluginError = -32013
    private static let notRunCodes: Set<Int> = [-32012, -32015]
    private static let methodNotFound = -32601
    private static let finalCodes: Set<Int> = [-32600, -32602, -32004, -32010, -32011, -32014]

    enum Outcome: Equatable {
        case landed(ScreenActed)
        case notSent
        case lost
        case revoked
        case unsupported
        case refused(ScreenActed)
        case rejected(ScreenActed)
        case passing(ScreenActed)
    }

    enum Head: Equatable {
        case send(String)
        case wait(Date)
        case blocked
        case idle
    }

    static func outcome(_ answer: ScreenActed) -> Outcome {
        answer.ok ? .landed(answer) : .refused(answer)
    }

    static func outcome(_ error: any Error) -> Outcome {
        switch error as? ChannelError {
        case .notSent: .notSent
        case .revoked: .revoked
        case .lost, nil: .lost
        case .refused(methodNotFound, _, _): .unsupported
        case .refused(_, unknown, let message): .passing(.refusal(unknown, message))
        case .refused(let code, stale, let message) where code != pluginError:
            .rejected(.refusal(gone, message))
        case .refused(pluginError, let reason, let message):
            .refused(.refusal(reason ?? refused, message))
        case .refused(let code, let reason, let message):
            finalCodes.contains(code) || reason.map(final.contains) == true ? .rejected(.refusal(reason ?? refused, message)) : .passing(.refusal(reason ?? "", message))
        }
    }

    static func notRun(_ error: any Error) -> String? {
        switch outcome(error) {
        case .notSent, .revoked, .unsupported: return ""
        case .refused(let answer), .rejected(let answer): return answer.message ?? ""
        case .passing(let answer):
            guard case .refused(let code, let reason, _)? = error as? ChannelError, reason != unknown, notRunCodes.contains(code) else { return nil }
            return answer.message ?? ""
        case .landed, .lost: return nil
        }
    }

    static func isStale(_ error: any Error) -> Bool {
        if case .refused(let answer) = outcome(error) { return answer.code == stale }
        return false
    }

    static func sending(_ action: QueuedAction) -> QueuedAction {
        var next = action
        next.unanswered = action.unanswered || action.state == .sending
        next.state = .sending
        next.tries += 1
        next.nextTry = nil
        return next
    }

    static func after(_ outcome: Outcome, _ action: QueuedAction, now: Date) -> QueuedAction? {
        var next = action
        next.nextTry = nil
        switch outcome {
        case .landed:
            return nil
        case .notSent, .unsupported:
            next.tries = max(next.tries - 1, 0)
            next.state = next.unanswered ? .sending : next.tries > 0 ? .retrying : outcome == .unsupported ? .tooOld : .waiting
            next.nextTry = now.addingTimeInterval(outcome == .unsupported ? longestWait : lostWait)
        case .lost:
            next.unanswered = true
            next.nextTry = now.addingTimeInterval(lostWait)
        case .revoked:
            return cutOff(action)
        case .refused(let answer):
            next.answer = answer
            next.state = answer.code == unknown ? .mayHaveRun : answer.code == stale && action.act.seen != nil ? .changed : .refused
            if next.state == .changed, let current = answer.current { next.learn(current) }
        case .rejected(let answer):
            next.answer = answer
            next.state = next.unanswered ? .mayHaveRun : .refused
        case .passing(let answer):
            next.answer = answer
            next.unanswered = next.unanswered || answer.code == unknown
            next.failures += 1
            guard next.failures < maxFailures else {
                next.state = next.unanswered ? .mayHaveRun : .refused
                return next
            }
            next.state = .retrying
            next.nextTry = now.addingTimeInterval(min(firstWait * pow(2, Double(next.failures - 1)), longestWait))
        }
        return next
    }

    /// An answer that the disk does not take is asked for again, under the same id.
    static func unended(_ action: QueuedAction, _ ended: QueuedAction, now: Date) -> QueuedAction {
        var next = action
        (next.answer, next.unanswered) = (ended.answer, ended.unanswered)
        (next.state, next.nextTry) = (.retrying, now.addingTimeInterval(firstWait))
        return next
    }

    static func cutOff(_ action: QueuedAction) -> QueuedAction {
        guard !action.state.isFinal else { return action }
        var next = action
        next.state = action.tries > 0 ? .mayHaveRun : .refused
        next.answer = .refusal(revoked, "")
        next.nextTry = nil
        return next
    }

    /// Nobody can tell if the access under which it was made was still good: the person decides.
    static func unsure(_ action: QueuedAction) -> QueuedAction {
        guard !action.state.isFinal, action.state != .asks else { return action }
        var next = action
        next.state = action.tries > 0 ? .mayHaveRun : .asks
        next.nextTry = nil
        return next
    }

    static func aged(_ action: QueuedAction, now: Date) -> QueuedAction {
        now.timeIntervalSince(action.confirmed ?? action.at) >= life ? unsure(action) : action
    }

    /// Only the newest of the actions that a page sends by itself has to arrive.
    static func replaces(_ new: QueuedAction, _ old: QueuedAction, inFlight: Set<String>) -> Bool {
        new.isQuiet && old.isQuiet && old.key == new.key && old.act.action == new.act.action && (old.tries == 0 || !inFlight.contains(old.id))
    }

    static func head(_ entries: [QueuedAction], now: Date) -> Head {
        guard let first = entries.first(where: { !$0.state.isFinal }) else { return .idle }
        if first.state == .asks { return .blocked }
        if let next = first.nextTry, next > now { return .wait(next) }
        return .send(first.id)
    }

    static func nextAge(_ entries: [QueuedAction]) -> Date? {
        entries.filter { !$0.state.isFinal && $0.state != .asks }.map { ($0.confirmed ?? $0.at).addingTimeInterval(life) }.min()
    }

    static func followers(of landed: QueuedAction, answer: ScreenActed, in entries: [QueuedAction]) -> [QueuedAction] {
        guard let old = landed.act.seen, let seen = answer.current?["seen"]?.stringValue else { return [] }
        return entries.filter { $0.key == landed.key && $0.tries == 0 && !$0.state.isFinal && ($0.act.seen == old || $0.stands(on: landed)) }.map {
            var next = $0
            next.act.seen = next.marks(after: old, now: seen)
            next.takeUntouched(Dictionary(uniqueKeysWithValues: landed.changes.map { ($0.field, $0.mine) }))
            return next
        }
    }

    /// The edits that wait behind one that met a newer value meet it too. The plugin does not see that in one that puts the old value back.
    static func behind(_ changed: QueuedAction, in entries: [QueuedAction]) -> [QueuedAction] {
        guard changed.state == .changed, let answer = changed.answer, let current = answer.current else { return [] }
        let met = Set(changed.changes.filter { $0.theirs != nil && $0.theirs != $0.base && $0.theirs != $0.mine }.map(\.field))
        return entries.filter { entry in
            entry.id != changed.id && entry.key == changed.key && entry.tries == 0 && !entry.state.isFinal && (entry.act.seen == changed.act.seen || entry.stands(on: changed)) && entry.changes.contains { met.contains($0.field) }
        }.map {
            var next = $0
            (next.state, next.answer, next.nextTry) = (.changed, answer, nil)
            next.learn(current)
            return next
        }
    }

    /// The edits made over one that is taken back stand on the value under it.
    static func without(_ undone: QueuedAction, in entries: [QueuedAction]) -> [QueuedAction] {
        guard let at = entries.firstIndex(where: { $0.id == undone.id }) else { return [] }
        var under = undone.changes
        return entries[(at + 1)...].compactMap { entry in
            guard entry.key == undone.key else { return nil }
            var next = entry
            for index in next.changes.indices {
                guard let old = under.firstIndex(where: { $0.field == next.changes[index].field }) else { continue }
                let change = under.remove(at: old)
                if next.changes[index].base == change.mine, next.changes[index].mine != change.base { next.changes[index].base = change.base }
            }
            return next == entry ? nil : next
        }
    }

    static func again(_ action: QueuedAction, id: String, current: [String: JSONValue], seen: String?, now: Date) -> QueuedAction {
        var next = QueuedAction(act: action.act, computer: action.computer, object: action.object, title: action.title, at: now, text: action.text, check: action.check, changes: action.changes, draft: action.draft)
        next.act.requestId = id
        next.act.seen = seen
        for index in next.changes.indices {
            guard let theirs = current[next.changes[index].field] ?? next.changes[index].theirs else { continue }
            next.changes[index].base = theirs
            next.changes[index].theirs = nil
        }
        next.takeUntouched(current)
        return next
    }
}

extension QueuedAction.State {
    var isFinal: Bool {
        [.refused, .changed, .mayHaveRun].contains(self)
    }
}

extension QueuedAction {
    struct Key: Hashable {
        var computer: String
        var workspace: String
        var object: String
    }

    var key: Key { Key(computer: computer, workspace: act.workspace, object: object) }

    /// Every field that this one changes was changed by `other` first, maybe on another screen, whose `seen` has other marks.
    func stands(on other: QueuedAction) -> Bool {
        act.seen != nil && !changes.isEmpty && changes.allSatisfy { change in other.changes.contains { $0.field == change.field && $0.mine == change.base } }
    }

    /// `seen` after another action landed, sent with `old` and answered with `new`. A mark per field (`f1:title=…;status=…`) is replaced where both
    /// saw the same value, or where this one changes what the other wrote. The rest stay: they say what this screen showed.
    func marks(after old: String, now new: String) -> String {
        guard let own = act.seen, own != old, let mine = SeenMarks(own), let sent = SeenMarks(old), let now = SeenMarks(new) else { return new }
        let changed = Set(changes.map(\.field))
        return SeenMarks(fields: mine.fields.map { field, mark in
            (field, changed.contains(field) || sent[field] == mark ? now[field] ?? mark : mark)
        }).text
    }

    public var canUndo: Bool {
        tries == 0 && !state.isFinal
    }

    public var canDismiss: Bool {
        state.isFinal
    }

    public var needsAnswer: Bool {
        state.isFinal || state == .asks
    }

    /// A form sends all its fields: one that the person did not change must not put an older value back.
    mutating func takeUntouched(_ current: [String: JSONValue]) {
        guard case .object(var fields) = act.value else { return }
        let mine = Set(changes.map(\.field))
        for (field, value) in current where fields[field] != nil && !mine.contains(field) { fields[field] = value }
        act.value = .object(fields)
    }

    mutating func learn(_ current: JSONValue) {
        for index in changes.indices {
            if let theirs = current[changes[index].field] { changes[index].theirs = theirs }
        }
    }
}

private struct SeenMarks {
    private static let prefix = "f1:"

    var fields: [(String, String)]

    init(fields: [(String, String)]) { self.fields = fields }

    init?(_ seen: String) {
        guard seen.hasPrefix(Self.prefix) else { return nil }
        fields = seen.dropFirst(Self.prefix.count).split(separator: ";").compactMap { part in
            let pair = part.split(separator: "=", maxSplits: 1).map(String.init)
            return pair.count == 2 ? (pair[0], pair[1]) : nil
        }
    }

    subscript(field: String) -> String? { fields.first { $0.0 == field }?.1 }

    var text: String { Self.prefix + fields.map { "\($0.0)=\($0.1)" }.joined(separator: ";") }
}

extension ScreenActed {
    static func refusal(_ code: String, _ message: String) -> ScreenActed {
        ScreenActed(ok: false, code: code, message: message)
    }
}

extension ActionDraft {
    func returned(to present: JSONValue?) throws -> JSONValue {
        guard let present, present != left else { return value }
        guard case .object(let mine) = value, case .object(let now) = present else { throw OutboxError.newerDraft(ref) }
        let taken = mine.filter { left?[$0.key] != $0.value }
        guard taken.allSatisfy({ now[$0.key] == left?[$0.key] || now[$0.key] == $0.value }) else { throw OutboxError.newerDraft(ref) }
        return .object(now.merging(taken) { $1 })
    }
}
