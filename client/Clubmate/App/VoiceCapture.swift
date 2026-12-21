import AVFoundation
import Foundation

import ClubmateKit

let captureLog = AppLogger("voice-capture")

@MainActor
final class VoiceEngine {
    let engine = AVAudioEngine()
    var echoCancelled = false
    static var echoStopped: ContinuousClock.Instant?
}

@MainActor
final class VoiceCapture: VoiceAudioSource {
    enum Failure: LocalizedError {
        case noInput
        case unopenable
        case unreadable(String)

        var errorDescription: String? {
            switch self {
            case .noInput: "No microphone found"
            case .unopenable: "The chosen microphone can't be opened"
            case .unreadable(let path): "Can't read \(path)"
            }
        }
    }

    static let chunkBytes = 10_240
    static let chunkInterval = Duration.milliseconds(320)
    static let silenceLimit = Duration.seconds(10)
    static let silentReopens = 5

    private var engine: AVAudioEngine?
    private var converter: PCMConverter?
    private var streamer: Task<Void, Never>?
    private var onChunk: (@MainActor (Data) -> Void)?
    private var configChange: NSObjectProtocol?
    private var session: MicrophoneSession?
    private var restarts = VoiceRestarts()
    private var heard = false
    private var settle: Task<Void, Never>?
    private var watchdog: Task<Void, Never>?
    private var silence: Task<Void, Never>?
    private var microphone = ""
    private var wantsEcho = false
    private var echoFailed = false
    private let shared: VoiceEngine

    init(shared: VoiceEngine) {
        self.shared = shared
    }

    var echoActive: Bool { shared.echoCancelled }

    var echoReady: Bool { file == nil && !echoFailed && VoiceRoute.echoCancellable(microphone: microphone) }

    func allowEchoCancellation(_ on: Bool) {
        wantsEcho = on
    }

    private var file: String? {
        ProcessInfo.processInfo.environment["CLUBMATE_VOICE_FILE"].flatMap { $0.isEmpty ? nil : $0 }
    }

    private let failsOnPurpose = TestMode.current && ProcessInfo.processInfo.environment["CLUBMATE_VOICE_FAIL"] == "start"

    var permissionPrompts: Bool {
        file == nil && !failsOnPurpose && AVCaptureDevice.authorizationStatus(for: .audio) == .notDetermined
    }

    func permission() async -> Bool {
        if file != nil || failsOnPurpose { return true }
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized: return true
        case .notDetermined: return await AVCaptureDevice.requestAccess(for: .audio)
        default: return false
        }
    }

    func select(_ microphone: String) {
        self.microphone = microphone
    }

    func start(onChunk: @escaping @MainActor (Data) -> Void, onEnd: @escaping @MainActor (VoiceCaptureEnd) -> Void) throws {
        AppRun.log.voice(true)
        do {
            try begin(onChunk: onChunk, onEnd: onEnd)
        } catch {
            AppRun.log.voice(false)
            throw error
        }
    }

    private func begin(onChunk: @escaping @MainActor (Data) -> Void, onEnd: @escaping @MainActor (VoiceCaptureEnd) -> Void) throws {
        self.onChunk = onChunk
        if let file {
            guard let data = FileManager.default.contents(atPath: file) else { throw Failure.unreadable(file) }
            streamer = Task {
                var offset = 0
                while offset < data.count, !Task.isCancelled {
                    let end = min(offset + Self.chunkBytes, data.count)
                    onChunk(Data(data[offset..<end]))
                    offset = end
                    try? await Task.sleep(for: Self.chunkInterval)
                }
                if !Task.isCancelled { onEnd(.finished) }
            }
            return
        }
        if wantsEcho, !failsOnPurpose, VoiceRoute.echoCancellable(microphone: microphone), let converter = startEchoCancelled(onChunk, onEnd) {
            engine = shared.engine
            self.converter = converter
            return
        }
        let chosen = failsOnPurpose ? nil : AVCaptureDevice(uniqueID: microphone).flatMap { $0.isConnected ? $0 : nil }
        let device = failsOnPurpose ? nil : chosen ?? AVCaptureDevice.default(for: .audio)
        if !failsOnPurpose {
            if chosen == nil, VoiceRoute.input(uid: microphone) != nil { throw Failure.unopenable }
            guard device != nil else { throw Failure.noInput }
        }
        restarts = VoiceRestarts()
        heard = false
        open(device, chosen: chosen != nil, why: "open", reopens: Self.silentReopens, onChunk, onEnd)
    }

    private func open(_ device: AVCaptureDevice?, chosen: Bool, why: String, reopens: Int, _ onChunk: @escaping @MainActor (Data) -> Void, _ onEnd: @escaping @MainActor (VoiceCaptureEnd) -> Void) {
        let transport = device.map { UInt32(bitPattern: $0.transportType) }
        captureLog.step("capture \(why): \(chosen ? "chosen" : "system default") microphone, \(transport.map(VoiceRoute.name) ?? "none"); output \(VoiceRoute.transport(VoiceRoute.defaultOutput()))")
        let session = MicrophoneSession(device: device, chunk: Self.chunkBytes, onChunk: onChunk) { [weak self] session, _ in
            guard let self, self.session === session else { return }
            settle?.cancel()
            settle = Task { [weak self] in
                try? await Task.sleep(for: VoiceRestarts.settle)
                guard !Task.isCancelled, let self, self.session === session else { return }
                heard = heard || session.lastAudio != nil
                switch restarts.next(chosen: chosen, connected: session.connected, heard: heard) {
                case .gone: onEnd(.gone)
                case .lost: onEnd(.lost)
                case .reopen: await reopen(session, device, chosen: chosen, why: "restart", reopens: reopens, onChunk, onEnd)
                }
            }
        }
        self.session = session
        silence?.cancel()
        silence = Task { [weak self] in
            while true {
                let limit = (session.lastAudio ?? session.opened) + Self.silenceLimit
                if limit <= .now { break }
                try? await Task.sleep(until: limit, clock: .suspending)
                guard !Task.isCancelled else { return }
            }
            guard let self, self.session === session else { return }
            captureLog.error("capture: no sound for \(Self.silenceLimit)")
            onEnd(.lost)
        }
        session.start()
        watchdog?.cancel()
        watchdog = nil
        guard let limit = VoiceSilentStart.limit(sinceEcho: VoiceEngine.echoStopped.map { .now - $0 }, builtIn: transport == kAudioDeviceTransportTypeBuiltIn) else { return }
        watchdog = Task { [weak self] in
            try? await Task.sleep(for: limit)
            guard !Task.isCancelled, let self, self.session === session, session.lastAudio == nil else { return }
            guard reopens > 0 else { return onEnd(.lost) }
            await reopen(session, device, chosen: chosen, why: "open again", reopens: reopens - 1, onChunk, onEnd)
        }
    }

    private func reopen(_ old: MicrophoneSession, _ device: AVCaptureDevice?, chosen: Bool, why: String, reopens: Int, _ onChunk: @escaping @MainActor (Data) -> Void, _ onEnd: @escaping @MainActor (VoiceCaptureEnd) -> Void) async {
        await old.stop()
        guard !Task.isCancelled, session === old else { return }
        open(device, chosen: chosen, why: why, reopens: reopens, onChunk, onEnd)
    }

    private func startEchoCancelled(_ onChunk: @escaping @MainActor (Data) -> Void, _ onEnd: @escaping @MainActor (VoiceCaptureEnd) -> Void) -> PCMConverter? {
        let engine = shared.engine
        let input = engine.inputNode
        do {
            captureLog.step("echo: turn voice processing on; output \(VoiceRoute.transport(VoiceRoute.defaultOutput()))")
            try input.setVoiceProcessingEnabled(true)
            input.voiceProcessingOtherAudioDuckingConfiguration = AVAudioVoiceProcessingOtherAudioDuckingConfiguration(enableAdvancedDucking: false, duckingLevel: .min)
            let format = input.outputFormat(forBus: 0)
            guard format.sampleRate > 0, format.channelCount > 0, let converter = PCMConverter(from: format, chunk: Self.chunkBytes) else { throw Failure.noInput }
            captureLog.step("echo: install the tap, \(Int(format.sampleRate)) Hz, \(format.channelCount) channels")
            input.installTap(onBus: 0, bufferSize: 4096, format: format, block: Self.tap(converter, onChunk))
            _ = engine.mainMixerNode
            captureLog.step("echo: start the engine")
            engine.prepare()
            try engine.start()
            shared.echoCancelled = true
            echoFailed = false
            configChange = NotificationCenter.default.addObserver(forName: .AVAudioEngineConfigurationChange, object: engine, queue: .main) { _ in
                MainActor.assumeIsolated { onEnd(.finished) }
            }
            return converter
        } catch {
            captureLog.step("echo: failed, \((error as NSError).domain) \((error as NSError).code); undo")
            input.removeTap(onBus: 0)
            engine.stop()
            try? input.setVoiceProcessingEnabled(false)
            shared.echoCancelled = false
            VoiceEngine.echoStopped = .now
            echoFailed = true
            return nil
        }
    }

    func stop() async {
        AppRun.log.voice(false)
        for task in [streamer, settle, watchdog, silence] { task?.cancel() }
        streamer = nil
        settle = nil
        watchdog = nil
        silence = nil
        if let configChange { NotificationCenter.default.removeObserver(configChange) }
        configChange = nil
        if let session {
            self.session = nil
            await session.stop()
            return
        }
        guard let engine else {
            onChunk = nil
            return
        }
        captureLog.step("echo: remove the tap and stop the engine")
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        if shared.echoCancelled {
            try? engine.inputNode.setVoiceProcessingEnabled(false)
            shared.echoCancelled = false
            VoiceEngine.echoStopped = .now
        }
        self.engine = nil
        await withCheckedContinuation { done in DispatchQueue.main.async { done.resume() } }
        if let rest = converter?.flush(), !rest.isEmpty { onChunk?(rest) }
        converter = nil
        onChunk = nil
    }

    private nonisolated static func tap(_ converter: PCMConverter, _ onChunk: @escaping @MainActor (Data) -> Void) -> AVAudioNodeTapBlock {
        { buffer, _ in
            for chunk in converter.convert(buffer) {
                DispatchQueue.main.async { MainActor.assumeIsolated { onChunk(chunk) } }
            }
        }
    }
}
