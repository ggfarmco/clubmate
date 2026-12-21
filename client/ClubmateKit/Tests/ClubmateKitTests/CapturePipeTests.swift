import AVFoundation
import XCTest

import ClubmateKit

@MainActor
final class CapturePipeTests: XCTestCase {
    private var chunks: [Data] = []
    private var events: [CapturePipe.Event] = []

    private func pipe(chunk: Int = 640) -> CapturePipe {
        CapturePipe(chunk: chunk, onChunk: { self.chunks.append($0) }, onEvent: { self.events.append($0) })
    }

    private func sample(rate: Double = 48_000, channels: UInt32 = 1, frames: Int = 4_800, float: Bool = true, interleaved: Bool = true, format: AudioFormatID = kAudioFormatLinearPCM) throws -> CMSampleBuffer {
        let width: UInt32 = float ? 4 : 2
        var stream = AudioStreamBasicDescription(
            mSampleRate: rate, mFormatID: format,
            mFormatFlags: (float ? kAudioFormatFlagIsFloat : kAudioFormatFlagIsSignedInteger) | kAudioFormatFlagIsPacked | (interleaved ? 0 : kAudioFormatFlagIsNonInterleaved),
            mBytesPerPacket: interleaved ? width * channels : width, mFramesPerPacket: 1, mBytesPerFrame: interleaved ? width * channels : width,
            mChannelsPerFrame: channels, mBitsPerChannel: width * 8, mReserved: 0
        )
        var description: CMAudioFormatDescription?
        XCTAssertEqual(CMAudioFormatDescriptionCreate(allocator: nil, asbd: &stream, layoutSize: 0, layout: nil, magicCookieSize: 0, magicCookie: nil, extensions: nil, formatDescriptionOut: &description), noErr)
        var bytes = Data()
        let value = { (channel: Int, frame: Int) -> Double in channel == 0 ? 0.3 * sin(Double(frame) * 2 * .pi * 440 / rate) : 0 }
        let append = { (sample: Double) in
            if float { withUnsafeBytes(of: Float(sample)) { bytes.append(contentsOf: $0) } } else { withUnsafeBytes(of: Int16(sample * 32_767)) { bytes.append(contentsOf: $0) } }
        }
        if interleaved {
            for frame in 0..<frames { for channel in 0..<Int(channels) { append(value(channel, frame)) } }
        } else {
            for channel in 0..<Int(channels) { for frame in 0..<frames { append(value(channel, frame)) } }
        }
        var block: CMBlockBuffer?
        XCTAssertEqual(CMBlockBufferCreateWithMemoryBlock(allocator: nil, memoryBlock: nil, blockLength: bytes.count, blockAllocator: nil, customBlockSource: nil, offsetToData: 0, dataLength: bytes.count, flags: kCMBlockBufferAssureMemoryNowFlag, blockBufferOut: &block), noErr)
        let data = try XCTUnwrap(block)
        XCTAssertEqual(bytes.withUnsafeBytes { CMBlockBufferReplaceDataBytes(with: $0.baseAddress!, blockBuffer: data, offsetIntoDestination: 0, dataLength: bytes.count) }, noErr)
        var sample: CMSampleBuffer?
        XCTAssertEqual(CMAudioSampleBufferCreateReadyWithPacketDescriptions(allocator: nil, dataBuffer: data, formatDescription: try XCTUnwrap(description), sampleCount: frames, presentationTimeStamp: .zero, packetDescriptions: nil, sampleBufferOut: &sample), noErr)
        return try XCTUnwrap(sample)
    }

    private func peak() -> Double {
        let pcm = chunks.reduce(Data(), +)
        return Double(pcm.withUnsafeBytes { $0.bindMemory(to: Int16.self).map { abs(Int($0)) }.max() ?? 0 }) / 32_768
    }

    func testEveryLayoutOfAMicrophoneGivesItsVoice() async throws {
        let layouts: [(UInt32, Bool, Bool)] = [(1, true, true), (2, false, true), (1, true, false), (4, true, true), (4, true, false)]
        for (channels, float, interleaved) in layouts {
            chunks = []
            let pipe = pipe()
            pipe.take(try sample(channels: channels, float: float, interleaved: interleaved))
            await pipe.drain(within: .seconds(1)) { $0() }
            let name = "\(channels) channels, float \(float), interleaved \(interleaved)"
            XCTAssertGreaterThan(peak(), channels == 2 ? 0.13 : 0.27, name)
            XCTAssertLessThan(peak(), 0.33, name)
        }
        XCTAssertEqual(events, layouts.map { _ in .firstAudio })
    }

    func testAFormatChangeInThePhraseKeepsTheOrderAndTheRestAndNothingComesAfterTheEnd() async throws {
        let pipe = pipe(chunk: 2_000)
        XCTAssertNil(pipe.lastAudio)
        pipe.take(try sample(rate: 44_100, frames: 4_410))
        pipe.take(try sample(rate: 48_000))
        XCTAssertTrue(chunks.isEmpty)

        let stopped = await pipe.drain(within: .seconds(1)) { $0() }
        let sizes = chunks.map(\.count)
        pipe.take(try sample())
        await Task.yield()

        XCTAssertTrue(stopped)
        XCTAssertEqual(sizes.count, 4)
        XCTAssertEqual([sizes[0], sizes[2]], [2_000, 2_000])
        XCTAssertEqual(Double(sizes.reduce(0, +)), 6_400, accuracy: 800)
        XCTAssertEqual(chunks.count, sizes.count)
        XCTAssertNotNil(pipe.lastAudio)
    }

    func testAMicrophoneThatDoesNotStopStillGivesTheRest() async throws {
        let pipe = pipe(chunk: 100_000)
        pipe.take(try sample())

        let stopped = await pipe.drain(within: .milliseconds(50)) { _ in }

        XCTAssertFalse(stopped)
        XCTAssertEqual(chunks.count, 1)
    }

    func testARefusedFormatIsReportedOnceAndIsNotAudio() async throws {
        let pipe = pipe()
        let odd = try sample(rate: 96_000, format: kAudioFormatULaw)
        pipe.take(odd)
        pipe.take(odd)
        await pipe.drain(within: .seconds(1)) { $0() }

        XCTAssertEqual(events.count, 1)
        guard case .refused(let format) = events.first else { return XCTFail("\(events)") }
        XCTAssertTrue(format.hasPrefix("96000 Hz, 1 channels"), format)
        XCTAssertNil(pipe.lastAudio)
    }
}
