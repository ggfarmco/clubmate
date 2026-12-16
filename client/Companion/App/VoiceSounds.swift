import AVFoundation

import CompanionKit

@MainActor
final class VoiceSounds {
    private var players: [VoiceModeSound: AVAudioPlayer] = [:]

    func play(_ sound: VoiceModeSound) {
        if players[sound] == nil, let url = Bundle.main.url(forResource: Self.file(sound), withExtension: "wav") {
            players[sound] = try? AVAudioPlayer(contentsOf: url)
            players[sound]?.prepareToPlay()
        }
        guard let player = players[sound] else { return }
        player.currentTime = 0
        player.play()
    }

    private static func file(_ sound: VoiceModeSound) -> String {
        switch sound {
        case .sent: "voice-sent"
        case .replyReady: "voice-ready"
        case .asleep: "voice-asleep"
        case .error: "voice-error"
        }
    }
}
