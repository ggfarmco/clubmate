import Foundation
import ClubmateProtocol
import Synchronization

final class WebSocketChannel: LineCarrier {
    private static let session: URLSession = {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.waitsForConnectivity = false
        configuration.httpCookieStorage = nil
        configuration.urlCredentialStorage = nil
        configuration.connectionProxyDictionary = [:]
        return URLSession(configuration: configuration)
    }()
    private static let redirects = RefuseRedirects()

    let incoming: AsyncThrowingStream<Data, any Error>
    let hostKey: Data?
    private let task: URLSessionWebSocketTask
    private let channel: TunnelChannel
    private let re: UInt32
    private let sent = Mutex<UInt32>(0)

    typealias Inner = @Sendable (TunnelChannel) throws -> URLRequest
    typealias Answer = (Data, HTTPURLResponse)

    static func open(url: URL, key: Data, access: LineAccess) async throws -> WebSocketChannel {
        try await exchange(url, key, access.request) { task, channel, reader, re, response, _ in
            try access.accept(response)
            return try WebSocketChannel(task, channel, reader, re, LineAccess.hostKey(response, fallback: key))
        }
    }

    static func call(_ url: URL, key: Data, inner: @escaping Inner) async throws -> Answer {
        try await exchange(url, key, inner) { task, _, _, _, head, body in
            task.cancel()
            return (body, head)
        }
    }

    private static func exchange<T: Sendable>(_ url: URL, _ key: Data, _ inner: @escaping Inner,
        finish: @escaping @Sendable (URLSessionWebSocketTask, TunnelChannel, TunnelMessageReader, UInt32, HTTPURLResponse, Data) throws -> T
    ) async throws -> T {
        try await connected(url, key: key) { task, channel in
            var reader = TunnelMessageReader(channel: channel, strict: true)
            let (re, head, body) = try await ask(task, channel, &reader, inner)
            return try finish(task, channel, reader, re, head, body)
        }
    }

    private static func ask(_ task: URLSessionWebSocketTask, _ channel: TunnelChannel, _ reader: inout TunnelMessageReader,
                            _ inner: Inner) async throws -> (UInt32, HTTPURLResponse, Data) {
        let request = try inner(channel)
        let (plain, flags) = try TunnelPack.packRequest(TunnelTransport.head(request), body: request.httpBody ?? Data(), dict: channel.dict)
        let (first, re) = try channel.sealRequest(flags: flags, plain: plain)
        try await task.send(.data(first))
        let answer = try reader.one(await frame(task))
        guard answer.type == .reply, answer.answers(re, seq: 0), let url = request.url else { throw TunnelError.order }
        let (head, body) = try TunnelTransport.reply(answer, channel: channel, url: url)
        try Task.checkCancellation()
        return (re, head, body)
    }

    /// One handshake that takes some calls, one after another.
    actor Talk {
        private let task: URLSessionWebSocketTask
        private let channel: TunnelChannel
        private let port: Int
        private var reader: TunnelMessageReader
        private var last: UInt32?

        fileprivate init(_ task: URLSessionWebSocketTask, _ channel: TunnelChannel, port: Int) {
            self.task = task
            self.channel = channel
            self.port = port
            reader = TunnelMessageReader(channel: channel, strict: true)
        }

        func call(_ inner: Inner) async throws -> Answer {
            var reader = reader
            do {
                return try await withTaskCancellationHandler {
                    if let last {
                        let end = try reader.one(await WebSocketChannel.frame(task))
                        guard end.type == .end, end.answers(last, seq: 1) else { throw TunnelError.order }
                    }
                    let (re, head, body) = try await WebSocketChannel.ask(task, channel, &reader, inner)
                    (self.reader, last) = (reader, re)
                    return (body, head)
                } onCancel: { task.cancel() }
            } catch {
                let failure = WebSocketChannel.failure(task, error, port: port)
                task.cancel()
                throw failure
            }
        }

        deinit { task.cancel() }
    }

    static func talk(_ url: URL, key: Data) async throws -> Talk {
        try await connected(url, key: key) { Talk($0, $1, port: url.port ?? 443) }
    }

    static func outerRequest(_ url: URL) -> URLRequest {
        URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData)
    }

    private static func connected<T: Sendable>(_ url: URL, key: Data,
        use: @escaping @Sendable (URLSessionWebSocketTask, TunnelChannel) async throws -> T
    ) async throws -> T {
        let task = session.webSocketTask(with: outerRequest(url))
        task.maximumMessageSize = LineAccess.maxFrame
        task.delegate = redirects
        do {
            return try await withTaskCancellationHandler {
                task.resume()
                let (handshake, msg1) = try TunnelHandshake.initiate(macKey: key)
                try await task.send(.data(msg1))
                let reply: Data
                do { reply = try await frame(task) }
                catch {
                    if Task.isCancelled { throw CancellationError() }
                    if task.closeCode == .internalServerError { throw LinkFailure.keyLocked }
                    if let urlError = error as? URLError, urlError.code != .networkConnectionLost { throw urlError }
                    throw LinkFailure.wrongKey
                }
                let channel = try handshake.finish(channel: LineAccess.socketChannel(msg1), msg2: reply)
                try Task.checkCancellation()
                return try await use(task, channel)
            } onCancel: { task.cancel() }
        } catch {
            let failure = failure(task, error, port: url.port ?? 443)
            task.cancel()
            throw failure
        }
    }

    private init(_ task: URLSessionWebSocketTask, _ channel: TunnelChannel, _ reader: TunnelMessageReader,
                 _ re: UInt32, _ key: Data) {
        self.task = task
        self.channel = channel
        self.re = re
        hostKey = key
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
        if error is AdmissionProblem || error is LinkFailure || error is CancellationError { return error }
        if task.closeCode == .policyViolation { return LinkFailure.wrongKey }
        if task.closeCode == .internalServerError { return LinkFailure.keyLocked }
        switch (task.response as? HTTPURLResponse)?.statusCode {
        case 404?: return LinkFailure.computerTooOld
        // The computer has too many new connections, or the proxy has no computer behind it: another path can work.
        case 503?: return LinkFailure.noAnswer(nil)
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
