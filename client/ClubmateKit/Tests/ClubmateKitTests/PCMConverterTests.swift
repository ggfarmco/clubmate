import AVFoundation
import XCTest

import ClubmateKit

final class PCMConverterTests: XCTestCase {
    func testTheVoiceOfANineChannelEchoCancelledMicrophoneIsNotSilent() throws {
        let layout = try XCTUnwrap(AVAudioChannelLayout(layoutTag: kAudioChannelLayoutTag_DiscreteInOrder | 9))
        let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: 48_000, interleaved: false, channelLayout: layout)
        let converter = try XCTUnwrap(PCMConverter(from: format, chunk: 640))
        let buffer = try XCTUnwrap(AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 4_800))
        buffer.frameLength = 4_800
        let channels = try XCTUnwrap(buffer.floatChannelData)
        for channel in 0..<9 {
            for frame in 0..<4_800 {
                channels[channel][frame] = channel == 0 ? 0.3 * sin(Float(frame) * 2 * .pi * 440 / 48_000) : 0
            }
        }

        let pcm = converter.convert(buffer).reduce(Data(), +)

        let peak = pcm.withUnsafeBytes { $0.bindMemory(to: Int16.self).map { abs(Int($0)) }.max() ?? 0 }
        XCTAssertEqual(Double(peak) / 32_768, 0.3, accuracy: 0.02)
    }

    func testOnlyACaptureRightAfterEchoCancellationIsReopenedWhenItIsSilent() {
        XCTAssertNil(VoiceSilentStart.limit(sinceEcho: nil, builtIn: true))
        XCTAssertNil(VoiceSilentStart.limit(sinceEcho: .seconds(10), builtIn: false))
        XCTAssertEqual(VoiceSilentStart.limit(sinceEcho: .milliseconds(100), builtIn: true), .milliseconds(300))
        XCTAssertEqual(VoiceSilentStart.limit(sinceEcho: .milliseconds(100), builtIn: false), .seconds(3))
    }

    func testADeviceChangeNeverMovesAChosenMicrophone() {
        XCTAssertEqual(VoiceDeviceChange.action(chosen: true, connected: true, recording: true, heard: false, restarts: 3), .keep)
        XCTAssertEqual(VoiceDeviceChange.action(chosen: true, connected: true, recording: false, heard: true, restarts: 3), .reopen)
        XCTAssertEqual(VoiceDeviceChange.action(chosen: true, connected: false, recording: false, heard: true, restarts: 3), .end)
        XCTAssertEqual(VoiceDeviceChange.action(chosen: true, connected: true, recording: false, heard: true, restarts: 0), .end)
        XCTAssertEqual(VoiceDeviceChange.action(chosen: false, connected: false, recording: false, heard: false, restarts: 3), .reopen)
        XCTAssertEqual(VoiceDeviceChange.action(chosen: false, connected: false, recording: false, heard: true, restarts: 3), .end)
    }
}
