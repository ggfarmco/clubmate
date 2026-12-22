import Foundation

@MainActor
public struct SpeedLaunch {
    private enum Step<Value> {
        case waiting
        case known(Value)
        case none
    }

    static let longest: TimeInterval = 60

    private let zero: Date?
    private let began = Date()
    private var window = Step<Double>.waiting
    private var content = Step<Double>.waiting
    private var kind = Step<SpeedStart>.waiting
    private var views: [@MainActor () -> SpeedTrace.Content] = []
    private var windowSent = false
    private var contentSent = false

    public init(zero: Date?) {
        self.zero = zero
    }

    public var isOver: Bool {
        if case .waiting = window { return false }
        if case .waiting = content { return false }
        return true
    }

    var isDone: Bool {
        guard isOver else { return false }
        if case .waiting = kind { return false }
        return true
    }

    public mutating func shows(_ view: @escaping @MainActor () -> SpeedTrace.Content) {
        guard case .waiting = content else { return }
        views.append(view)
    }

    public mutating func showsNothing() {
        guard case .waiting = content, views.isEmpty else { return }
        content = .none
    }

    mutating func userActed() {
        guard case .waiting = content else { return }
        content = .none
    }

    public mutating func connected(_ kind: SpeedStart?) {
        guard case .waiting = self.kind else { return }
        self.kind = kind.map(Step.known) ?? .none
    }

    mutating func passEnded(at now: Date, window hasWindow: () -> Bool) -> [SpeedSample] {
        let elapsed = zero.flatMap { ProcessStart.elapsed(since: $0, to: now) }
        if case .waiting = window, hasWindow() { window = elapsed.map(Step.known) ?? .none }
        if case .waiting = content {
            let states = views.map { $0() }
            if states.contains(.ready) {
                content = elapsed.map(Step.known) ?? .none
            } else if !states.isEmpty && states.allSatisfy({ $0 == .bare || $0 == .gone }) || now.timeIntervalSince(began) >= Self.longest {
                content = .none
            }
            if case .waiting = content {} else { views = [] }
        }
        guard case .known(let start) = kind else { return [] }
        var samples: [SpeedSample] = []
        if case .known(let ms) = window, !windowSent {
            windowSent = true
            samples.append(.time(start.window(), ms))
        }
        if case .known(let ms) = content, !contentSent {
            contentSent = true
            samples.append(.time(start.content(), ms))
        }
        return samples
    }
}
