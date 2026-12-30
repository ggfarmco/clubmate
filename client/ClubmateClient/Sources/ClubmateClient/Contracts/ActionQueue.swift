import Foundation

import ClubmateProtocol

public struct ActionDraft: Codable, Sendable, Equatable {
    public var ref: ScreenRef
    public var value: JSONValue
    public var left: JSONValue?

    public init(ref: ScreenRef, value: JSONValue, left: JSONValue? = nil) {
        self.ref = ref
        self.value = value
        self.left = left
    }
}

public struct QueuedAction: Codable, Sendable, Equatable, Identifiable {
    public enum State: String, Codable, Sendable {
        case waiting, sending, retrying, refused, mayHaveRun, tooOld, asks
        /// A newer app saved it. It stays with its text and is never sent, and the disk keeps the state that it had.
        case unknown

        public init(from decoder: any Decoder) throws {
            self = try Self(rawValue: decoder.singleValueContainer().decode(String.self)) ?? .unknown
        }
    }

    public var act: ScreenAct
    public var computer: String
    public var object: String
    public var title: String
    public var at: Date
    public var state: State
    public var answer: ScreenActed?
    public var text: String?
    public var check: String?
    public var draft: ActionDraft?
    public var tries = 0
    public var failures = 0
    public var unanswered = false
    public var nextTry: Date?
    public var confirmed: Date?
    /// Sent by the screen itself and not by a person: no list or count shows it, and it never asks.
    public var quiet: Bool?

    public var id: String { act.requestId }
    public var isQuiet: Bool { quiet == true }

    public init(act: ScreenAct, computer: String, object: String, title: String, at: Date, state: State = .waiting, answer: ScreenActed? = nil, text: String? = nil, check: String? = nil, draft: ActionDraft? = nil, quiet: Bool? = nil) {
        self.act = act
        self.computer = computer
        self.object = object
        self.title = title
        self.at = at
        self.state = state
        self.answer = answer
        self.text = text
        self.check = check
        self.draft = draft
        self.quiet = quiet
    }
}

public struct QueueChange: Sendable, Equatable {
    public var computer: String
    public var entries: [QueuedAction]
    public var done: [String: ScreenActed]

    public init(computer: String, entries: [QueuedAction], done: [String: ScreenActed] = [:]) {
        self.computer = computer
        self.entries = entries
        self.done = done
    }
}

public protocol ActionQueue: Sendable {
    func enqueue(_ action: QueuedAction) async throws
    func cancel(_ id: String) async throws
    func entries(of computer: String) async throws -> [QueuedAction]
    func changes(of computer: String) -> AsyncStream<QueueChange>
}
