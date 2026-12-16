import Foundation

@MainActor
public protocol VoiceAudioSink: AnyObject {
    func start(rate: Int)
    func play(_ pcm: Data)
    var positionMs: Int { get }
    func finish(onEnd: @escaping @MainActor () -> Void)
    func hold()
    func resume()
    func stop()
}

public struct VoiceMicrophone: Codable, Sendable, Equatable {
    public let id: String
    public let name: String
    public let headset: Bool
    public let isDefault: Bool

    enum CodingKeys: String, CodingKey {
        case id, name, headset
        case isDefault = "default"
    }

    public init(id: String, name: String, headset: Bool, isDefault: Bool) {
        self.id = id
        self.name = name
        self.headset = headset
        self.isDefault = isDefault
    }
}

@MainActor
public protocol VoiceDevices: AnyObject {
    func headphones() -> Bool
    func micBusy() -> Bool
    func microphones() -> [VoiceMicrophone]
    func watchMicrophones(onChange: @escaping @MainActor () -> Void)
    func watch(onChange: @escaping @MainActor () -> Void)
    func unwatch()
}

public enum VoiceSound: Sendable, Equatable {
    case sent
    case replyReady
    case asleep
    case error
}

@MainActor
final class VoicePlayback {
    typealias Run = VoiceController.Run

    let speech: String
    private let run: Run
    private let sink: VoiceAudioSink
    private var task: Task<Void, Never>?
    private var cancelled = false
    private(set) var held = false

    init(speech: String, run: @escaping Run, sink: VoiceAudioSink) {
        self.speech = speech
        self.run = run
        self.sink = sink
    }

    func begin() {
        sink.start(rate: VoiceSpeechAudio.sampleRate)
        task = Task { await pull() }
    }

    var positionMs: Int { sink.positionMs }

    func hold() {
        guard !cancelled, !held else { return }
        held = true
        sink.hold()
    }

    func resume() {
        guard !cancelled, held else { return }
        held = false
        sink.resume()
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
                let position = sink.positionMs
                sink.stop()
                await spoken(position)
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
            let position = self.sink.positionMs
            Task { await self.spoken(position) }
        }
    }

    private func spoken(_ position: Int) async {
        guard !cancelled else { return }
        cancelled = true
        _ = await run(CommandInvocation(id: "voice.spoken", args: .object(["speech": .string(speech), "positionMs": .number(Double(position))])))
    }
}
