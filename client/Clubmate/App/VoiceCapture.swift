import AVFoundation
import Foundation
import os

import ClubmateKit

private let captureLog = AppLogger("voice-capture")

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
        case unreadable(String)

        var errorDescription: String? {
            switch self {
            case .noInput: "No microphone found"
            case .unreadable(let path): "Can't read \(path)"
            }
        }
    }

    static let chunkBytes = 10_240
    static let chunkInterval = Duration.milliseconds(320)
    static let deviceRestarts = 3
    static let silentReopens = 5

    private var engine: AVAudioEngine?
    private var converter: PCMConverter?
    private var streamer: Task<Void, Never>?
    private var onChunk: (@MainActor (Data) -> Void)?
    private var configChange: NSObjectProtocol?
    private var watchdog: Task<Void, Never>?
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

    var permissionPrompts: Bool {
        file == nil && AVCaptureDevice.authorizationStatus(for: .audio) == .notDetermined
    }

    func permission() async -> Bool {
        if file != nil { return true }
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized: return true
        case .notDetermined: return await AVCaptureDevice.requestAccess(for: .audio)
        default: return false
        }
    }

    func select(_ microphone: String) {
        self.microphone = microphone
    }

    func start(onChunk: @escaping @MainActor (Data) -> Void, onEnd: @escaping @MainActor () -> Void) throws {
        AppRun.log.voice(true)
        do {
            try begin(onChunk: onChunk, onEnd: onEnd)
        } catch {
            AppRun.log.voice(false)
            throw error
        }
    }

    private func begin(onChunk: @escaping @MainActor (Data) -> Void, onEnd: @escaping @MainActor () -> Void) throws {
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
                if !Task.isCancelled { onEnd() }
            }
            return
        }
        if wantsEcho, VoiceRoute.echoCancellable(microphone: microphone), let converter = startEchoCancelled(onChunk, onEnd) {
            engine = shared.engine
            self.converter = converter
            return
        }
        try open(onChunk, onEnd, reopens: Self.silentReopens)
    }

    private func open(_ onChunk: @escaping @MainActor (Data) -> Void, _ onEnd: @escaping @MainActor () -> Void, reopens: Int) throws {
        let wanted = VoiceRoute.input(uid: microphone)
        let standard = VoiceRoute.defaultInput()
        var picked = wanted == standard && wanted == VoiceRoute.builtInInput() ? nil : wanted
        var engine = AVAudioEngine()
        do {
            converter = try record(engine, from: picked, why: "open", onChunk)
        } catch {
            guard picked == nil, let device = wanted ?? standard else { throw error }
            picked = device
            engine = AVAudioEngine()
            converter = try record(engine, from: device, why: "open again", onChunk)
        }
        self.engine = engine
        var restarts = Self.deviceRestarts
        configChange = NotificationCenter.default.addObserver(forName: .AVAudioEngineConfigurationChange, object: engine, queue: .main) { [weak self, engine] _ in
            MainActor.assumeIsolated {
                guard let self, self.engine === engine else { return }
                let target = wanted == nil ? picked : VoiceRoute.input(uid: self.microphone)
                let onTarget = target != nil && engine.isRunning && Self.device(of: engine) == target
                switch VoiceDeviceChange.action(chosen: wanted != nil || picked != nil, connected: target != nil, recording: onTarget, heard: self.converter?.received == true, restarts: restarts) {
                case .keep: return
                case .end: return onEnd()
                case .reopen: restarts -= 1
                }
                engine.inputNode.removeTap(onBus: 0)
                engine.stop()
                if let rest = self.converter?.flush(), !rest.isEmpty { onChunk(rest) }
                do {
                    self.converter = try self.record(engine, from: target, why: "device change", onChunk)
                } catch {
                    onEnd()
                }
            }
        }
        guard let limit = VoiceSilentStart.limit(sinceEcho: VoiceEngine.echoStopped.map { .now - $0 }, builtIn: (picked ?? standard) == VoiceRoute.builtInInput()) else { return }
        watchdog = Task { [weak self] in
            try? await Task.sleep(for: limit)
            guard !Task.isCancelled, let self, self.engine === engine, self.converter?.received != true else { return }
            guard reopens > 0 else { return onEnd() }
            if let configChange = self.configChange { NotificationCenter.default.removeObserver(configChange) }
            self.configChange = nil
            engine.inputNode.removeTap(onBus: 0)
            engine.stop()
            do {
                try self.open(onChunk, onEnd, reopens: reopens - 1)
            } catch {
                onEnd()
            }
        }
    }

    private static func device(of engine: AVAudioEngine) -> AudioObjectID? {
        guard let unit = engine.inputNode.audioUnit else { return nil }
        var device = AudioObjectID(kAudioObjectUnknown)
        var size = UInt32(MemoryLayout<AudioObjectID>.size)
        return AudioUnitGetProperty(unit, kAudioOutputUnitProperty_CurrentDevice, kAudioUnitScope_Global, 0, &device, &size) == noErr ? device : nil
    }

    private func record(_ engine: AVAudioEngine, from device: AudioObjectID?, why: String, _ onChunk: @escaping @MainActor (Data) -> Void) throws -> PCMConverter {
        let input = engine.inputNode
        if var device, device != Self.device(of: engine), let unit = input.audioUnit {
            let status = AudioUnitSetProperty(unit, kAudioOutputUnitProperty_CurrentDevice, kAudioUnitScope_Global, 0, &device, UInt32(MemoryLayout<AudioObjectID>.size))
            guard status == noErr else {
                captureLog.error("capture \(why): the chosen microphone was refused, status \(status)")
                throw Failure.noInput
            }
        }
        captureLog.notice("capture \(why): \(device == nil ? "system default" : "chosen") microphone, \(VoiceRoute.transport(device ?? VoiceRoute.defaultInput())); output \(VoiceRoute.transport(VoiceRoute.defaultOutput()))")
        let format = input.outputFormat(forBus: 0)
        guard format.sampleRate > 0, format.channelCount > 0, let converter = PCMConverter(from: format, chunk: Self.chunkBytes) else { throw Failure.noInput }
        input.installTap(onBus: 0, bufferSize: 4096, format: format, block: Self.tap(converter, onChunk))
        engine.prepare()
        do {
            try engine.start()
        } catch {
            input.removeTap(onBus: 0)
            throw error
        }
        return converter
    }

    private func startEchoCancelled(_ onChunk: @escaping @MainActor (Data) -> Void, _ onEnd: @escaping @MainActor () -> Void) -> PCMConverter? {
        let engine = shared.engine
        let input = engine.inputNode
        do {
            try input.setVoiceProcessingEnabled(true)
            input.voiceProcessingOtherAudioDuckingConfiguration = AVAudioVoiceProcessingOtherAudioDuckingConfiguration(enableAdvancedDucking: false, duckingLevel: .min)
            let format = input.outputFormat(forBus: 0)
            guard format.sampleRate > 0, format.channelCount > 0, let converter = PCMConverter(from: format, chunk: Self.chunkBytes) else { throw Failure.noInput }
            input.installTap(onBus: 0, bufferSize: 4096, format: format, block: Self.tap(converter, onChunk))
            _ = engine.mainMixerNode
            engine.prepare()
            try engine.start()
            shared.echoCancelled = true
            echoFailed = false
            configChange = NotificationCenter.default.addObserver(forName: .AVAudioEngineConfigurationChange, object: engine, queue: .main) { _ in
                MainActor.assumeIsolated { onEnd() }
            }
            return converter
        } catch {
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
        streamer?.cancel()
        streamer = nil
        watchdog?.cancel()
        watchdog = nil
        if let configChange { NotificationCenter.default.removeObserver(configChange) }
        configChange = nil
        guard let engine else {
            onChunk = nil
            return
        }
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
