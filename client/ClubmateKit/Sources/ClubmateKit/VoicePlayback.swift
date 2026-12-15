import Foundation

@MainActor
public protocol VoiceAudioSink: AnyObject {
    func start(rate: Int)
    func play(_ pcm: Data)
    func finish(onEnd: @escaping @MainActor () -> Void)
    func stop()
}

public enum VoiceSound: Sendable, Equatable {
    case sent
    case replyReady
    case asleep
}

@MainActor
final class VoicePlayback {
    typealias Run = VoiceController.Run

    let speech: String
    private let run: Run
    private let sink: VoiceAudioSink
    private var task: Task<Void, Never>?
    private var cancelled = false

    init(speech: String, run: @escaping Run, sink: VoiceAudioSink) {
        self.speech = speech
        self.run = run
        self.sink = sink
    }

    func begin() {
        sink.start(rate: VoiceSpeechAudio.sampleRate)
        task = Task { await pull() }
    }

    func stop() {
        guard !cancelled else { return }
        cancelled = true
        task?.cancel()
        sink.stop()
    }

    private func pull() async {
        var offset = 0
        while !cancelled {
            let args: JSONValue = .object(["speech": .string(speech), "offset": .number(Double(offset))])
            let result = await run(CommandInvocation(id: "voice.speech", args: args))
            guard !cancelled else { return }
            guard case .success(let value) = result else {
                sink.stop()
                await spoken()
                return
            }
            if let pcm = value["pcm"]?.stringValue.flatMap({ Data(base64Encoded: $0) }), !pcm.isEmpty { sink.play(pcm) }
            let next = Int(value["next"]?.numberValue ?? Double(offset))
            let done = value["done"]?.boolValue ?? false
            if done { break }
            offset = max(next, offset)
        }
        guard !cancelled else { return }
        sink.finish { [weak self] in
            guard let self, !self.cancelled else { return }
            Task { await self.spoken() }
        }
    }

    private func spoken() async {
        guard !cancelled else { return }
        cancelled = true
        _ = await run(CommandInvocation(id: "voice.spoken", args: .object(["speech": .string(speech)])))
    }
}
