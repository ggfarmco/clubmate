import Foundation
import XCTest

import CompanionKit

final class RemoteClientTests: XCTestCase {
    func testNeverContactsNonTailnetHosts() async throws {
        let transport = FakeTransport(reply: { _ in (FakeTransport.result(helloJSON), 200) })
        let client = RemoteClient(hosts: ["192.168.1.5", "mac.example.com", "127.0.0.1", "evil.com@x.ts.net", "evil.com#.ts.net"], port: 47621, token: "cmt_secret", transport: transport)
        await XCTAssertThrowsAsync(try await client.hello(), RemoteError.hostNotAllowed)
        XCTAssertEqual(transport.requests.count, 0)
    }

}

func XCTAssertThrowsAsync<T>(_ expression: @autoclosure () async throws -> T, _ expected: RemoteError, file: StaticString = #filePath, line: UInt = #line) async {
    do {
        _ = try await expression()
        XCTFail("no error", file: file, line: line)
    } catch {
        XCTAssertEqual(error as? RemoteError, expected, file: file, line: line)
    }
}
