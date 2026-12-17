public enum VoiceDeviceChange: Equatable {
    case keep
    case reopen
    case end

    public static func action(chosen: Bool, connected: Bool, recording: Bool, heard: Bool, restarts: Int) -> Self {
        if recording { return .keep }
        guard restarts > 0 else { return .end }
        if chosen { return connected ? .reopen : .end }
        return heard ? .end : .reopen
    }
}
