import Foundation
import Synchronization

final class RelayChannel: LineCarrier {
    private static let tries = 3
    private static let callTimeout: TimeInterval = 10
    private static let gap: Duration = .milliseconds(50)

    let incoming: AsyncThrowingStream<Data, any Error>
    let hostKey: Data?
    private let tunnel: TunnelTransport
    private let channel: TunnelChannel
    private let line: String
    private let sent = Mutex<UInt64>(0)
    private let reader = PumpHandle()

    init(_ tunnel: TunnelTransport, access: LineAccess) async throws {
        let (channel, head, bytes) = try await tunnel.line { try access.request(on: $0) }
        try access.accept(head)
        guard let line = head.value(forHTTPHeaderField: LineAccess.lineHeader) else { throw RemoteError.badResponse }
        self.tunnel = tunnel
        self.channel = channel
        self.line = line
        hostKey = try LineAccess.hostKey(head, fallback: tunnel.macKey)
        let (incoming, feed) = AsyncThrowingStream<Data, any Error>.makeStream()
        self.incoming = incoming
        reader.set(Task {
            do {
                for try await piece in bytes { feed.yield(piece) }
                feed.finish()
            } catch {
                feed.finish(throwing: error)
            }
        })
    }

    deinit {
        reader.stop()
    }

    func send(_ bytes: Data) async throws {
        let seq = sent.withLock { $0 += 1; return $0 }
        var request = LineAccess.inner(LineAccess.upPath)
        request.httpMethod = "POST"
        request.httpBody = bytes
        request.timeoutInterval = Self.callTimeout
        request.setValue(line, forHTTPHeaderField: LineAccess.lineHeader)
        request.setValue(String(seq), forHTTPHeaderField: LineAccess.seqHeader)
        for attempt in 1... {
            do {
                let (_, head) = try await tunnel.call(request, on: channel)
                guard head.statusCode == 204 else { throw LinkFailure.closed }
                break
            } catch is URLError where attempt < Self.tries {
                try await Task.sleep(for: Self.gap * (attempt * 4))
            }
        }
        try await Task.sleep(for: Self.gap)
    }

    func close() {
        reader.stop()
    }
}
