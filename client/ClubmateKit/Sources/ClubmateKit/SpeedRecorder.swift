import Foundation

@MainActor
public final class SpeedRecorder {
    public static let every: TimeInterval = 60
    static let quitWait: DispatchTimeInterval = .seconds(1)

    private final class Store: @unchecked Sendable {
        let queue = DispatchQueue(label: "com.clubmate.speed", qos: .utility)
        private let make: @Sendable () -> SpeedDays
        private lazy var days = make()

        init(_ make: @escaping @Sendable () -> SpeedDays) {
            self.make = make
        }

        func save(_ samples: [SpeedSample], failed: @Sendable (String) -> Void) {
            days.add(samples, level: SpeedRecorder.currentLevel())
            do { try days.write() } catch { failed("speed day not saved: \(error.localizedDescription)") }
        }

        func hasStart(of version: String) -> Bool {
            days.hasStart(of: version)
        }
    }

    private let store: Store
    private let failed: @Sendable (String) -> Void
    private var samples: [SpeedSample] = []

    public init(folder: URL, version: String, now: @escaping @Sendable () -> Date = { Date() }, failed: @escaping @Sendable (String) -> Void = { _ in }) {
        self.failed = failed
        store = Store { SpeedDays(folder: folder, version: version, now: now, failed: failed) }
    }

    public func add(_ samples: [SpeedSample]) {
        self.samples += samples
    }

    public func drain() {
        save(then: nil)
    }

    public func quit() {
        let done = DispatchSemaphore(value: 0)
        save(then: done)
        _ = done.wait(timeout: .now() + Self.quitWait)
    }

    public func hasStart(of version: String) async -> Bool {
        let store = store
        return await withCheckedContinuation { reply in
            store.queue.async { reply.resume(returning: store.hasStart(of: version)) }
        }
    }

    public nonisolated static func level(load: Double, cores: Int, thermal: ProcessInfo.ThermalState, lowPower: Bool) -> Int {
        if lowPower || thermal == .serious || thermal == .critical { return 3 }
        let share = load / Double(max(1, cores))
        return share < 0.7 ? 0 : share < 3 ? 1 : 2
    }

    private nonisolated static func currentLevel() -> Int {
        var load = 0.0
        getloadavg(&load, 1)
        let info = ProcessInfo.processInfo
        return level(load: load, cores: info.activeProcessorCount, thermal: info.thermalState, lowPower: info.isLowPowerModeEnabled)
    }

    private func save(then done: DispatchSemaphore?) {
        let batch = samples, store = store, failed = failed
        samples = []
        store.queue.async(qos: done == nil ? .utility : .userInitiated, flags: done == nil ? [] : .enforceQoS) {
            store.save(batch, failed: failed)
            done?.signal()
        }
    }
}
