public enum VoiceSilentStart {
    static let echoSettles = Duration.seconds(5)

    public static func limit(sinceEcho: Duration?, builtIn: Bool) -> Duration? {
        guard let sinceEcho, sinceEcho < echoSettles else { return nil }
        return builtIn ? .milliseconds(300) : .seconds(3)
    }
}
