import Foundation

public struct InteractionMark: Codable, Equatable, Sendable {
    public let name: String
    public let at: Double
    public var shown: Double?

    public init(name: String, at: Double, shown: Double? = nil) {
        self.name = name
        self.at = at
        self.shown = shown
    }
}

public struct InteractionStall: Codable, Equatable, Sendable {
    public let at: Double
    public let ms: Double

    public init(at: Double, ms: Double) {
        self.at = at
        self.ms = ms
    }
}

public struct InteractionSample: Codable, Equatable, Sendable {
    public let input: String
    public var commit: Double?
    public var marks: [InteractionMark] = []
    public var stalls: [InteractionStall] = []

    public var worst: Double {
        max(commit ?? 0, stalls.map(\.ms).max() ?? 0)
    }
}

public struct InteractionTrace: Sendable {
    public static let budget = 10.0
    public static let window = 2000.0
    public static let kept = 64

    public private(set) var samples: [InteractionSample] = []
    private var open: InteractionSample?
    private var start = 0.0
    private var woke: Double?
    private var committing = false

    public init() {}

    public var isOpen: Bool { open != nil }

    public mutating func begin(_ input: String, at time: Double) {
        close()
        open = InteractionSample(input: input)
        start = time
        committing = true
    }

    public mutating func wake(at time: Double) {
        woke = time
    }

    public mutating func mark(_ name: String, at time: Double) {
        let at = ms(time)
        guard open != nil, at <= Self.window else { return }
        open?.marks.append(InteractionMark(name: name, at: at))
    }

    public mutating func sleep(at time: Double) -> InteractionSample? {
        guard var sample = open else { return nil }
        let now = ms(time)
        let busy = woke
        woke = nil
        if committing {
            sample.commit = now
            committing = false
        } else if let busy, time - busy > Self.budget / 1000 {
            sample.stalls.append(InteractionStall(at: ms(busy), ms: round((time - busy) * 1000)))
        }
        for index in sample.marks.indices where sample.marks[index].shown == nil { sample.marks[index].shown = now }
        open = sample
        guard now > Self.window else { return nil }
        close()
        return sample
    }

    public mutating func take() -> [InteractionSample] {
        close()
        defer { samples = [] }
        return samples
    }

    private mutating func close() {
        guard let sample = open else { return }
        open = nil
        samples.append(sample)
        if samples.count > Self.kept { samples.removeFirst(samples.count - Self.kept) }
    }

    private func ms(_ time: Double) -> Double {
        round((time - start) * 10000) / 10
    }

    private func round(_ value: Double) -> Double {
        (value * 10).rounded() / 10
    }
}

@MainActor
public enum Interactions {
    public static var trace = InteractionTrace()
    public static var clock: () -> Double = { ProcessInfo.processInfo.systemUptime }
    public private(set) static var lastInput = 0.0
    public private(set) static var lastChange = 0.0

    public static func input(_ name: String, at time: Double? = nil) {
        let now = time ?? clock()
        lastInput = max(lastInput, now)
        trace.begin(name, at: now)
    }

    public static func changed() {
        lastChange = clock()
    }

    public static func mark(_ name: String) {
        guard trace.isOpen else { return }
        trace.mark(name, at: clock())
    }
}
