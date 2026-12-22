import AVFoundation
import Foundation

@MainActor
public final class PCMPlayback {
    private static let fadeTime = Duration.milliseconds(40)
    private static let fadeSteps = 8

    public let node = AVAudioPlayerNode()
    public var format: AVAudioFormat?
    private var generation = 0
    private var leftover: UInt8?
    private var running = false
    private var lastPosition = 0
    private var fade: Task<Void, Never>?

    public init() {}

    public var positionMs: Int {
        if running, let now = node.lastRenderTime, let time = node.playerTime(forNodeTime: now), time.sampleRate > 0 {
            lastPosition = max(0, Int(Double(time.sampleTime) / time.sampleRate * 1000))
        }
        return lastPosition
    }

    public func prepare(rate: Int) -> AVAudioFormat? {
        leftover = nil
        lastPosition = 0
        node.volume = 1
        return AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: Double(rate), channels: 1, interleaved: false)
    }

    public func begin() {
        node.play()
        running = true
    }

    public func fail() {
        running = false
    }

    public func play(_ pcm: Data) {
        guard running, let buffer = buffer(pcm) else { return }
        node.scheduleBuffer(buffer)
    }

    public func finish(onEnd: @escaping @MainActor () -> Void) {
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

    public func hold() {
        guard running else { return }
        _ = positionMs
        ramp(to: 0) { [weak self] in self?.node.pause() }
    }

    public func resume() {
        guard running else { return }
        node.volume = 0
        node.play()
        ramp(to: 1) {}
    }

    @discardableResult
    public func halt() -> Bool {
        generation += 1
        fade?.cancel()
        fade = nil
        guard running else { return false }
        running = false
        node.stop()
        return true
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
public protocol PCMPlaying: AnyObject {
    var playback: PCMPlayback { get }
}

public extension PCMPlaying {
    var positionMs: Int { playback.positionMs }

    func play(_ pcm: Data) {
        playback.play(pcm)
    }

    func finish(onEnd: @escaping @MainActor () -> Void) {
        playback.finish(onEnd: onEnd)
    }

    func hold() {
        playback.hold()
    }

    func resume() {
        playback.resume()
    }
}
