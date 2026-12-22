import AVFoundation
import Foundation

import ClubmateShared

public final class CapturePipe: @unchecked Sendable {
    public enum Event: Equatable, Sendable {
        case firstAudio
        case refused(String)
    }

    private let chunk: Int
    private let onChunk: @MainActor @Sendable (Data) -> Void
    private let onEvent: @MainActor @Sendable (Event) -> Void
    private let lock = NSLock()
    private var format: AVAudioFormat?
    private var converter: PCMConverter?
    private var converted: SuspendingClock.Instant?
    private var refused = false
    private var closed = false

    public init(chunk: Int, onChunk: @escaping @MainActor @Sendable (Data) -> Void, onEvent: @escaping @MainActor @Sendable (Event) -> Void) {
        self.chunk = chunk
        self.onChunk = onChunk
        self.onEvent = onEvent
    }

    public var lastAudio: SuspendingClock.Instant? {
        lock.withLock { converted }
    }

    public func take(_ sample: CMSampleBuffer) {
        lock.withLock {
            let frames = CMSampleBufferGetNumSamples(sample)
            guard !closed, !refused, frames > 0 else { return }
            guard let format = Self.format(of: sample) else { return refuse(sample) }
            if format != self.format {
                if let rest = converter?.flush(), !rest.isEmpty { deliver(rest) }
                self.format = format
                converter = PCMConverter(from: format, chunk: chunk)
            }
            guard let converter, let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(frames)) else { return refuse(sample) }
            buffer.frameLength = AVAudioFrameCount(frames)
            guard CMSampleBufferCopyPCMDataIntoAudioBufferList(sample, at: 0, frameCount: Int32(frames), into: buffer.mutableAudioBufferList) == noErr else { return refuse(sample) }
            let before = converter.frames
            let chunks = converter.convert(buffer)
            if converter.failed { return refuse(sample) }
            chunks.forEach(deliver)
            guard converter.frames > before else { return }
            if converted == nil { report(.firstAudio) }
            converted = .now
        }
    }

    @MainActor
    @discardableResult
    public func drain(within limit: Duration, stop: (@escaping @Sendable () -> Void) -> Void) async -> Bool {
        let stopped = await withCheckedContinuation { done in
            let once = Once(done)
            stop { once.resume(true) }
            Task {
                try? await Task.sleep(for: limit)
                once.resume(false)
            }
        }
        let rest = lock.withLock {
            closed = true
            return converter?.flush() ?? Data()
        }
        await withCheckedContinuation { done in DispatchQueue.main.async { done.resume() } }
        if !rest.isEmpty { onChunk(rest) }
        return stopped
    }

    private func deliver(_ pcm: Data) {
        DispatchQueue.main.async { [onChunk] in MainActor.assumeIsolated { onChunk(pcm) } }
    }

    private func report(_ event: Event) {
        DispatchQueue.main.async { [onEvent] in MainActor.assumeIsolated { onEvent(event) } }
    }

    private func refuse(_ sample: CMSampleBuffer) {
        refused = true
        report(.refused(Self.describe(sample)))
    }

    private static func stream(of sample: CMSampleBuffer) -> AudioStreamBasicDescription? {
        CMSampleBufferGetFormatDescription(sample).flatMap { CMAudioFormatDescriptionGetStreamBasicDescription($0)?.pointee }
    }

    private static func describe(_ sample: CMSampleBuffer) -> String {
        guard let stream = stream(of: sample) else { return "no audio format" }
        return "\(Int(stream.mSampleRate)) Hz, \(stream.mChannelsPerFrame) channels, \(stream.mBitsPerChannel) bit, flags \(stream.mFormatFlags)"
    }

    private static func format(of sample: CMSampleBuffer) -> AVAudioFormat? {
        guard var stream = stream(of: sample), stream.mFormatID == kAudioFormatLinearPCM, stream.mSampleRate > 0, stream.mChannelsPerFrame > 0 else { return nil }
        guard stream.mChannelsPerFrame > 2 else { return AVAudioFormat(streamDescription: &stream) }
        guard let layout = AVAudioChannelLayout(layoutTag: kAudioChannelLayoutTag_DiscreteInOrder | stream.mChannelsPerFrame) else { return nil }
        return AVAudioFormat(streamDescription: &stream, channelLayout: layout)
    }
}

private final class Once: @unchecked Sendable {
    private let lock = NSLock()
    private var done: CheckedContinuation<Bool, Never>?

    init(_ done: CheckedContinuation<Bool, Never>) {
        self.done = done
    }

    func resume(_ value: Bool) {
        let done = lock.withLock {
            defer { self.done = nil }
            return self.done
        }
        done?.resume(returning: value)
    }
}
