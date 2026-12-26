#if os(macOS)
import Foundation
import Synchronization

final class UnixChannel: LineCarrier {
    let incoming: AsyncThrowingStream<Data, any Error>
    let hostKey: Data? = nil
    private let socket: Socket
    private let queue = DispatchQueue(label: "clubmate.line.writer")

    init(path: String) throws {
        let socket = try Socket(path: path)
        self.socket = socket
        let (incoming, feed) = AsyncThrowingStream<Data, any Error>.makeStream()
        self.incoming = incoming
        let reader = Thread {
            while let bytes = socket.read() { feed.yield(bytes) }
            feed.finish()
        }
        reader.name = "clubmate.line.reader"
        reader.start()
    }

    deinit {
        socket.stop()
    }

    func send(_ bytes: Data) async throws {
        let socket = socket
        try await withCheckedThrowingContinuation { (done: CheckedContinuation<Void, any Error>) in
            queue.async { done.resume(with: Result { try socket.write(bytes) }) }
        }
    }

    func close() {
        socket.stop()
    }
}

private final class Socket: Sendable {
    private static let chunk = 64 << 10
    private let fd: Int32
    private let stopped = Atomic(false)

    init(path: String) throws {
        var address = sockaddr_un()
        address.sun_family = sa_family_t(AF_UNIX)
        let room = MemoryLayout.size(ofValue: address.sun_path)
        guard path.utf8.count < room else { throw LinkFailure.other("The path of the core's socket is too long.") }
        withUnsafeMutableBytes(of: &address.sun_path) { $0.copyBytes(from: path.utf8) }
        let fd = Darwin.socket(AF_UNIX, SOCK_STREAM, 0)
        guard fd >= 0 else { throw LinkFailure.coreStopped }
        self.fd = fd
        var on: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &on, socklen_t(MemoryLayout<Int32>.size))
        _ = fcntl(fd, F_SETFD, FD_CLOEXEC)
        let connected = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        guard connected == 0 else { throw LinkFailure.coreStopped }
        var user = uid_t.max, group = gid_t.max
        guard getpeereid(fd, &user, &group) == 0, user == getuid() else { throw LinkFailure.other("Another user runs the core's socket.") }
    }

    deinit {
        Darwin.close(fd)
    }

    func stop() {
        guard !stopped.exchange(true, ordering: .relaxed) else { return }
        shutdown(fd, SHUT_RDWR)
    }

    func read() -> Data? {
        var bytes = Data(count: Self.chunk)
        while true {
            let count = bytes.withUnsafeMutableBytes { Darwin.read(fd, $0.baseAddress, $0.count) }
            if count > 0 { return bytes.prefix(count) }
            guard count < 0, errno == EINTR else { return nil }
        }
    }

    func write(_ bytes: Data) throws {
        try bytes.withUnsafeBytes { buffer in
            var sent = 0
            while sent < buffer.count {
                let count = Darwin.write(fd, buffer.baseAddress! + sent, buffer.count - sent)
                if count > 0 { sent += count } else if errno != EINTR { throw LinkFailure.closed }
            }
        }
    }
}
#endif
