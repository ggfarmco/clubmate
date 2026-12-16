import AVFoundation
import AppKit
import Foundation

import ClubmateKit

@MainActor
final class VoicePlayer: VoiceAudioSink {
    private let own = AVAudioEngine()
    private let shared: VoiceEngine
    private var engine: AVAudioEngine
    private let node = AVAudioPlayerNode()
    private var format: AVAudioFormat?
    private var generation = 0
    private var leftover: UInt8?
    private var running = false
    private var lastPosition = 0
    private var fade: Task<Void, Never>?

    init(shared: VoiceEngine) {
        self.shared = shared
        engine = own
    }

    static let fadeTime = Duration.milliseconds(40)
    static let fadeSteps = 8

    var positionMs: Int {
        if running, let now = node.lastRenderTime, let time = node.playerTime(forNodeTime: now), time.sampleRate > 0 {
            lastPosition = max(0, Int(Double(time.sampleTime) / time.sampleRate * 1000))
        }
        return lastPosition
    }

    func start(rate: Int) {
        stop()
        leftover = nil
        lastPosition = 0
        node.volume = 1
        guard let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: Double(rate), channels: 1, interleaved: false) else { return }
        let target = shared.echoCancelled ? shared.engine : own
        if node.engine !== target {
            node.engine?.detach(node)
            target.attach(node)
            self.format = nil
        }
        engine = target
        if self.format != format {
            if self.format != nil { engine.disconnectNodeOutput(node) }
            engine.connect(node, to: engine.mainMixerNode, format: format)
            self.format = format
        }
        do {
            if !engine.isRunning { try engine.start() }
            node.play()
            running = true
        } catch {
            running = false
        }
    }

    func play(_ pcm: Data) {
        guard running, let buffer = buffer(pcm) else { return }
        node.scheduleBuffer(buffer)
    }

    func finish(onEnd: @escaping @MainActor () -> Void) {
        guard running, let format, let marker = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 1) else { return onEnd() }
        marker.frameLength = 1
        let generation = generation
        node.scheduleBuffer(marker, completionCallbackType: .dataPlayedBack) { [weak self] _ in
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    guard let self, self.generation == generation else { return }
                    onEnd()
                }
            }
        }
    }

    func hold() {
        guard running else { return }
        _ = positionMs
        ramp(to: 0) { [weak self] in self?.node.pause() }
    }

    func resume() {
        guard running else { return }
        node.volume = 0
        node.play()
        ramp(to: 1) {}
    }

    func stop() {
        generation += 1
        fade?.cancel()
        fade = nil
        guard running else { return }
        running = false
        node.stop()
        if engine !== shared.engine { engine.stop() }
    }

    private func ramp(to target: Float, then done: @escaping @MainActor () -> Void) {
        fade?.cancel()
        let start = node.volume
        let step = Self.fadeTime / Self.fadeSteps
        fade = Task { [weak self] in
            for index in 1...Self.fadeSteps {
                try? await Task.sleep(for: step)
                guard !Task.isCancelled, let self else { return }
                self.node.volume = start + (target - start) * Float(index) / Float(Self.fadeSteps)
            }
            guard !Task.isCancelled else { return }
            done()
        }
    }

    private func buffer(_ pcm: Data) -> AVAudioPCMBuffer? {
        var bytes = [UInt8]()
        bytes.reserveCapacity(pcm.count + 1)
        if let leftover { bytes.append(leftover) }
        bytes.append(contentsOf: pcm)
        leftover = bytes.count % 2 == 1 ? bytes.removeLast() : nil
        let frames = bytes.count / 2
        guard frames > 0, let format, let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(frames)),
              let channel = buffer.floatChannelData?[0] else { return nil }
        for frame in 0..<frames {
            let sample = Int16(bitPattern: UInt16(bytes[2 * frame]) | UInt16(bytes[2 * frame + 1]) << 8)
            channel[frame] = Float(sample) / Float(Int16.max)
        }
        buffer.frameLength = AVAudioFrameCount(frames)
        return buffer
    }
}

@MainActor
enum VoiceSounds {
    private static var cache: [VoiceSound: NSSound] = [:]

    static func file(_ sound: VoiceSound) -> String {
        switch sound {
        case .sent: "voice-sent"
        case .replyReady: "voice-ready"
        case .asleep: "voice-asleep"
        case .error: "voice-error"
        }
    }

    static func play(_ sound: VoiceSound) {
        if cache[sound] == nil, let url = Bundle.main.url(forResource: file(sound), withExtension: "wav") {
            cache[sound] = NSSound(contentsOf: url, byReference: true)
        }
        guard let ready = cache[sound] else { return }
        ready.stop()
        ready.play()
    }
}
