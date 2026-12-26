import Foundation
import Synchronization

final class WebSocketChannel: LineCarrier {
    private static let session: URLSession = {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.waitsForConnectivity = false
        return URLSession(configuration: configuration)
    }()
    private static let redirects = RefuseRedirects()

    let incoming: AsyncThrowingStream<Data, any Error>
    let hostKey: Data?
    private let task: URLSessionWebSocketTask
    private let channel: TunnelChannel
    private let re: UInt32
    private let sent = Mutex<UInt32>(0)

    static func open(host: String, port: Int, key: Data, access: LineAccess) async throws -> WebSocketChannel {
        guard let url = LineAccess.url(host, port: port, path: LineAccess.path, scheme: "ws") else { throw LinkFailure.noAddress }
        let task = session.webSocketTask(with: url)
        task.maximumMessageSize = LineAccess.maxFrame
        task.delegate = redirects
        do {
            return try await withTaskCancellationHandler {
                task.resume()
                return try await WebSocketChannel(task, key: key, access: access)
            } onCancel: {
                task.cancel()
            }
        } catch {
            let failure = failure(task, error, port: port)
            task.cancel()
            throw failure
        }
    }

    private init(_ task: URLSessionWebSocketTask, key: Data, access: LineAccess) async throws {
        let (handshake, msg1) = try TunnelHandshake.initiate(macKey: key)
        try await task.send(.data(msg1))
        let channel = try handshake.finish(channel: LineAccess.socketChannel(msg1), msg2: await Self.frame(task))
        let request = try access.request(on: channel)
        let (plain, flags) = try TunnelPack.packRequest(TunnelTransport.head(request), body: request.httpBody ?? Data(), dict: channel.dict)
        let (first, re) = try channel.sealRequest(flags: flags, plain: plain)
        try await task.send(.data(first))
        var reader = TunnelMessageReader(channel: channel, strict: true)
        let answer = try reader.one(await Self.frame(task))
        guard answer.type == .reply, answer.answers(re, seq: 0), let url = request.url else { throw TunnelError.order }
        let (head, _) = try TunnelTransport.reply(answer, channel: channel, url: url)
        try access.accept(head)
        try Task.checkCancellation()
        self.task = task
        self.channel = channel
        self.re = re
        hostKey = LineAccess.hostKey(head)
        let (incoming, feed) = AsyncThrowingStream<Data, any Error>.makeStream()
        self.incoming = incoming
        Task { [reader] in
            var reader = reader
            var seq: UInt32 = 0
            do {
                while true {
                    let message = try reader.one(await Self.frame(task))
                    seq += 1
                    guard message.answers(re, seq: seq) else { throw TunnelError.order }
                    if message.type == .end { break }
                    guard message.type == .chunk else { throw TunnelError.record }
                    feed.yield(try TunnelPack.unpack(message, dict: channel.dict).body)
                }
                feed.finish()
            } catch {
                feed.finish(throwing: error)
            }
            task.cancel()
        }
    }

    deinit {
        task.cancel()
    }

    func send(_ bytes: Data) async throws {
        let seq = sent.withLock { $0 += 1; return $0 }
        let (plain, flags) = try TunnelPack.pack(head: nil, body: bytes, dict: channel.dict, deflate: true)
        try await task.send(.data(channel.sealAnswer(type: .chunk, flags: flags, re: re, seq: seq, plain: plain)))
    }

    func close() {
        task.cancel(with: .normalClosure, reason: nil)
    }

    private static func frame(_ task: URLSessionWebSocketTask) async throws -> Data {
        guard case .data(let data) = try await task.receive() else { throw TunnelError.frame }
        return data
    }

    private static func failure(_ task: URLSessionWebSocketTask, _ error: any Error, port: Int) -> any Error {
        if error is LinkFailure || error is CancellationError { return error }
        if task.closeCode == .policyViolation { return LinkFailure.wrongKey }
        if task.closeCode == .internalServerError { return LinkFailure.keyLocked }
        switch (task.response as? HTTPURLResponse)?.statusCode {
        case 404?: return LinkFailure.computerTooOld
        case 503?: return LinkFailure.keyLocked
        default: break
        }
        let code = (error as? URLError)?.code
        return code == .cannotConnectToHost ? LinkFailure.refused(port) : error
    }
}

extension TunnelMessageReader {
    fileprivate mutating func one(_ frame: Data) throws -> TunnelMessage {
        let messages = try feed(frame)
        try finish()
        guard messages.count == 1 else { throw TunnelError.frame }
        return messages[0]
    }
}
