import Foundation

import ClubmateProtocol

enum OutboxRules {
    static let life: TimeInterval = 7 * 24 * 3600
    static let maxFailures = 8
    static let firstWait: TimeInterval = 30
    static let longestWait: TimeInterval = 1800
    static let lostWait: TimeInterval = 5

    private static let stale = "stale"
    static let unknown = "unknown"
    static let revoked = "revoked"
    static let refused = "refused"
    private static let final: Set<String> = [stale, unknown, "answered", gone, "needs", "needs_team_key", "repeat", "not_open"]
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
            next.state = answer.code == unknown ? .mayHaveRun : .refused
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

    /// Only the newest has to arrive of what a page sends by itself, and of the edits made over the same version of a text.
    static func replaces(_ new: QueuedAction, _ entry: OutboxEntry) -> Bool {
        let old = entry.action
        guard entry.isLive, old.key == new.key, old.act.source == new.act.source, old.isQuiet == new.isQuiet else { return false }
        if new.isQuiet {
            // Different sets of notification IDs acknowledge different rows, even on one page.
            guard new.act.value?["ids"] == old.act.value?["ids"] else { return false }
            return old.tries == 0 || !entry.isBusy
        }
        return new.act.seen != nil && old.act.seen == new.act.seen && old.canUndo && !entry.isBusy
    }

    /// The next text of the same field was typed over this one: what landed is what the person saw.
    static func later(than landed: QueuedAction, _ answer: ScreenActed, in all: [QueuedAction]) -> [QueuedAction] {
        guard let old = landed.act.seen, let new = answer.seen, new != old else { return [] }
        return all.filter { $0.key == landed.key && $0.act.source == landed.act.source && $0.act.seen == old && $0.canUndo }.map { action in
            var next = action
            (next.act.seen, next.act.value) = (new, action.act.value?.seeing(new))
            return next
        }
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
}

extension OutboxRules {
    /// The only place where an entry changes. An event that does not fit the step changes nothing and has no effect.
    static func next(_ entry: OutboxEntry, _ event: OutboxEvent) -> (entry: OutboxEntry, effects: [OutboxEffect]) {
        var next = entry
        let effects = switch event {
        case .pick, .firstWriteSends, .begin, .notWritten, .answered, .callOver: next.send(event)
        case .undo, .returned, .notReturned, .confirm, .dismiss, .recorded, .notRecorded: next.decide(event)
        case .cut, .end, .age, .tryNow, .rebase, .replace, .restore: next.turn(event)
        case .firstWriteOver, .saved, .notSaved, .left, .notLeft: next.store(event)
        }
        return (next, effects)
    }
}

private extension OutboxEntry {
    mutating func send(_ event: OutboxEvent) -> [OutboxEffect] {
        switch (event, step) {
        case (.pick(let attempt), _) where rests:
            step = .sending(attempt: attempt, .picked(isWritten: false))
            return [.send(attempt: attempt)]
        case (.firstWriteSends, .sending(let attempt, .picked)):
            step = .sending(attempt: attempt, .picked(isWritten: true))
        case (.begin(let attempt), .sending(let current, .picked(let isWritten))) where current == attempt && end == nil:
            step = .sending(attempt: attempt, .calling(before: action))
            action = OutboxRules.sending(action)
            return isWritten ? [] : [.write]
        case (.notWritten(let now), .sending(_, .calling(let before))):
            step = .resting
            guard end == nil, !action.state.isFinal else { return [] }
            action = before
            action.nextTry = now.addingTimeInterval(OutboxRules.firstWait)
        case (.answered(let outcome, let now), .sending(let attempt, .calling)), (.answered(let outcome, let now), .sending(let attempt, .returning)):
            return answered(outcome, attempt, now)
        case (.callOver(let attempt), .sending(let current, let stage)) where current == attempt:
            step = .resting
            // The disk says that it was sent, and it was not.
            return stage == .picked(isWritten: true) ? [.write] : []
        default: break
        }
        return []
    }

    mutating func answered(_ outcome: OutboxRules.Outcome, _ attempt: Int, _ now: Date) -> [OutboxEffect] {
        guard end == nil, !action.state.isFinal else { return [] }
        if case .landed(let answer) = outcome {
            guard !answer.existingSession(for: action.act) else {
                step = .sending(attempt: attempt, .returning(answer))
                return [.giveBack]
            }
            step = .closing
            return [.report(answer), .settled(answer), .remove]
        }
        guard let after = OutboxRules.after(outcome, action, now: now) else { return [] }
        if after.state.isFinal, !after.isQuiet {
            step = .sending(attempt: attempt, .recording(after))
            return [.write]
        }
        action = after
        guard after.state.isFinal else { return [.write] }
        step = .closing
        return [.remove]
    }

    mutating func decide(_ event: OutboxEvent) -> [OutboxEffect] {
        switch (event, step) {
        case (.undo, _) where isLive && step != .undoing && action.canUndo:
            step = .undoing
            return [.giveBack]
        case (.returned, .undoing), (.returned, .replaced):
            step = .gone
            return [.release]
        case (.returned, .sending(_, .returning(let answer))):
            step = .gone
            return [.report(answer), .release]
        case (.notReturned, .undoing):
            step = .resting
        case (.confirm(let now), _) where rests && action.state == .asks:
            var sure = action
            (sure.state, sure.confirmed) = (.waiting, now)
            step = .confirming(sure)
            return [.write]
        case (.recorded, .confirming(let sure)):
            step = .resting
            guard end == nil, action.state == .asks else { return [] }
            let act = action.act
            action = sure
            action.act = act
        case (.notRecorded, .confirming):
            step = .resting
        case (.recorded, .sending(_, .recording(let ended))):
            step = .resting
            guard !action.state.isFinal else { return [] }
            action = ended
            return ended.answer.map { [.settled($0)] } ?? []
        case (.notRecorded(let now), .sending(_, .recording(let ended))):
            step = .resting
            if !action.state.isFinal { action = OutboxRules.unended(action, ended, now: now) }
        case (.dismiss, _) where isLive && step != .undoing && action.canDismiss:
            step = .dismissing
            return [.remove]
        default: break
        }
        return []
    }

    mutating func turn(_ event: OutboxEvent) -> [OutboxEffect] {
        switch (event, step) {
        case (.cut, .confirming):
            // The person is asked again, also after a restart.
            step = .resting
            return [.write]
        case (_, .closing), (_, .dismissing), (_, .gone): break
        case (.end(let ended), _) where !action.state.isFinal:
            guard !action.isQuiet else {
                step = .closing
                return [.remove]
            }
            // A revoke wins over a doubt, never the other way round.
            if end?.state.isFinal != true { end = ended }
            return isLive ? [.write] : []
        case (.age(let now), _) where rests:
            let aged = OutboxRules.aged(action, now: now)
            guard aged != action else { return [] }
            action = aged
            guard aged.isQuiet else { return [.write] }
            step = .closing
            return [.remove]
        case (.tryNow, _):
            action.nextTry = nil
        case (.rebase(let moved), _):
            action = moved
            end?.act = moved.act
            return [.write]
        case (.replace(let id), _):
            step = .replaced(by: id)
        case (.restore, .replaced):
            step = .resting
            return end == nil && disk == .kept ? [] : [.write]
        default: break
        }
        return []
    }

    mutating func store(_ event: OutboxEvent) -> [OutboxEffect] {
        switch (event, step) {
        case (.firstWriteOver, _):
            guard var leaving else { break }
            leaving.waits = false
            disk = .new(leaving)
        case (.saved(let wrote), _):
            if end == wrote { (action, end) = (wrote, nil) }
            disk = wrote == meant ? .kept : .behind
            return [.release]
        case (.notSaved, _):
            if disk == .kept { disk = .behind }
        case (.left, _):
            step = .gone
            return [.release]
        case (.notLeft, .dismissing):
            step = .resting
        default: break
        }
        return []
    }
}

extension QueuedAction.State {
    var isFinal: Bool {
        [.refused, .mayHaveRun, .unknown].contains(self)
    }
}

extension QueuedAction {
    struct Key: Hashable {
        var computer: String
        var workspace: String
        var object: String
    }

    var key: Key { Key(computer: computer, workspace: act.workspace, object: object) }

    public var canUndo: Bool {
        tries == 0 && !state.isFinal
    }

    public var canDismiss: Bool {
        state.isFinal
    }

    public var needsAnswer: Bool {
        state.isFinal || state == .asks
    }
}

extension ScreenActed {
    // Another device started this report. The server consumed none of our draft.
    func existingSession(for act: ScreenAct) -> Bool {
        ok && act.action == "continue" && current?["existing"]?.boolValue == true
    }


    static func refusal(_ code: String, _ message: String) -> ScreenActed {
        ScreenActed(ok: false, code: code, message: message)
    }
}

extension ActionDraft {
    func returned(to present: JSONValue?) throws -> JSONValue {
        // A different block may have been edited or queued since this comment left.
        let before = LocalState(draft: value)
        let remaining = LocalState(draft: left ?? .null)
        let sent = before.fields.filter { remaining.fields[$0.key] == nil }
        if sent.count == 1, let (key, event) = sent.first, key.contains(DocumentEdit.separator),
           let group = before.bases.first(where: { $0.value.fields[key] != nil })?.key,
           DocumentEdit(group, event.stringValue)?.key == key {
            var current = LocalState(draft: present ?? .null)
            guard current.fields[key] == nil || current.fields[key] == event else { throw OutboxError.newerDraft(ref) }
            current.type(key, event, over: before.base(of: key), in: group, seen: before.bases[group]?.seen ?? [:])
            return current.draft ?? value
        }
        guard let present, present != left else { return value }
        guard case .object(let mine) = value, case .object(let now) = present else { throw OutboxError.newerDraft(ref) }
        let taken = mine.filter { left?[$0.key] != $0.value }
        guard taken.allSatisfy({ now[$0.key] == left?[$0.key] || now[$0.key] == $0.value }) else { throw OutboxError.newerDraft(ref) }
        return .object(now.merging(taken) { $1 })
    }
}
