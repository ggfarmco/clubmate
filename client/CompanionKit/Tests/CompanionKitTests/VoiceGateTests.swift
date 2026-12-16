import CryptoKit
import Foundation
import XCTest

@testable import CompanionKit

final class VoiceGateTests: XCTestCase {
    func testBundledModelIsThePinnedOne() throws {
        let folder = try XCTUnwrap(SileroVAD.bundled)
        func hash(_ file: String) throws -> String {
            SHA256.hash(data: try Data(contentsOf: folder.appending(path: file))).map { String(format: "%02x", $0) }.joined()
        }
        XCTAssertEqual(try hash("weights/weight.bin"), "853cf34740d3f5061f977ebe2976f7c921b064261c9c4753b3a1196f2dba42b4")
        XCTAssertEqual(try hash("model.mil"), "79eea23c368f3e7edf85af798a953f5b0910e4b08ff48e55fff8545dd05fd047")
    }

    func testSileroKeepsSilenceOutAndPassesSpeechWithPreRoll() throws {
        let speech = try XCTUnwrap(Bundle.module.url(forResource: "voice-speech-16k", withExtension: "pcm", subdirectory: "Fixtures")).contents
        let model = try XCTUnwrap(SileroVAD())
        let gate = VoiceGate(model: model)
        let lead = Data(count: 32_000)
        let tail = Data(count: 32_000)
        var sent = Data()
        var silence = 0
        var onsets = 0
        for chunk in (lead + speech + tail).chunks(VoiceGate.frameBytes) {
            for output in gate.feed(chunk) {
                switch output {
                case .speech(let data): sent.append(data)
                case .silence(let ms): silence += ms
                case .onset: onsets += 1
                case .speechEnded: break
                }
            }
        }
        let preRoll = VoiceGate.preRollFrames * VoiceGate.frameBytes
        XCTAssertGreaterThanOrEqual(onsets, 1)
        XCTAssertGreaterThan(sent.count, speech.count / 2)
        XCTAssertLessThan(sent.count, speech.count + preRoll + 16_000)
        XCTAssertGreaterThan(silence, 500)
    }

    func testSpeechStartsWithTheLastElevenFramesAndSilenceComesInSteps() {
        let model = ScriptedActivity()
        let gate = VoiceGate(model: model)
        let frame = Data(count: VoiceGate.frameBytes)
        var outputs: [VoiceGateOutput] = []
        model.scores = Array(repeating: 0, count: 64) + [0.9, 0.9] + Array(repeating: 0, count: 10)
        for _ in 0..<76 {
            outputs += gate.feed(frame)
        }
        let silences = outputs.compactMap { output -> Int? in
            if case .silence(let ms) = output { ms } else { nil }
        }
        let speech = outputs.compactMap { output -> Int? in
            if case .speech(let data) = output { data.count } else { nil }
        }
        XCTAssertEqual(silences, [2016, 320])
        XCTAssertEqual(speech, [12 * VoiceGate.frameBytes, VoiceGate.frameBytes])
        XCTAssertEqual(outputs.filter { $0 == .speechEnded }.count, 1)
    }
}

private final class ScriptedActivity: VoiceActivity {
    var scores: [Float] = []

    func probability(_ frame: Data) -> Float {
        scores.isEmpty ? 0 : scores.removeFirst()
    }

    func reset() {}
}

private extension Data {
    func chunks(_ size: Int) -> [Data] {
        stride(from: 0, to: count, by: size).map { Data(self[$0..<Swift.min($0 + size, count)]) }
    }
}

private extension URL {
    var contents: Data {
        (try? Data(contentsOf: self)) ?? Data()
    }
}
