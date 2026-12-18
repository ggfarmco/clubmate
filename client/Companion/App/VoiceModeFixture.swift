import Foundation

import CompanionKit

enum VoiceModeFixture {
    static let commands = ["voice.conversation-set", "voice.conversation", "voice.conversation-mic", "voice.conversation-quiet", "voice.conversation-route", "voice.speech", "voice.spoken"]
    static let partial = "Run the migration tests again and tell me which one fails"
    static let speech = "I moved the cart total into its own function and the tests pass. One test, migrate users, still fails. Should I look at it?"

    static func state(face: String, session: String, workspace: String, device: String, rev: Int, sendAt: JSONValue, quiet: Bool = false) -> [String: JSONValue] {
        var state: [String: JSONValue] = [
            "session": .string(session),
            "workspace": .string(workspace),
            "title": .string("Refactor the cart total into its own function"),
            "phase": .string("listening"),
            "chime": .number(0),
            "turn": .number(1),
            "rev": .number(Double(rev)),
            "mic": .bool(true),
            "barge": .bool(true),
            "owner": .string("phone"),
            "ownerDevice": .string(device),
            "speech": .object(["id": .string("sp_1"), "text": .string(speech)]),
        ]
        if quiet { state["quiet"] = .bool(true) }
        switch face {
        case "undo":
            state["phase"] = .string("sending")
            state["sendAt"] = sendAt
        case "sending":
            state["phase"] = .string("sending")
        case "working":
            state["phase"] = .string("waiting")
            state["working"] = .bool(true)
            state["mic"] = .bool(false)
        case "speaking":
            state["phase"] = .string("speaking")
        case "interrupted":
            state["phase"] = .string("speaking")
            state["hold"] = .bool(true)
        case "muted":
            state["muted"] = .bool(true)
            state["mic"] = .bool(false)
        case "asleep":
            state["phase"] = .string("asleep")
            state["mic"] = .bool(false)
        case "call":
            state["phase"] = .string("asleep")
            state["asleepWhy"] = .string("call")
            state["mic"] = .bool(false)
        case "error":
            state["phase"] = .string("waiting")
            state["error"] = .string("The speech model on the Mac stopped answering")
        case "loading":
            state["phase"] = .string("loading")
            state["mic"] = .bool(false)
        case "firstrun":
            state["firstRun"] = .bool(true)
        default:
            break
        }
        return state
    }
}

#if DEBUG
@MainActor
final class FakeVoiceCapture: VoiceModeCapture {
    private var task: Task<Void, Never>?

    func permission() async -> VoicePermission { .granted }

    func startConversation(onChunk: @escaping @MainActor (Data) -> Void, onEvent: @escaping @MainActor (VoiceModeEvent) -> Void) throws {
        guard FixtureFlags.string(forKey: "voiceModePhase") == "hearing" else { return }
        task = Task {
            while !Task.isCancelled {
                onChunk(Data(count: VoiceAudio.chunkBytes))
                try? await Task.sleep(for: .milliseconds(320))
            }
        }
    }

    func stopConversation() async {
        task?.cancel()
        task = nil
    }

    func setInputMuted(_ muted: Bool) {}

    func headphones() -> Bool { false }
}

@MainActor
final class FakeVoiceSink: VoiceModeSink {
    var positionMs: Int { 0 }

    func start(rate: Int) {}

    func play(_ pcm: Data) {}

    func finish(onEnd: @escaping @MainActor () -> Void) {}

    func hold() {}

    func resume() {}

    func stop() {}
}

final class FakeVoiceActivity: CompanionKit.VoiceActivity {
    func probability(_ frame: Data) -> Float { 1 }

    func reset() {}
}
#endif
