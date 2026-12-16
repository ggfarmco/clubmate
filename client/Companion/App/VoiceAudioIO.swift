import AVFoundation
import Foundation

@MainActor
final class VoiceAudioIO {
    let engine = AVAudioEngine()
    private var configured = false

    func activate() throws {
        let session = AVAudioSession.sharedInstance()
        try session.setCategory(.playAndRecord, mode: .voiceChat, options: [.allowBluetoothHFP, .allowBluetoothA2DP, .defaultToSpeaker])
        try session.setActive(true)
        guard !configured else { return }
        try engine.inputNode.setVoiceProcessingEnabled(true)
        configured = true
    }

    func run() throws {
        try activate()
        guard !engine.isRunning else { return }
        engine.prepare()
        try engine.start()
    }

    func shutdown() {
        engine.stop()
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }
}
