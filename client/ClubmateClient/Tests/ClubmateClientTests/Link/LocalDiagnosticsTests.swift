#if os(macOS)
import ClubmateProtocol
import Foundation
import Synchronization
import XCTest
@testable import ClubmateClient

private final class DiagnosticCore: Sendable {
    let path = "/tmp/cm-check-" + UUID().uuidString
    let requests = Mutex<[String]>([])
    let state = Mutex("failed")
    let failure: LinkFailure?
    private let listener: Int32

    init(_ failure: LinkFailure?) throws {
        self.failure = failure
        let path = self.path
        let fd = socket(AF_UNIX, SOCK_STREAM, 0)
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        withUnsafeMutableBytes(of: &addr.sun_path) { $0.copyBytes(from: path.utf8) }
        let bound = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.bind(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        guard fd >= 0, bound == 0, listen(fd, 8) == 0 else {
            if fd >= 0 { close(fd) }
            throw LinkFailure.coreStopped
        }
        listener = fd
        Thread.detachNewThread { [self] in
            while true {
                let client = accept(fd, nil, nil)
                guard client >= 0 else { return }
                Thread.detachNewThread { [self] in serve(client) }
            }
        }
    }

    func stop() {
        shutdown(listener, SHUT_RDWR)
        close(listener)
        unlink(path)
    }

    private func serve(_ fd: Int32) {
        defer { close(fd) }
        var yes: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &yes, socklen_t(MemoryLayout<Int32>.size))
        var bytes = Data()
        var byte: UInt8 = 0
        while read(fd, &byte, 1) == 1 {
            if byte != 10 { bytes.append(byte); continue }
            guard let request = try? JSONSerialization.jsonObject(with: bytes) as? [String:Any],
                  let id = request["id"] as? Int, let method = request["method"] as? String else { return }
            bytes = Data()
            requests.withLock { $0.append(method) }
            var answer: [String:Any] = ["id":id, "jsonrpc":"2.0"]
            switch method {
            case "core.ping": answer["result"] = ["version":"1","pid":42,"sessionProtocol":1]
            case "client.sign-in":
                if let failure {
                    answer["error"] = ["code":failure == .coreTooOld ? -32601 : -32014,
                                       "message":"unsupported","data":["reason":"updated"]]
                } else {
                    answer["result"] = [
                        "computer":["id":"A","name":"Mac"], "core":["version":"1","protocol":1,"minProtocol":1],
                        "subject":["person":"owner","device":"A","local":true,"kind":"app","rights":["owner"]],
                        "plugins":[["id":"agents","name":"Agents","version":"1","state":"failed","lastError":"crashed"]],"caps":[]]
                }
            case "plugin.list":
                let current = state.withLock { $0 }
                if current == "malformed" {
                    answer["result"] = ["bad": true]
                } else {
                    answer["result"] = [["id":"agents","state":current,"lastError":current == "failed" ? "crashed" : ""]]
                }
            default: return
            }
            guard var reply = try? JSONSerialization.data(withJSONObject: answer) else { return }
            reply.append(10)
            guard reply.withUnsafeBytes({ Darwin.write(fd, $0.baseAddress!, $0.count) }) == reply.count else { return }
        }
    }
}

@MainActor
final class LocalDiagnosticsTests: XCTestCase {
    func testPingCannotMaskFailedPluginOrIncompatibleCore() async throws {
        for failure: LinkFailure? in [nil, .coreTooOld, .appReplaced] {
            let core = try DiagnosticCore(failure)
            let connection = Connection(socket: core.path, computer: "Mac", app: .init(build: "1"))
            defer { connection.stop(); core.stop() }
            let check = connection.makeCheck()
            connection.start()
            for _ in 0..<200 {
                if connection.signedIn != nil || connection.failure != nil { break }
                try await Task.sleep(for: .milliseconds(5))
            }
            XCTAssertEqual(connection.failure, failure)
            await check.run()
            XCTAssertTrue(check.failed, check.text)
            if let failure {
                XCTAssertTrue(check.text.contains(failure.words(computer: "Mac", device: .mac).detail), check.text)
            } else {
                XCTAssertTrue(check.steps.contains { $0.id == "plugin:agents" && $0.verdict == .fail })
                core.state.withLock { $0 = "running" }
                await check.run()
                XCTAssertFalse(check.failed, check.text)
                core.state.withLock { $0 = "malformed" }
                await check.run()
                XCTAssertTrue(check.failed, check.text)
                XCTAssertFalse(check.steps.contains { $0.id == "plugin:agents" })
                core.state.withLock { $0 = "stopped" }
                await check.run()
                XCTAssertTrue(check.failed, check.text)
            }
            let methods = core.requests.withLock { $0 }
            XCTAssertEqual(methods.filter { $0 == "client.sign-in" }.count, 1)
            XCTAssertEqual(methods.filter { $0 == "core.ping" }.count, failure == nil ? 4 : 1)
            XCTAssertTrue(Set(methods).isSubset(of: ["client.sign-in", "core.ping", "plugin.list"]))
        }
    }
}
#endif
