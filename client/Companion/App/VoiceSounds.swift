import AVFoundation

import CompanionKit

@MainActor
final class VoiceSounds {
    private var players: [VoiceSound: AVAudioPlayer] = [:]

    func play(_ sound: VoiceSound) {
        if players[sound] == nil, let url = Bundle.main.url(forResource: sound.file, withExtension: "wav") {
            players[sound] = try? AVAudioPlayer(contentsOf: url)
            players[sound]?.prepareToPlay()
        }
        guard let player = players[sound] else { return }
        player.currentTime = 0
        player.play()
    }
}
