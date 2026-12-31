import Foundation

import ClubmateProtocol

/// All that the queue knows about one action. Only `OutboxRules.next` changes it.
struct OutboxEntry: Sendable, Equatable {
    /// What goes on with the action now. It does one of these at a time.
    enum Step: Sendable, Equatable {
        case resting
        /// `attempt` tells this send from an earlier one that is not over yet.
        case sending(attempt: Int, Stage)
        case undoing
        /// The person let it go out. It counts when the disk has it.
        case confirming(QueuedAction)
        /// Nobody waits for it any more. It is not sent again and cannot be undone, and it stays in the list until the disk lets it go.
        case closing
        case dismissing
        /// A newer action took its place. It comes back when the disk never gets the newer one.
        case replaced(by: String)
        case gone
    }

    enum Stage: Sendable, Equatable {
        /// `isWritten`: the first write, which still goes on, says that it is sent.
        case picked(isWritten: Bool)
        case calling(before: QueuedAction)
        /// It ended. Only an end that is on the disk is shown as one: a restart would send the action again behind the person's back.
        case recording(QueuedAction)
        /// The core took none of the text: it goes back to its page.
        case returning(ScreenActed)
    }

    enum Disk: Sendable, Equatable {
        /// The disk never had it. The write that saves it also takes its text out of the page, so the disk never holds both or none.
        case new(Leaving)
        /// The last write failed: the disk has an older form.
        case behind
        case kept
    }

    struct Leaving: Sendable, Equatable {
        var draft: ActionDraft?
        var mark = 0
        /// Nothing goes out before the first write is over.
        var waits = false
    }

    var action: QueuedAction
    var step: Step = .resting
    var disk: Disk = .kept
    /// How it ends, since its access was revoked or is in doubt. It is not sent any more, and it shows this when the disk has it.
    var end: QueuedAction?

    var id: String { action.id }

    /// It is in the queue: not on its way out of it.
    var isLive: Bool {
        switch step {
        case .resting, .sending, .undoing, .confirming: true
        case .closing, .dismissing, .replaced, .gone: false
        }
    }

    var isShown: Bool { !action.isQuiet && (isLive || step == .closing) }

    /// What the disk has to hold of it now. Each write takes this form when it starts, so a late write never brings an older one back.
    var meant: QueuedAction {
        if let end { return end }
        switch step {
        case .confirming(let sure) where action.state == .asks: return sure
        case .sending(_, .recording(let ended)) where !action.state.isFinal: return ended
        case .sending(_, .picked(isWritten: true)): return OutboxRules.sending(action)
        default: return action
        }
    }

    var leaving: Leaving? {
        if case .new(let leaving) = disk { leaving } else { nil }
    }

    /// A send can use it, or its first write must end before one can.
    var isBusy: Bool {
        if case .sending = step { return true }
        return leaving?.waits == true
    }

    var rests: Bool { step == .resting && end == nil && !isBusy }

    func isReplaced(by ids: Set<String>) -> Bool {
        if case .replaced(let id) = step { ids.contains(id) } else { false }
    }
}

enum OutboxEvent: Sendable, Equatable {
    case pick(attempt: Int)
    /// The first write goes out with the picked send in it.
    case firstWriteSends
    case firstWriteOver
    case begin(attempt: Int)
    case notWritten(Date)
    case answered(OutboxRules.Outcome, Date)
    case callOver(attempt: Int)
    /// The disk took, or did not take, what `confirming` or `recording` waits for.
    case recorded
    case notRecorded(Date)
    case undo
    case returned
    case notReturned
    case confirm(Date)
    /// The line to the computer is cut.
    case cut
    case end(QueuedAction)
    case age(Date)
    case tryNow
    case rebase(QueuedAction)
    case dismiss
    case replace(by: String)
    case restore
    case saved(QueuedAction)
    case notSaved
    case left
    case notLeft
}

enum OutboxEffect: Sendable, Equatable {
    case send(attempt: Int)
    case write
    /// Take it off the disk.
    case remove
    /// Take it off the disk and put its text back in the page, in one write.
    case giveBack
    /// The disk does not have to keep the text of its page any more.
    case release
    /// The screens that wait for it get the answer.
    case report(ScreenActed)
    case settled(ScreenActed)
}
