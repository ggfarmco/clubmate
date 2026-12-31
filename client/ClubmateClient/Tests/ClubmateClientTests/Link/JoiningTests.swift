import ClubmateProtocol
import CryptoKit
import Foundation
import Synchronization
import XCTest
@testable import ClubmateClient

/// The computer of the person who invites: it takes one request for a code and gives the same one again to the same operation.
private final class Host: Sendable {
    let lost = Mutex(true)
    let allows = Mutex(false)
    let operations = Mutex<[String]>([])
    let channel = TunnelChannel(id: "c", dict: 0, keyID: "k", keys: TunnelKeys(es: Data(count: 32), ee: Data(count: 32), h1: Data(count: 32), macEph: Data(count: 32)), sendKey: Data(count: 32), recvKey: Data(count: 32))

    func answer(_ inner: WebSocketChannel.Inner) throws -> WebSocketChannel.Answer {
        let request = try inner(channel), body = try JSONDecoder().decode(JSONValue.self, from: request.httpBody ?? Data())
        let path = request.url?.path() ?? ""
        if path.hasSuffix("/look") {
            return reply(#"{"computer":{"id":"B","name":"Studio"},"from":"Nori","workspace":"shop","preset":"developer","rights":["work.see"],"boards":{}}"#)
        }
        if let operation = body["operation"]?.stringValue {
            operations.withLock { $0.append(operation) }
            if lost.withLock({ let was = $0; $0 = false; return was }) { throw LinkFailure.noAnswer(4) }
        }
        let operation = operations.withLock { $0.last ?? "" }
        guard allows.withLock({ $0 }) else { return reply(#"{"request":"r","state":"waiting"}"#) }
        return reply(#"{"request":"r","state":"allowed","admission":{"machineGeneration":"m","deviceGeneration":"d","operation":"\#(operation)"}}"#)
    }

    private func reply(_ text: String) -> WebSocketChannel.Answer {
        (Data(text.utf8), HTTPURLResponse(url: URL(string: "http://b")!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
    }
}

@MainActor
final class JoiningTests: XCTestCase {
    func testARequestOutlivesALostAnswerAndARestart() async throws {
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString), vault = MemoryTokenVault(), host = Host()
        defer { try? FileManager.default.removeItem(at: file) }
        func start() -> (ComputerStore, Joining) {
            let store = ComputerStore(file: file, vault: vault)
            return (store, Joining(store: store, identity: DeviceIdentity(id: "phone", name: "One", model: "phone"), device: .phone) { try host.answer($1) })
        }
        let key = Tunnel.encodeKey(Curve25519.KeyAgreement.PrivateKey().publicKey.rawRepresentation)
        let link = try PairingLink.parse("clubmate://invite?v=3&id=B&n=Studio&c=private&e=\(Int(Date.now.timeIntervalSince1970) + 3600)&h=100.64.1.2&p=1&k=\(key)")
        var (store, joining) = start()
        _ = try await joining.join(joining.look(link))
        let code = try XCTUnwrap(joining.waits.first?.code)
        XCTAssertEqual(code.count, 14)
        XCTAssertNil(store.trust(for: "B"))

        for allows in [false, true] {
            (store, joining) = start()
            XCTAssertEqual(joining.wait(for: link)?.code, code)
            host.allows.withLock { $0 = allows }
            var admitted: String?
            joining.admitted = { admitted = $0 }
            joining.resume()
            for _ in 0..<200 where (allows ? admitted == nil : host.operations.withLock { $0.count } < 2) { try await Task.sleep(for: .milliseconds(5)) }
            XCTAssertEqual(admitted, allows ? "B" : nil)
        }
        XCTAssertEqual(Set(host.operations.withLock { $0 }).count, 1)
        XCTAssertEqual(store.computers.map(\.id), ["B"])
        XCTAssertEqual(joining.waits, [])
    }
}
