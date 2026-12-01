import Foundation
import XCTest

import CompanionKit

final class RemoteClientTests: XCTestCase {
    func testFallsBackToNextHostAndRemembersIt() async throws {
        let transport = FakeTransport(reply: { request in
            guard request.url?.host() == "100.64.0.2" else { throw URLError(.cannotFindHost) }
            return (FakeTransport.result(helloJSON), 200)
        })
        let client = RemoteClient(hosts: ["mac.tail.ts.net", "100.64.0.2"], port: 47621, token: "cmt_x", transport: transport)
        _ = try await client.hello()
        _ = try await client.hello()
        XCTAssertEqual(transport.requests.map { $0.url?.host() }, ["mac.tail.ts.net", "100.64.0.2", "100.64.0.2"])
        XCTAssertEqual(transport.requests.last?.value(forHTTPHeaderField: "Authorization"), "Bearer cmt_x")
    }

    func testWorkspaceDecodesHomeAndHomeLeads() throws {
        let list = try JSONDecoder().decode([Workspace].self, from: Data(#"[{"id":"a","name":"shop"},{"id":"h","name":"Home","home":true}]"#.utf8))

        XCTAssertEqual(Workspace.homeFirst(list).map(\.id), ["h", "a"])
        XCTAssertEqual(Workspace.homeFirst(Array(list.prefix(1))).map(\.id), ["a"])
    }

    func testReportSendsTheWireContractWithBase64FilesAndALongTimeout() async throws {
        let transport = FakeTransport(reply: { _ in (FakeTransport.result(#"{"id":"r-9"}"#), 200) })
        let client = RemoteClient(hosts: ["100.64.0.2"], port: 47621, token: "t", transport: transport)

        let id = try await client.report(text: "Can't connect", mac: true, files: [("phone/events.log", Data("abc".utf8))], requestId: "req-1", device: DeviceIdentity(id: "d", name: "Cali's iPhone", model: "iPhone18,1"), appVersion: "1.0+7")

        XCTAssertEqual(id, "r-9")
        let request = try XCTUnwrap(transport.requests.first)
        XCTAssertGreaterThan(request.timeoutInterval, 120)
        let body = try JSONDecoder().decode(JSONValue.self, from: try XCTUnwrap(request.httpBody))
        XCTAssertEqual(body["method"], .string("report"))
        XCTAssertEqual(body["params"], .object([
            "requestId": .string("req-1"), "text": .string("Can't connect"), "mac": .bool(true), "appVersion": .string("1.0+7"),
            "device": .string("Cali's iPhone"), "model": .string("iPhone18,1"),
            "files": .array([.object(["name": .string("phone/events.log"), "data": .string("YWJj")])]),
        ]))
    }

    func testHelloProbesEachHostBrieflyExceptTheLast() async throws {
        let transport = FakeTransport(reply: { request in
            guard request.url?.host() == "100.64.0.3" else { throw URLError(.timedOut) }
            return (FakeTransport.result(helloJSON), 200)
        })
        let client = RemoteClient(hosts: ["mac.tail.ts.net", "100.64.0.2", "100.64.0.3"], port: 47621, token: "t", transport: transport)
        _ = try await client.hello()
        _ = try await client.command("agents.sessions", workspace: "w")
        XCTAssertEqual(transport.requests.map(\.timeoutInterval), [RemoteClient.probeTimeout, RemoteClient.probeTimeout, 20, 20])
    }

    func testALostConnectionOnThePreferredHostReconnectsElsewhereButNeverResendsACommand() async throws {
        let transport = FakeTransport(reply: { request in
            if request.url?.host() == "mac.tail.ts.net" { throw URLError(.networkConnectionLost) }
            return (FakeTransport.result(helloJSON), 200)
        }, stream: { request in
            if request.url?.host() == "100.64.0.2" { throw POSIXError(.ECONNRESET) }
            return (200, AsyncThrowingStream { $0.finish() })
        })
        let client = RemoteClient(hosts: ["mac.tail.ts.net", "100.64.0.2"], port: 47621, token: "t", transport: transport, preferredHost: "mac.tail.ts.net")
        await XCTAssertThrowsAsync(try await client.command("agents.prompt", workspace: "w"), RemoteError.unreachable(URLError(.networkConnectionLost).localizedDescription))
        _ = try await client.hello()
        _ = try await client.events(after: nil)
        XCTAssertEqual(transport.requests.map { $0.url?.host() }, ["mac.tail.ts.net", "mac.tail.ts.net", "100.64.0.2", "100.64.0.2", "mac.tail.ts.net"])
    }

    func testARequestNoHostCouldHaveGotIsNotSent() async throws {
        let refused = FakeTransport(reply: { _ in throw URLError(.cannotConnectToHost) })
        let offline = RemoteClient(hosts: ["100.64.0.1", "100.64.0.2"], port: 47621, token: "t", transport: refused)
        await XCTAssertThrowsAsync(try await offline.command("agents.archive", workspace: "w"), RemoteError.notSent(URLError(.cannotConnectToHost).localizedDescription))

        let mixed = FakeTransport(reply: { request in
            throw URLError(request.url?.host() == "100.64.0.1" ? .timedOut : .cannotConnectToHost)
        })
        let lost = RemoteClient(hosts: ["100.64.0.1", "100.64.0.2"], port: 47621, token: "t", transport: mixed)
        await XCTAssertThrowsAsync(try await lost.command("agents.archive", workspace: "w"), RemoteError.unreachable(URLError(.cannotConnectToHost).localizedDescription))
    }

    func testMapsStatusesToErrors() async throws {
        let transport = FakeTransport(reply: { request in
            FakeTransport.rpc(request) == "hello"
                ? (Data(#"{"error":{"code":"unauthorized","message":"no"}}"#.utf8), 401)
                : (Data(#"{"error":{"code":"not_allowed","message":"agents.delete is not remote"}}"#.utf8), 200)
        })
        let client = RemoteClient(hosts: ["100.64.0.1"], port: 47621, token: "t", transport: transport)
        await XCTAssertThrowsAsync(try await client.hello(), RemoteError.unauthorized)
        await XCTAssertThrowsAsync(try await client.command("agents.delete", workspace: "w"), RemoteError.server(code: "not_allowed", message: "agents.delete is not remote"))
    }

    func testHelloSendsTheAppBuildAndItsFeatures() async throws {
        let transport = FakeTransport(reply: { _ in (FakeTransport.result(helloJSON), 200) })
        let client = RemoteClient(hosts: ["100.64.0.1"], port: 47621, token: "t", transport: transport)
        _ = try await client.hello()
        let body = try JSONDecoder().decode(JSONValue.self, from: XCTUnwrap(transport.requests.first?.httpBody))
        XCTAssertEqual(body["params"]?["app"], .object([
            "version": .string(PhoneApp.current.version), "build": .string(PhoneApp.current.build), "features": .array([.string("enumFallback")]),
        ]))
    }

    func testPairSendsCodeAndDevice() async throws {
        let transport = FakeTransport(reply: { _ in (Data(#"{"token":"cmt_abc","computer":{"id":"mac1","name":"Mac Studio","colour":"blue"}}"#.utf8), 200) })
        let link = PairingLink(code: "CODE", hosts: ["fd7a:115c:a1e0::1"], port: 47621, computerID: "mac1", computerName: "Mac", expiresAt: .distantFuture)
        let device = DeviceIdentity(id: "dev1", name: "Phone", model: "iPhone")
        let result = try await RemoteClient.pair(link, device: device, transport: transport, now: .distantPast)
        XCTAssertEqual(result.token, "cmt_abc")
        XCTAssertEqual(result.computer, Computer(id: "mac1", name: "Mac Studio", hosts: ["fd7a:115c:a1e0::1"], port: 47621, pairedAt: .distantPast, colour: "blue"))
        let request = try XCTUnwrap(transport.requests.first)
        XCTAssertEqual(request.url?.absoluteString, "http://[fd7a:115c:a1e0::1]:47621/v1/pair")
        XCTAssertEqual(try JSONDecoder().decode(JSONValue.self, from: request.httpBody ?? Data()), .object(["code": .string("CODE"), "device": .object([
            "id": .string("dev1"), "name": .string("Phone"), "model": .string("iPhone"),
        ])]))
    }

    func testNeverContactsNonTailnetHosts() async throws {
        let transport = FakeTransport(reply: { _ in (FakeTransport.result(helloJSON), 200) })
        let client = RemoteClient(hosts: ["192.168.1.5", "mac.example.com", "127.0.0.1", "evil.com@x.ts.net", "evil.com#.ts.net"], port: 47621, token: "cmt_secret", transport: transport)
        await XCTAssertThrowsAsync(try await client.hello(), RemoteError.hostNotAllowed)
        XCTAssertEqual(transport.requests.count, 0)
    }

    func testPairRejectsAnotherComputer() async throws {
        let transport = FakeTransport(reply: { _ in (Data(#"{"token":"cmt_abc","computer":{"id":"other","name":"Imposter"}}"#.utf8), 200) })
        let link = PairingLink(code: "CODE", hosts: ["100.64.0.1"], port: 47621, computerID: "mac1", computerName: "Mac", expiresAt: .distantFuture)
        await XCTAssertThrowsAsync(try await RemoteClient.pair(link, device: DeviceIdentity(id: "d", name: "P", model: "iPhone"), transport: transport), RemoteError.pairingFailed(RemoteClient.mismatchMessage))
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
