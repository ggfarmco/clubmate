import AVFoundation
import Foundation

public final class PCMConverter: @unchecked Sendable {
    private let converter: AVAudioConverter
    private let output: AVAudioFormat
    private let ratio: Double
    private let chunk: Int
    private let lock = NSLock()
    private var pending = Data()
    private var produced = 0
    private var broken = false

    public var frames: Int {
        lock.withLock { produced }
    }

    public var failed: Bool {
        lock.withLock { broken }
    }

    public init?(from input: AVAudioFormat, chunk: Int) {
        guard let output = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16_000, channels: 1, interleaved: true),
              let converter = AVAudioConverter(from: input, to: output) else { return nil }
        #if os(macOS)
        if input.channelCount > 2 { converter.channelMap = [0] }
        #endif
        self.converter = converter
        self.output = output
        self.chunk = chunk
        ratio = output.sampleRate / input.sampleRate
    }

    public func convert(_ buffer: AVAudioPCMBuffer) -> [Data] {
        lock.lock()
        defer { lock.unlock() }
        let capacity = AVAudioFrameCount((Double(buffer.frameLength) * ratio).rounded(.up)) + 64
        guard let out = AVAudioPCMBuffer(pcmFormat: output, frameCapacity: capacity) else { return [] }
        var fed = false
        var error: NSError?
        converter.convert(to: out, error: &error) { _, status in
            if fed {
                status.pointee = .noDataNow
                return nil
            }
            fed = true
            status.pointee = .haveData
            return buffer
        }
        guard error == nil, let samples = out.int16ChannelData else {
            broken = true
            return []
        }
        produced += Int(out.frameLength)
        pending.append(Data(bytes: samples[0], count: Int(out.frameLength) * MemoryLayout<Int16>.size))
        var chunks: [Data] = []
        while pending.count >= chunk {
            chunks.append(Data(pending.prefix(chunk)))
            pending.removeFirst(chunk)
        }
        return chunks
    }

    public func flush() -> Data {
        lock.lock()
        defer { lock.unlock() }
        let rest = pending
        pending = Data()
        return rest
    }

    public func tap(_ onChunk: @escaping @MainActor (Data) -> Void) -> AVAudioNodeTapBlock {
        { buffer, _ in
            for chunk in self.convert(buffer) {
                DispatchQueue.main.async { MainActor.assumeIsolated { onChunk(chunk) } }
            }
        }
    }
}
