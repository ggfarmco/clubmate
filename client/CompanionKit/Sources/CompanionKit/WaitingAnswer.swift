import Foundation

public struct WaitingAnswer: Sendable, Equatable {
    public static let here = "Answered"
    public static let elsewhere = "Answered elsewhere"

    public let word: String
    let at: ContinuousClock.Instant
}

public struct WaitingAnswers: Sendable, Equatable {
    private var answers: [String: WaitingAnswer] = [:]

    public init() {}

    public subscript(key: String) -> WaitingAnswer? {
        answers[key]
    }

    public mutating func add(_ key: String, word: String, at: ContinuousClock.Instant) {
        answers[key] = WaitingAnswer(word: word, at: at)
    }

    public mutating func listed(from start: ContinuousClock.Instant) {
        answers = answers.filter { $0.value.at >= start }
    }

    public mutating func clear() {
        answers.removeAll()
    }
}

/// The dock can change before the server replies to a local submission.
public struct DockAnswers {
    private enum State { case pending, removed, accepted }
    private var local: [String: State] = [:]

    public init() {}

    public mutating func submitted(_ id: String) {
        local[id] = .pending
    }

    /// Check the session record only for a removal without a local success.
    public mutating func removed(_ id: String) -> Bool {
        switch local.removeValue(forKey: id) {
        case nil: return true
        case .pending, .removed: local[id] = .removed
        case .accepted: break
        }
        return false
    }

    public mutating func accepted(_ id: String) {
        if local.removeValue(forKey: id) == .pending { local[id] = .accepted }
    }

    @discardableResult
    public mutating func refused(_ id: String) -> Bool {
        local.removeValue(forKey: id) == .removed
    }
}
