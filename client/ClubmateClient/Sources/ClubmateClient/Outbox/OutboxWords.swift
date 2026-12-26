import Foundation

import ClubmateProtocol

public enum OutboxAnswer: Sendable, Equatable {
    case undo, dismiss, copy, sendNow, sendAgain, keepCurrent
}

public struct OutboxButton: Sendable, Equatable {
    public var answer: OutboxAnswer
    public var title: String
}

public struct OutboxRow: Sendable, Equatable {
    public var title: String
    public var line: String
    public var details: [String]
    public var text: String?
    public var buttons: [OutboxButton]
    public var needsAnswer: Bool
    public var canReport: Bool
}

public struct OutboxQuestion: Sendable, Equatable {
    public var title: String
    public var cancel: String
    public var confirm: String
}

public enum OutboxWords {
    public static let title = "Queued"
    public static let empty = "Nothing queued"
    public static let copy = "Copy"
    public static let dismiss = "Dismiss"
    public static let undo = "Undo"
    public static let report = "Report"
    public static let sendAgain = "Send again"
    public static let newerDraft = "This page has newer text. Send or clear it first, then undo."

    public static func setAside(_ file: URL) -> String {
        "The drafts and the queue on this device could not be opened. The old file is kept as \(file.lastPathComponent)."
    }

    public static let notKeptTitle = "Can't Save Drafts"
    public static let notKept = "Clubmate can't open its drafts and queue on this device. Until it can, text is lost when the app closes, and a change that can't be sent at once is refused. Check the free space, then open Clubmate again."
    public static let notForgottenTitle = "Can't Forget the Mac"
    public static let notForgotten = "This device could not save the request, so nothing was removed. Check the free space, then try again."

    public static let marksUnread = "This device can't read which Mac it was to forget, so it connects to none. Install Clubmate again and pair it with your Macs."

    /// What a person loses when this device forgets the computer.
    public static func forgetting(_ count: Int) -> String? {
        count == 0 ? nil : count == 1 ? "1 item that was not sent is deleted too." : "\(count) items that were not sent are deleted too."
    }

    public static func count(_ actions: [QueuedAction]) -> String? {
        actions.isEmpty ? nil : "\(title) \(actions.count)"
    }

    public static func heading(workspace: String) -> String {
        "\(title) · \(workspace)"
    }

    /// Entries that go out as usual: a client shows them only when they stay for more than a second.
    public static func onTheWay(_ actions: [QueuedAction], online: Bool) -> Bool {
        online && !actions.isEmpty && actions.allSatisfy { [.waiting, .sending].contains($0.state) && $0.tries <= 1 && !$0.unanswered }
    }

    public static func row(_ action: QueuedAction, computer: String, online: Bool, now: Date) -> OutboxRow {
        OutboxRow(
            title: heading(action),
            line: line(action, computer: computer, online: online, now: now),
            details: details(action, computer: computer),
            text: action.changes.isEmpty || action.changes.contains { $0.isText && $0.told($0.mine) == nil } ? action.typed : nil,
            buttons: buttons(action, online: online),
            needsAnswer: action.needsAnswer,
            canReport: action.state == .refused
        )
    }

    public static func text(_ action: QueuedAction, computer: String, online: Bool, now: Date) -> String {
        let row = row(action, computer: computer, online: online, now: now)
        return ([row.title, row.line] + row.details + [row.text].compactMap { $0 }).joined(separator: "\n")
    }

    /// Why an answer did not work; nil when the entry itself now shows it.
    public static func problem(_ error: any Error) -> String? {
        switch error as? OutboxError {
        case .newerDraft?: newerDraft
        case .alreadySent?, .unknownAction?: nil
        default: "Couldn’t save this on this device. Try again."
        }
    }

    public static func question(_ action: QueuedAction, before answer: OutboxAnswer, computer: String) -> OutboxQuestion? {
        switch answer {
        case .sendAgain:
            question(action) ?? replaces(computer)
        case .dismiss where action.typed != nil, .keepCurrent where action.typed != nil:
            OutboxQuestion(title: "Delete your text? This is its only copy.", cancel: "Cancel", confirm: "Delete")
        default: nil
        }
    }

    static func replaces(_ computer: String) -> OutboxQuestion {
        OutboxQuestion(title: "Replace the newer version on \(computer) with yours?", cancel: "Cancel", confirm: "Replace")
    }

    public static func question(_ action: QueuedAction) -> OutboxQuestion? {
        guard action.state == .changed, action.changes.count == 1, let change = action.changes.first, let theirs = change.shown(change.theirs), let mine = change.shown(change.mine) else { return nil }
        return OutboxQuestion(title: "Change \(change.label.lowercased()) from \(theirs) to \(mine)?", cancel: "Cancel", confirm: "Set \(mine)")
    }

    private static func heading(_ action: QueuedAction) -> String {
        switch action.state {
        case .retrying: action.title + " · trying again"
        case .refused: action.title + " didn’t go through"
        case .mayHaveRun: action.title + " may have run"
        default: action.title
        }
    }

    private static func line(_ action: QueuedAction, computer: String, online: Bool, now: Date) -> String {
        switch action.state {
        case .sending where online:
            return "\(computer) · sending"
        case .retrying where online:
            guard let next = action.nextTry, next > now else { return "\(computer) · sending" }
            return "\(computer) · next try in \(minutes(next.timeIntervalSince(now), up: true))"
        case .waiting, .sending, .retrying:
            return "\(computer)\(online ? "" : " is offline") · queued · \(ago(action.at, now: now))"
        case .changed:
            return "Changed on \(computer)"
        case .refused:
            if action.answer?.code == OutboxRules.revoked { return "Access to \(computer) was revoked." }
            return action.answer?.message.flatMap { $0.isEmpty ? nil : $0 } ?? "\(computer) refused it."
        case .mayHaveRun:
            return action.check.map { "Check \($0) on \(computer) before trying again." } ?? "Check it on \(computer) before trying again."
        case .tooOld:
            return "Update Clubmate on \(computer) to send this change."
        case .asks:
            let days = Int(now.timeIntervalSince(action.confirmed ?? action.at) / 86400)
            let why = days == 0 ? "\(computer) was paired again." : "Waiting for \(days) \(days == 1 ? "day" : "days")."
            return why + " " + (online ? "Send now?" : "Send when connected?")
        }
    }

    private static func details(_ action: QueuedAction, computer: String) -> [String] {
        guard action.state == .changed else {
            let parts = action.changes.compactMap { change in change.told(change.mine).map { change.cleared ? "\(change.name) \($0)" : "\(change.name) → \($0)" } }
            return parts.isEmpty ? [] : [parts.joined(separator: " · ")]
        }
        let one = action.changes.count == 1
        return action.changes.flatMap { change in
            [
                change.told(change.theirs).map { "\(change.name) on \(computer) · \($0)" },
                change.told(change.mine).map { one ? "Your change · \($0)" : "Your \(change.label.lowercased()) · \($0)" },
            ].compactMap(\.self)
        }
    }

    private static func buttons(_ action: QueuedAction, online: Bool) -> [OutboxButton] {
        let copies = action.typed != nil ? [OutboxButton(answer: .copy, title: copy)] : []
        switch action.state {
        case .waiting, .sending, .retrying, .tooOld:
            return action.canUndo ? [OutboxButton(answer: .undo, title: undo)] : []
        case .asks:
            return [OutboxButton(answer: .sendNow, title: online ? "Send now" : "Queue again"), OutboxButton(answer: .undo, title: undo)]
        case .changed:
            let theirs = action.changes.count == 1 ? action.changes.first.flatMap { $0.isText ? nil : $0.shown($0.theirs) } : nil
            return copies + [OutboxButton(answer: .sendAgain, title: sendAgain), OutboxButton(answer: .keepCurrent, title: "Keep \(theirs ?? "current")")]
        case .refused, .mayHaveRun:
            return copies + [OutboxButton(answer: .dismiss, title: dismiss)]
        }
    }

    public static func ago(_ date: Date, now: Date) -> String {
        let seconds = now.timeIntervalSince(date)
        return seconds < 60 ? "just now" : minutes(seconds, up: false) + " ago"
    }

    private static func minutes(_ seconds: TimeInterval, up: Bool) -> String {
        let minutes = max(Int(up ? (seconds / 60).rounded(.up) : seconds / 60), 1)
        switch minutes {
        case ..<60: return "\(minutes) min"
        case ..<1440: return "\(minutes / 60) h"
        default: return minutes < 2880 ? "1 day" : "\(minutes / 1440) days"
        }
    }
}

extension QueuedAction {
    /// The words that the person typed, with no picked values.
    public var typed: String? {
        let words = changes.isEmpty ? text : changes.filter { $0.isText && !$0.cleared }.compactMap(\.mine.stringValue).joined(separator: "\n")
        return words?.isEmpty == false ? words : nil
    }
}

extension ActionChange {
    private static let longest = 40

    var name: String { label.prefix(1).uppercased() + label.dropFirst() }

    /// A field that the person types in; a field with named values is a pick.
    var isText: Bool { names.isEmpty && mine.stringValue != nil }

    var cleared: Bool { isText && mine.stringValue == "" }

    func told(_ value: JSONValue?) -> String? {
        isText && value?.stringValue == "" ? "cleared" : shown(value)
    }

    func shown(_ value: JSONValue?) -> String? {
        let text: String? = switch value {
        case .string(let text): names[text] ?? text
        case .bool(let on): on ? "On" : "Off"
        case .number(let number): number.formatted(.number.grouping(.never).locale(Locale(identifier: "en_US_POSIX")))
        default: nil
        }
        guard let text, !text.isEmpty, text.count <= Self.longest, !text.contains(where: \.isNewline) else { return nil }
        return text
    }
}
