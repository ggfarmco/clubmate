import AVFoundation
import AppKit
import Foundation

import ClubmateKit
import ClubmateShared

@MainActor
final class VoicePlayer: PCMPlaying, VoiceAudioSink {
    let playback = PCMPlayback()
    private let own = AVAudioEngine()
    private let shared: VoiceEngine
    private var engine: AVAudioEngine

    init(shared: VoiceEngine) {
        self.shared = shared
        engine = own
    }

    func start(rate: Int) {
        stop()
        guard let format = playback.prepare(rate: rate) else { return }
        let node = playback.node
        let target = shared.echoCancelled ? shared.engine : own
        if node.engine !== target {
            node.engine?.detach(node)
            target.attach(node)
            playback.format = nil
        }
        engine = target
        if playback.format != format {
            if playback.format != nil { engine.disconnectNodeOutput(node) }
            engine.connect(node, to: engine.mainMixerNode, format: format)
            playback.format = format
        }
        do {
            if !engine.isRunning { try engine.start() }
            playback.begin()
        } catch {
            playback.fail()
        }
    }

    func stop() {
        if playback.halt(), engine !== shared.engine { engine.stop() }
    }
}

@MainActor
enum VoiceSounds {
    private static var cache: [VoiceSound: NSSound] = [:]

    static func play(_ sound: VoiceSound) {
        if cache[sound] == nil, let url = Bundle.main.url(forResource: sound.file, withExtension: "wav") {
            cache[sound] = NSSound(contentsOf: url, byReference: true)
        }
        guard let ready = cache[sound] else { return }
        ready.stop()
        ready.play()
    }
}
