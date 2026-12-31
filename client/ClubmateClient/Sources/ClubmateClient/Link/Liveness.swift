struct Liveness: Sendable {
    static let every: Duration = .seconds(5)
    static let limit: Duration = .seconds(10)
    static let hurried: Duration = .seconds(4)

    enum Step: Equatable {
        case ping
        case dead
        case wait(Duration)
    }

    private var heard: SuspendingClock.Instant
    private var due: SuspendingClock.Instant
    private var asked = false
    private var written: SuspendingClock.Instant?
    private var sending: SuspendingClock.Instant?
    private(set) var limit = Self.limit

    init(at now: SuspendingClock.Instant) {
        heard = now
        due = now + Self.every
    }

    mutating func step(at now: SuspendingClock.Instant) -> Step {
        let start = [sending, written.map { max($0, heard) }].compactMap { $0 }.min()
        if let start, now - start >= limit { return .dead }
        if !asked, now >= due {
            asked = true
            due = now + Self.every
            return .ping
        }
        let next = [start.map { $0 + limit }, asked ? nil : due].compactMap { $0 }.min()
        return .wait(min(next.map { $0 - now } ?? .seconds(1), .seconds(1)))
    }

    mutating func hear(at now: SuspendingClock.Instant) {
        heard = now
    }

    mutating func answer() {
        asked = false
        written = nil
        limit = Self.limit
    }

    mutating func startSending(at now: SuspendingClock.Instant) {
        sending = now
    }

    mutating func finishSending(at now: SuspendingClock.Instant, ping: Bool) {
        sending = nil
        if ping { written = now }
    }

    mutating func restart(at now: SuspendingClock.Instant) {
        answer()
        if sending != nil { sending = now }
        hurry(at: now)
    }

    mutating func hurry(at now: SuspendingClock.Instant) {
        heard = now
        due = now
        limit = Self.hurried
    }
}
