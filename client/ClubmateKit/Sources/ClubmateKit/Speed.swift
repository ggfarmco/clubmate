import Foundation

@MainActor
public enum Speed {
    public static var launch: SpeedLaunch?
    public static var recorder: SpeedRecorder?
    public static var cost: SpeedCost?
    private static var trace = SpeedTrace()

    public static func input(at time: TimeInterval, kind: SpeedInput) {
        timed { trace.input(at: time, kind: kind) }
    }

    public static func hand() -> SpeedInput.Token? {
        trace.hand()
    }

    public static func begin(_ open: SpeedOpen, state: @escaping @MainActor () -> SpeedTrace.Content) {
        guard trace.hand() != nil else { return }
        timed {
            launch?.userActed()
            trace.begin(open, state: state)
        }
    }

    public static func begin(_ open: SpeedOpen, from token: SpeedInput.Token, state: @escaping @MainActor () -> SpeedTrace.Content) {
        timed {
            launch?.userActed()
            trace.begin(open, from: token, state: state)
        }
    }

    public static func woke(at time: TimeInterval) {
        timed { trace.woke(at: time) }
    }

    @discardableResult
    public static func passEnded(at time: TimeInterval, window: () -> Bool = { true }) -> [SpeedSample] {
        let open = trace.isOpen
        let samples = timed {
            var samples = trace.passEnded(at: time)
            if var launch {
                self.launch = nil
                samples += launch.passEnded(at: Date(), window: window)
                if launch.isOver { trace.countsHangs = true }
                if !launch.isDone { self.launch = launch }
            }
            recorder?.add(samples)
            return samples
        }
        cost?.passEnded(open: open)
        return samples
    }

    private static func timed<Value>(_ work: () -> Value) -> Value {
        guard cost != nil else { return work() }
        let start = clock_gettime_nsec_np(CLOCK_UPTIME_RAW)
        defer { cost?.spent += clock_gettime_nsec_np(CLOCK_UPTIME_RAW) - start }
        return work()
    }
}

public struct SpeedCost: Sendable {
    public static let variable = "CLUBMATE_TEST_SPEED_COST"

    var spent: UInt64 = 0
    private var opened: [Double] = []
    private var idle: [Double] = []

    public init() {}

    mutating func passEnded(open: Bool) {
        let ms = Double(spent) / 1_000_000
        spent = 0
        if open { opened.append(ms) } else { idle.append(ms) }
    }

    public var line: String {
        "speed cost: " + [("open", opened), ("idle", idle)].map { name, all in
            let sorted = all.sorted()
            let mean = all.reduce(0, +) / Double(max(1, all.count))
            let p99 = sorted.isEmpty ? 0 : sorted[min(sorted.count - 1, Int(Double(sorted.count) * 0.99))]
            return String(format: "%@ passes %d mean %.4f p99 %.4f max %.4f ms", name, all.count, mean, p99, sorted.last ?? 0)
        }.joined(separator: ", ")
    }
}
