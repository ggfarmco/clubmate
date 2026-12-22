import AVFoundation
import Foundation

import ClubmateShared
import CompanionKit

@MainActor
final class VoicePlayer: PCMPlaying, VoiceModeSink {
    let playback = PCMPlayback()
    private let io: VoiceAudioIO

    init(io: VoiceAudioIO) {
        self.io = io
    }

    func start(rate: Int) {
        stop()
        guard let format = playback.prepare(rate: rate) else { return }
        let node = playback.node
        do {
            try io.run()
            if playback.format != format || node.engine == nil {
                if node.engine != nil { io.engine.disconnectNodeOutput(node) } else { io.engine.attach(node) }
                io.engine.connect(node, to: io.engine.mainMixerNode, format: format)
                playback.format = format
            }
            playback.begin()
        } catch {
            playback.fail()
        }
    }

    func stop() {
        _ = playback.positionMs
        playback.halt()
    }
}
