import ActivityKit
import AppIntents

struct VoiceActivityAttributes: ActivityAttributes {
    struct ContentState: Codable, Hashable {
        var word: String
        var line: String
        var tone: String
        var muted: Bool
        var paused: Bool
    }

    var title: String
}

@MainActor
enum VoiceActivityBridge {
    static var toggleMute: @MainActor () -> Void = {}
    static var end: @MainActor () -> Void = {}
}

struct MuteVoiceIntent: LiveActivityIntent {
    static let title: LocalizedStringResource = "Mute or unmute voice"

    func perform() async throws -> some IntentResult {
        await MainActor.run { VoiceActivityBridge.toggleMute() }
        return .result()
    }
}

struct EndVoiceIntent: LiveActivityIntent {
    static let title: LocalizedStringResource = "End voice mode"

    func perform() async throws -> some IntentResult {
        await MainActor.run { VoiceActivityBridge.end() }
        return .result()
    }
}
