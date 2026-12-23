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
