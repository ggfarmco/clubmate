public struct Reconnect: Sendable, Equatable {
    public static let pauses: [Duration] = [.milliseconds(500), .seconds(1), .seconds(2), .seconds(4), .seconds(8)]
    public static let last: Duration = .seconds(15)
    public static let steady: Duration = .seconds(10)

    private var failures = 0

    public init() {}

    public mutating func next(lived: Duration?) -> Duration {
        if let lived, lived >= Self.steady { failures = 0 }
        defer { failures += 1 }
        return failures < Self.pauses.count ? Self.pauses[failures] : Self.last
    }
}
