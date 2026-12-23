import Darwin
import Foundation

@testable import ClubmateKit

final class ScriptedCore: Sendable {
    private let listener: Int32
    private let reply: @Sendable (String) -> String

    static let notFound = #""error":{"code":-32601,"message":"method not found"}"#

    init(path: String, reply: @escaping @Sendable (String) -> String) throws {
        self.reply = reply
        listener = socket(AF_UNIX, SOCK_STREAM, 0)
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        withUnsafeMutableBytes(of: &addr.sun_path) { $0.copyBytes(from: Array(path.utf8)) }
        let bound = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.bind(listener, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        guard listener >= 0, bound == 0, Darwin.listen(listener, 1) == 0 else {
            throw TestFailure(description: "listen \(path): \(String(cString: strerror(errno)))")
        }
        let thread = Thread { [self] in serve() }
        thread.start()
    }

    deinit {
        Darwin.close(listener)
    }

    private func serve() {
        let fd = accept(listener, nil, nil)
        guard fd >= 0 else { return }
        defer { Darwin.close(fd) }
        var lines = LineBuffer()
        var chunk = [UInt8](repeating: 0, count: 64 * 1024)
        while true {
            let n = chunk.withUnsafeMutableBytes { Darwin.read(fd, $0.baseAddress, $0.count) }
            if n <= 0 { return }
            chunk.withUnsafeBytes { lines.feed(UnsafeRawBufferPointer(rebasing: $0[0..<n])) { answer($0, on: fd) } }
        }
    }

    private func answer(_ line: Data, on fd: Int32) {
        guard let request = try? JSONSerialization.jsonObject(with: line) as? [String: Any], let id = request["id"] as? Int else { return }
        let bytes = Array("{\"jsonrpc\":\"2.0\",\"id\":\(id),\(reply(request["method"] as? String ?? ""))}\n".utf8)
        _ = bytes.withUnsafeBytes { Darwin.write(fd, $0.baseAddress, $0.count) }
    }
}
