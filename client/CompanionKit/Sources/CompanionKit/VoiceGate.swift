import CoreML
import Foundation

public protocol VoiceActivity: AnyObject {
    func probability(_ frame: Data) -> Float
    func reset()
}

public final class SileroVAD: VoiceActivity {
    public static let resource = "silero-vad-v6"
    public static let frameSamples = 512
    static let contextSamples = 64
    static let stateSize = 128

    private let model: MLModel
    private let input: MLMultiArray
    private var hidden: MLMultiArray
    private var cell: MLMultiArray
    private var context = [Float](repeating: 0, count: SileroVAD.contextSamples)

    static var bundled: URL? {
        Bundle.module.url(forResource: resource, withExtension: "mlmodelc")
    }

    public convenience init?() {
        guard let url = Self.bundled else { return nil }
        self.init(url: url)
    }

    public init?(url: URL) {
        let configuration = MLModelConfiguration()
        configuration.computeUnits = .cpuOnly
        guard let model = try? MLModel(contentsOf: url, configuration: configuration),
              let input = try? MLMultiArray(shape: [1, NSNumber(value: Self.contextSamples + Self.frameSamples)], dataType: .float32),
              let hidden = Self.zeros(),
              let cell = Self.zeros() else { return nil }
        self.model = model
        self.input = input
        self.hidden = hidden
        self.cell = cell
    }

    public func reset() {
        context = [Float](repeating: 0, count: Self.contextSamples)
        hidden = Self.zeros() ?? hidden
        cell = Self.zeros() ?? cell
    }

    public func probability(_ frame: Data) -> Float {
        guard frame.count == Self.frameSamples * 2 else { return 0 }
        let samples = frame.withUnsafeBytes { raw in
            raw.bindMemory(to: Int16.self).map { Float(Int16(littleEndian: $0)) / 32768 }
        }
        let window = context + samples
        let pointer = input.dataPointer.bindMemory(to: Float.self, capacity: window.count)
        for (index, value) in window.enumerated() {
            pointer[index] = value
        }
        context = Array(samples.suffix(Self.contextSamples))
        let features = try? MLDictionaryFeatureProvider(dictionary: ["audio_input": input, "hidden_state": hidden, "cell_state": cell])
        guard let features, let output = try? model.prediction(from: features),
              let score = output.featureValue(for: "vad_output")?.multiArrayValue,
              let nextHidden = output.featureValue(for: "new_hidden_state")?.multiArrayValue,
              let nextCell = output.featureValue(for: "new_cell_state")?.multiArrayValue else { return 0 }
        hidden = nextHidden
        cell = nextCell
        return score[0].floatValue
    }

    private static func zeros() -> MLMultiArray? {
        guard let array = try? MLMultiArray(shape: [1, NSNumber(value: stateSize)], dataType: .float32) else { return nil }
        let pointer = array.dataPointer.bindMemory(to: Float.self, capacity: stateSize)
        pointer.initialize(repeating: 0, count: stateSize)
        return array
    }
}

public enum VoiceGateOutput: Equatable, Sendable {
    case onset
    case speech(Data)
    case speechEnded
    case silence(ms: Int)
}

public final class VoiceGate {
    public static let frameBytes = SileroVAD.frameSamples * 2
    public static let frameMs = SileroVAD.frameSamples * 1000 / VoiceAudio.sampleRate
    public static let preRollFrames = 11
    public static let on: Float = 0.5
    public static let off: Float = 0.35
    public static let silenceStepMs = 320
    public static let idleStepMs = 2000
    public static let warmMs = 10_000

    private let model: VoiceActivity
    private var rest = Data()
    private var preRoll: [Data] = []
    private var speaking = false
    private var silentMs = VoiceGate.warmMs
    private var owedMs = 0

    public init(model: VoiceActivity) {
        self.model = model
    }

    public var hearing: Bool {
        speaking
    }

    public func reset() {
        model.reset()
        rest = Data()
        preRoll = []
        speaking = false
        silentMs = Self.warmMs
        owedMs = 0
    }

    public func feed(_ pcm: Data) -> [VoiceGateOutput] {
        rest.append(pcm)
        var outputs: [VoiceGateOutput] = []
        var run = Data()
        func flush() {
            guard !run.isEmpty else { return }
            outputs.append(.speech(run))
            run = Data()
        }
        while rest.count >= Self.frameBytes {
            let frame = Data(rest.prefix(Self.frameBytes))
            rest.removeFirst(Self.frameBytes)
            let score = model.probability(frame)
            let was = speaking
            speaking = score >= Self.on || (was && score >= Self.off)
            if speaking {
                if !was {
                    outputs.append(.onset)
                    run.append(preRoll.reduce(into: Data()) { $0.append($1) })
                    preRoll = []
                }
                run.append(frame)
                silentMs = 0
                owedMs = 0
            } else {
                if was {
                    flush()
                    outputs.append(.speechEnded)
                }
                preRoll.append(frame)
                if preRoll.count > Self.preRollFrames { preRoll.removeFirst() }
                silentMs += Self.frameMs
                owedMs += Self.frameMs
            }
        }
        flush()
        let step = silentMs < Self.warmMs ? Self.silenceStepMs : Self.idleStepMs
        if !speaking, owedMs >= step {
            outputs.append(.silence(ms: owedMs))
            owedMs = 0
        }
        return outputs
    }
}
