import AVFoundation
import AppKit
import Foundation

import ClubmateKit

@MainActor
final class VoicePlayer: VoiceAudioSink {
    private let engine = AVAudioEngine()
    private let node = AVAudioPlayerNode()
    private var format: AVAudioFormat?
    private var generation = 0
    private var leftover: UInt8?
    private var running = false

    func start(rate: Int) {
        stop()
        leftover = nil
        guard let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: Double(rate), channels: 1, interleaved: false) else { return }
        if self.format != format {
            if self.format != nil { engine.disconnectNodeOutput(node) } else { engine.attach(node) }
            engine.connect(node, to: engine.mainMixerNode, format: format)
            self.format = format
        }
        do {
            try engine.start()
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

    func stop() {
        generation += 1
        guard running else { return }
        running = false
        node.stop()
        engine.stop()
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

enum VoiceSounds {
    static func play(_ sound: VoiceSound) {
        let name = switch sound {
        case .sent: "Tink"
        case .replyReady: "Glass"
        case .asleep: "Bottle"
        }
        NSSound(named: NSSound.Name(name))?.play()
    }
}
