import Foundation

public struct LoadingPhase: Sendable, Equatable {
    public enum Show: Sendable, Equatable {
        case blank
        case spinner
        case content
    }

    public static let quiet = 0.2
    public static let hold = 0.3
    public static let fade = 0.15

    public private(set) var show: Show
    private var started: Double
    private var spinning: Double?

    public init(ready: Bool, at now: Double) {
        show = ready ? .content : .blank
        started = now
    }

    public mutating func restart(ready: Bool, at now: Double) {
        self = LoadingPhase(ready: ready, at: now)
    }

    public mutating func update(ready: Bool, at now: Double) -> Double? {
        switch show {
        case .content:
            if !ready { restart(ready: false, at: now) }
            return ready ? nil : started + Self.quiet
        case .blank:
            if ready {
                show = .content
                return nil
            }
            guard now >= started + Self.quiet else { return started + Self.quiet }
            show = .spinner
            spinning = now
            return nil
        case .spinner:
            guard ready else { return nil }
            let until = (spinning ?? now) + Self.hold
            guard now >= until else { return until }
            show = .content
            return nil
        }
    }
}
