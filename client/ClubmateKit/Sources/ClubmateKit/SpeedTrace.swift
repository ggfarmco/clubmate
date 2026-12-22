import Foundation

public enum SpeedInput: Equatable, Sendable {
    case down
    case up
    case key(typing: Bool)

    public struct Token: Equatable, Sendable {
        let at: TimeInterval
    }
}

@MainActor
public struct SpeedTrace {
    public enum Content: Sendable {
        case waiting
        case ready
        case bare
        case gone
    }

    public static let hang = 0.25
    public static let leaves: TimeInterval = 2
    public static let longest: TimeInterval = 60

    private struct Opened {
        let open: SpeedOpen
        let zero: TimeInterval
        let handed: Bool
        let state: @MainActor () -> Content
        var framed = false
    }

    public var countsHangs = false
    private var inputs: [(at: TimeInterval, kind: SpeedInput)] = []
    private var heldDown: Double?
    private var opened: Opened?
    private var replaced: [Opened] = []
    private var woke: TimeInterval?

    public init() {}

    public var isOpen: Bool { opened != nil }

    public mutating func input(at time: TimeInterval, kind: SpeedInput) {
        inputs.append((time, kind))
    }

    public func hand() -> SpeedInput.Token? {
        inputs.last.map { SpeedInput.Token(at: $0.at) }
    }

    public mutating func begin(_ open: SpeedOpen, state: @escaping @MainActor () -> Content) {
        guard let zero = inputs.last?.at else { return }
        begin(Opened(open: open, zero: zero, handed: false, state: state))
    }

    public mutating func begin(_ open: SpeedOpen, from token: SpeedInput.Token, state: @escaping @MainActor () -> Content) {
        begin(Opened(open: open, zero: token.at, handed: true, state: state))
    }

    public mutating func woke(at time: TimeInterval) {
        woke = time
    }

    public mutating func passEnded(at time: TimeInterval) -> [SpeedSample] {
        var samples = replaced.filter { time - $0.zero >= Self.leaves }.map { SpeedSample.count($0.open.action(.left)) }
        replaced = []
        for input in inputs { count(input, at: time, into: &samples) }
        inputs = []
        if countsHangs, let woke, time - woke >= Self.hang { samples.append(.time(SpeedAction.hang, Self.ms(time - woke))) }
        woke = nil
        if let sample = advance(at: time) { samples.append(sample) }
        return samples
    }

    private mutating func begin(_ next: Opened) {
        if let old = opened {
            if old.open == .workspace, !old.framed, next.open != .workspace { return }
            if old.framed { replaced.append(old) }
        }
        opened = next
    }

    private mutating func count(_ input: (at: TimeInterval, kind: SpeedInput), at time: TimeInterval, into samples: inout [SpeedSample]) {
        let took = Self.ms(time - input.at)
        let down = heldDown
        heldDown = nil
        switch input.kind {
        case .down:
            if let down { samples.append(.time(SpeedAction.input, down)) }
            heldDown = took
        case .up:
            samples.append(.time(SpeedAction.input, max(took, down ?? 0)))
        case .key(let typing):
            if let down { samples.append(.time(SpeedAction.input, down)) }
            samples.append(.time(SpeedAction.input, took))
            if typing { samples.append(.time(SpeedAction.type, took)) }
        }
    }

    private mutating func advance(at time: TimeInterval) -> SpeedSample? {
        guard var current = opened else { return nil }
        let took = time - current.zero
        if took >= Self.longest {
            opened = nil
            return current.handed && !current.framed ? nil : .count(current.open.action(.timeout))
        }
        switch current.state() {
        case .gone:
            opened = nil
            return took >= Self.leaves ? .count(current.open.action(.left)) : nil
        case .ready:
            opened = nil
            return .time(current.open.action(current.framed ? .content : .kept), Self.ms(took))
        case .bare:
            opened = nil
            return current.framed ? nil : .time(current.open.action(.local), Self.ms(took))
        case .waiting:
            guard !current.framed else { return nil }
            current.framed = true
            opened = current
            return .time(current.open.action(.local), Self.ms(took))
        }
    }

    private static func ms(_ seconds: TimeInterval) -> Double {
        max(0, seconds * 1000)
    }
}
