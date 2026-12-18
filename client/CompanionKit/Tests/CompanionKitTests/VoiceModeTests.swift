import Foundation
import Synchronization
import XCTest

@testable import CompanionKit

@MainActor
final class VoiceModeTests: XCTestCase {
    func testSpeechIsPulledPlayedAndReportedWhenItEnds() async throws {
        let mac = ModeMac()
        mac.conversation = mac.json(phase: "speaking", speech: "vs_1")
        let mode = mac.mode()
        await mode.start(computer: "mac1", workspace: "w", session: "agt_1")
        let set = try XCTUnwrap(mac.calls.first { $0.id == "voice.conversation-set" })
        XCTAssertEqual(set.args?["device"], .string("dev1"))
        XCTAssertEqual(set.args?["on"], .bool(true))
        try await waitUntil { mac.sink.played == 1 }
        XCTAssertEqual(mac.sink.rates, [24_000])
        mac.sink.endPlayback()
        try await waitUntil { mac.ids.contains("voice.spoken") }
        let spoken = try XCTUnwrap(mac.calls.first { $0.id == "voice.spoken" })
        XCTAssertEqual(spoken.args?["speech"], .string("vs_1"))
        XCTAssertEqual(spoken.args?["positionMs"], .number(1234))
        XCTAssertNil(spoken.args?["held"])
    }

    func testTheLogKeepsBothSidesAndSoundsRingOnTheirEdges() async throws {
        let mac = ModeMac()
        let mode = try await mac.listening()
        mac.conversation = #"{"workspace":"w","phase":"waiting","owner":"phone","ownerDevice":"dev1","mic":true,"barge":true,"sent":1,"chime":1,"rev":2,"speech":{"id":"vs_9","text":"Done."}}"#
        await mode.refresh()
        XCTAssertEqual(mode.log.map(\.text), ["Done."])
        XCTAssertEqual(mode.log.map(\.side), [.agent])
        XCTAssertEqual(mac.sounds, [.sent, .replyReady])
    }

    func testASentPhraseComesFromTheStateEvenWithNoPartial() async throws {
        let mac = ModeMac()
        let mode = try await mac.listening()
        mac.conversation = #"{"workspace":"w","phase":"waiting","owner":"phone","ownerDevice":"dev1","mic":true,"working":true,"sent":1,"said":"Fix it.","rev":2}"#
        await mode.refresh()
        XCTAssertEqual(mode.log.map(\.text), ["Fix it."])
        XCTAssertEqual(mode.log.map(\.side), [.user])
    }

    func testOnlySpeechGoesUpWithSequenceNumbersAndSilenceCounts() async throws {
        let mac = ModeMac()
        let mode = try await mac.listening()
        for _ in 0..<30 { mac.capture.emit(Data(count: 1024)) }
        for _ in 0..<12 { mac.capture.emit(Data(repeating: 1, count: 1024)) }
        for _ in 0..<12 { mac.capture.emit(Data(count: 1024)) }
        try await waitUntil { mac.audio.contains { $0.args?["silenceMs"] != nil } }
        let start = try XCTUnwrap(mac.calls.first { $0.id == "voice.start" })
        XCTAssertEqual(start.args?["gate"], .string("client"))
        XCTAssertEqual(start.args?["mode"], .string("conversation"))
        let speech = mac.audio.filter { $0.args?["speech"] == .bool(true) }
        let bytes = speech.compactMap { $0.args?["pcm"]?.stringValue.flatMap { Data(base64Encoded: $0)?.count } }.reduce(0, +)
        XCTAssertEqual(bytes, (VoiceGate.preRollFrames + 12) * 1024)
        XCTAssertEqual(mac.audio.compactMap { $0.args?["seq"]?.numberValue }, (1...mac.audio.count).map(Double.init))
        XCTAssertEqual(mac.audio.last?.args?["speech"], .bool(false))
        XCTAssertGreaterThanOrEqual(mac.audio.last?.args?["silenceMs"]?.numberValue ?? 0, 320)
        XCTAssertEqual(mode.status, .on)
    }

    func testAFailedAudioCallIsRepeatedWithTheSameSequenceNumber() async throws {
        let mac = ModeMac()
        let mode = try await mac.listening()
        defer { withExtendedLifetime(mode) {} }
        mac.failOnce = "voice.audio"
        for _ in 0..<2 { mac.capture.emit(Data(repeating: 1, count: 1024)) }
        mac.capture.emit(Data(count: 1024))
        try await waitUntil { mac.audio.count >= 2 }
        XCTAssertEqual(mac.audio[0].args?["seq"], mac.audio[1].args?["seq"])
        XCTAssertEqual(mac.audio[0].args?["pcm"], mac.audio[1].args?["pcm"])
    }

    func testSpeechOnsetWhileTheAgentSpeaksPausesAtOnceAndReportsHeld() async throws {
        let mac = ModeMac()
        let mode = try await mac.speaking()
        defer { withExtendedLifetime(mode) {} }
        mac.capture.emit(Data(repeating: 1, count: 1024))
        XCTAssertEqual(mac.sink.log.filter { $0 == "hold" }.count, 1)
        try await waitUntil { mac.ids.contains("voice.spoken") }
        let held = try XCTUnwrap(mac.calls.first { $0.id == "voice.spoken" })
        XCTAssertEqual(held.args?["held"], .bool(true))
        XCTAssertEqual(held.args?["positionMs"], .number(1234))
    }

    func testPlaybackResumesOnlyAfterThePluginHeldAndLetGo() async throws {
        let mac = ModeMac()
        let mode = try await mac.speaking()
        mac.capture.emit(Data(repeating: 1, count: 1024))
        mac.conversation = mac.json(phase: "speaking", speech: "vs_1", hold: false)
        await mode.refresh()
        XCTAssertFalse(mac.sink.log.contains("resume"))
        mac.conversation = mac.json(phase: "speaking", speech: "vs_1", hold: true)
        await mode.refresh()
        mac.conversation = mac.json(phase: "speaking", speech: "vs_1", hold: false)
        await mode.refresh()
        XCTAssertEqual(mac.sink.log.filter { $0 == "resume" }.count, 1)
    }

    func testStemPressMutesTheMicrophoneOnTheMacAndSendsNothing() async throws {
        let mac = ModeMac()
        let mode = try await mac.listening()
        mac.capture.fire(.inputMuted(true))
        try await waitUntil { mac.ids.contains("voice.conversation-mic") }
        XCTAssertEqual(mac.calls.first { $0.id == "voice.conversation-mic" }?.args?["muted"], .bool(true))
        XCTAssertTrue(mode.muted)
        let before = mac.audio.count
        for _ in 0..<12 { mac.capture.emit(Data(repeating: 1, count: 1024)) }
        mac.capture.emit(Data(count: 1024))
        XCTAssertEqual(mac.audio.count, before)
    }

    func testQuietToggleCallsTheMacAndFollowsTheReturnedState() async throws {
        let mac = ModeMac()
        let mode = try await mac.listening()
        XCTAssertTrue(mode.quietAvailable)
        XCTAssertFalse(mode.quiet)
        mac.quietReply = mac.json(phase: "listening", quiet: true)
        mode.setQuiet(true)
        try await waitUntil { mode.quiet }
        XCTAssertEqual(mac.calls.first { $0.id == "voice.conversation-quiet" }?.args?["quiet"], .bool(true))
    }

    func testAMacWithoutTheQuietCommandShowsNoToggleAndSendsNothing() async throws {
        let mac = ModeMac()
        mac.quietSupported = false
        let mode = try await mac.listening()
        XCTAssertFalse(mode.quietAvailable)
        mode.setQuiet(true)
        try await Task.sleep(for: .milliseconds(20))
        XCTAssertFalse(mac.ids.contains("voice.conversation-quiet"))
    }

    func testAPhoneCallStopsThePlaybackAndReportsTheMicrophoneBusy() async throws {
        let mac = ModeMac()
        let mode = try await mac.speaking()
        defer { withExtendedLifetime(mode) {} }
        mac.capture.fire(.interrupted)
        try await waitUntil { mac.ids.contains("voice.conversation-mic") }
        XCTAssertEqual(mac.calls.first { $0.id == "voice.conversation-mic" }?.args?["busy"], .bool(true))
        XCTAssertTrue(mac.sink.log.contains("stop"))
        XCTAssertTrue(mac.audio.isEmpty)
    }

    func testALinkLostForThirtySecondsEndsClearWithANoticeAndNoOpenMicrophone() async throws {
        let mac = ModeMac()
        let mode = try await mac.listening()
        mode.link(online: false)
        try await waitUntil { mac.clock.waiting }
        mac.clock.fire()
        try await waitUntil { mode.status == .linkLost }
        XCTAssertEqual(mac.notices, [.linkLost])
        XCTAssertTrue(mac.capture.stopped)
        let before = mac.audio.count
        mac.capture.emit(Data(repeating: 1, count: 1024))
        mac.capture.emit(Data(count: 1024))
        XCTAssertEqual(mac.audio.count, before)
    }

    func testALinkBackInTimeKeepsTheModeRunning() async throws {
        let mac = ModeMac()
        let mode = try await mac.listening()
        mode.link(online: false)
        try await waitUntil { mac.clock.waiting }
        mode.link(online: true)
        mac.clock.fire()
        try await Task.sleep(for: .milliseconds(30))
        XCTAssertEqual(mode.status, .on)
        XCTAssertTrue(mac.notices.isEmpty)
    }

    func testStoppingTellsTheMacBeforeTheStateIsCleared() async throws {
        let mac = ModeMac()
        let mode = try await mac.listening()
        await mode.stop()
        let off = try XCTUnwrap(mac.calls.last { $0.id == "voice.conversation-set" })
        XCTAssertEqual(off.args?["on"], .bool(false))
        XCTAssertEqual(off.workspace, "w")
        XCTAssertEqual(mode.status, .off)
    }

    func testAFinishedSpeechIsNotPlayedAgainByALateState() async throws {
        let mac = ModeMac()
        let mode = try await mac.speaking()
        mac.sink.endPlayback()
        try await waitUntil { mac.ids.contains("voice.spoken") }
        await mode.refresh()
        try await Task.sleep(for: .milliseconds(30))
        XCTAssertEqual(mac.sink.rates.count, 1)
    }

    func testTheMacTakingTheModeBackStopsCaptureAndPlayback() async throws {
        let mac = ModeMac()
        let mode = try await mac.speaking()
        mac.conversation = mac.json(phase: "listening", owner: "mac")
        await mode.refresh()
        try await waitUntil { mode.status == .off }
        XCTAssertTrue(mac.capture.stopped)
        XCTAssertTrue(mac.sink.log.contains("stop"))
    }
}

@MainActor
private final class ModeMac: CommandRunner {
    let capture = FakeModeCapture()
    let sink = FakeModeSink()
    let clock = ManualClock()
    var calls: [(id: String, workspace: String?, args: JSONValue?)] = []
    var conversation = ""
    var failOnce: String?
    var quietSupported = true
    var quietReply = ""
    var notices: [VoiceModeNotice] = []

    var sounds: [VoiceModeSound] = []
    var ids: [String] { calls.map(\.id) }
    var audio: [(id: String, workspace: String?, args: JSONValue?)] { calls.filter { $0.id == "voice.audio" } }

    init() {
        conversation = json(phase: "listening")
    }

    func supports(_ command: String) -> Bool {
        quietSupported || command != "voice.conversation-quiet"
    }

    func json(phase: String, speech: String? = nil, hold: Bool = false, owner: String = "phone", quiet: Bool = false) -> String {
        let speechPart = speech.map { #","speech":{"id":"\#($0)","text":"hi"}"# } ?? ""
        return #"{"workspace":"w","phase":"\#(phase)","owner":"\#(owner)","ownerDevice":"dev1","mic":true,"hold":\#(hold),"barge":true,"quiet":\#(quiet),"rev":1\#(speechPart)}"#
    }

    func mode() -> VoiceMode {
        VoiceMode(
            runner: { [weak self] _ in self },
            capture: capture,
            sink: sink,
            device: "dev1",
            gate: { VoiceGate(model: PresenceActivity()) },
            encoder: { nil },
            sleep: { [clock] in try await clock.sleep($0) },
            uptime: { 0 },
            notify: { [weak self] in self?.notices.append($0) },
            sound: { [weak self] in self?.sounds.append($0) }
        )
    }

    func listening() async throws -> VoiceMode {
        let mode = mode()
        await mode.start(computer: "mac1", workspace: "w", session: "agt_1")
        try await waitUntil { self.capture.started && self.calls.filter { $0.id == "voice.start" }.count == 1 }
        try await Task.sleep(for: .milliseconds(20))
        return mode
    }

    func speaking() async throws -> VoiceMode {
        conversation = json(phase: "speaking", speech: "vs_1")
        let mode = mode()
        await mode.start(computer: "mac1", workspace: "w", session: "agt_1")
        try await waitUntil { self.sink.played == 1 }
        return mode
    }

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        calls.append((id, workspace, args))
        if failOnce == id {
            failOnce = nil
            throw RemoteError.unreachable("The network connection was lost.")
        }
        switch id {
        case "voice.conversation":
            return try JSONDecoder().decode(JSONValue.self, from: Data(conversation.utf8))
        case "voice.conversation-quiet":
            return try JSONDecoder().decode(JSONValue.self, from: Data(quietReply.utf8))
        case "voice.start":
            return .object(["utterance": .string("vu_1")])
        case "voice.audio":
            return .object(["partial": .string("")])
        case "voice.speech":
            return .object(["pcm": .string(Data(count: 480).base64EncodedString()), "next": .number(480), "done": .bool(true)])
        default:
            return .null
        }
    }
}

@MainActor
private final class FakeModeCapture: VoiceModeCapture {
    var started = false
    var stopped = false
    private var onChunk: (@MainActor (Data) -> Void)?
    private var onEvent: (@MainActor (VoiceModeEvent) -> Void)?

    func permission() async -> VoicePermission { .granted }

    func startConversation(onChunk: @escaping @MainActor (Data) -> Void, onEvent: @escaping @MainActor (VoiceModeEvent) -> Void) throws {
        self.onChunk = onChunk
        self.onEvent = onEvent
        started = true
        stopped = false
    }

    func stopConversation() async {
        stopped = true
        started = false
    }

    func setInputMuted(_ muted: Bool) {}

    func headphones() -> Bool { false }

    func emit(_ pcm: Data) {
        onChunk?(pcm)
    }

    func fire(_ event: VoiceModeEvent) {
        onEvent?(event)
    }
}

@MainActor
private final class FakeModeSink: VoiceModeSink {
    var log: [String] = []
    var rates: [Int] = []
    var played = 0
    var positionMs: Int { 1234 }
    private var onEnd: (@MainActor () -> Void)?

    func start(rate: Int) { rates.append(rate) }
    func play(_ pcm: Data) { played += 1 }
    func finish(onEnd: @escaping @MainActor () -> Void) { self.onEnd = onEnd }
    func hold() { log.append("hold") }
    func resume() { log.append("resume") }
    func stop() { log.append("stop") }

    func endPlayback() {
        onEnd?()
    }
}

private final class PresenceActivity: VoiceActivity {
    func probability(_ frame: Data) -> Float { frame.contains { $0 != 0 } ? 0.9 : 0 }
    func reset() {}
}

final class ManualClock: Sendable {
    private let waiters = Mutex<[CheckedContinuation<Void, any Error>]>([])

    var waiting: Bool { waiters.withLock { !$0.isEmpty } }

    func sleep(_ duration: Duration) async throws {
        try await withCheckedThrowingContinuation { continuation in
            waiters.withLock { $0.append(continuation) }
        }
    }

    func fire() {
        let all = waiters.withLock { current in
            defer { current = [] }
            return current
        }
        for waiter in all { waiter.resume() }
    }
}
