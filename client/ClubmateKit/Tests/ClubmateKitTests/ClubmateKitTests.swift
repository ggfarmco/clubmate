import Darwin
import Foundation
import XCTest

import ClubmateKit

@MainActor
final class ClubmateKitTests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    func testLauncherReplacesOutdatedCore() async throws {
        let core = try await TestCore.start(bin: try TestCore.binaries(version: "old"))
        self.core = core
        let old = try await CoreClient.connect(paths: core.paths)
        let oldPing = try await old.ping()
        XCTAssertEqual(oldPing.version, BuildInfo.display(version: "old", commit: TestCore.commit))
        let workspace = try await old.createWorkspace(name: "demo")
        let created = try await old.call(method: "session.create", params: .object([
            "workspaceId": .string(workspace.id),
            "command": .array([.string("sleep"), .string("60")]),
        ]))
        await old.close()
        guard case .object(let session) = created, let id = session["id"], case .number(let hostPID)? = session["hostPid"] else {
            throw TestFailure(description: "unexpected session: \(created)")
        }
        let bundled = BuildInfo.display(version: "new", commit: TestCore.commit)
        let cli = try TestCore.binaries(version: "new").appending(path: "clubmate")
        let replaced = try await CoreLauncher(cliPath: cli, bundledVersion: bundled).ensureRunning(paths: core.paths)
        XCTAssertTrue(replaced)
        let client = try await CoreClient.connect(paths: core.paths)
        let ping = try await client.ping()
        XCTAssertEqual(ping.version, bundled)
        XCTAssertNotEqual(ping.pid, oldPing.pid)
        guard case .array(let sessions) = try await client.call(method: "session.list") else {
            throw TestFailure(description: "unexpected session list")
        }
        XCTAssertTrue(sessions.contains { if case .object(let s) = $0 { s["id"] == id } else { false } })
        XCTAssertEqual(kill(pid_t(hostPID), 0), 0)
        let restarted = try await CoreLauncher(cliPath: cli, bundledVersion: bundled).ensureRunning(paths: core.paths)
        XCTAssertFalse(restarted)
        let again = try await client.ping()
        XCTAssertEqual(again.pid, ping.pid)
        await client.close()
    }

    private func listen(at path: String) throws -> Int32 {
        let fd = socket(AF_UNIX, SOCK_STREAM, 0)
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        withUnsafeMutableBytes(of: &addr.sun_path) { $0.copyBytes(from: Array(path.utf8)) }
        let bound = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.bind(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        guard fd >= 0, bound == 0, Darwin.listen(fd, 1) == 0 else {
            throw TestFailure(description: "listen \(path): \(String(cString: strerror(errno)))")
        }
        return fd
    }
}

@MainActor
private final class Approvals {
    var asked: [ConfirmRequest] = []
    var answer = false
    var closed = false
}
