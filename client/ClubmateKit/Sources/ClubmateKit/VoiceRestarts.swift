public enum VoiceCaptureEnd: Equatable, Sendable {
    case finished
    case lost
    case gone
}

public struct VoiceRestarts: Sendable {
    public enum Step: Equatable, Sendable {
        case reopen
        case lost
        case gone
    }

    public static let settle = Duration.milliseconds(500)

    public private(set) var left = 3

    public init() {}

    public mutating func next(chosen: Bool, connected: Bool, heard: Bool) -> Step {
        guard connected else { return .gone }
        guard left > 0, chosen || !heard else { return .lost }
        left -= 1
        return .reopen
    }
}
