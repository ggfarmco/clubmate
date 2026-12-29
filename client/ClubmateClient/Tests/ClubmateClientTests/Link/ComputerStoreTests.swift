import Foundation
import XCTest

@testable import ClubmateClient

final class ComputerStoreTests: XCTestCase {
    @MainActor
    func testAComputerOfAStoreBuildKeepsItsPairing() throws {
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString + ".json")
        defer { try? FileManager.default.removeItem(at: file) }
        try Data(#"[{"hosts":["100.64.0.7"],"id":"mac1","name":"Studio Mac","pairedAt":"2026-12-01T10:00:00Z","path":"auto","port":47621}]"#.utf8).write(to: file)
        let vault = MemoryTokenVault()
        vault.setToken("token", for: "mac1")
        vault.setToken("ticket", for: "mac1#relay")
        let store = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(store.computers.map(\.id), ["mac1"])
        XCTAssertEqual(try store.token(for: "mac1"), "token")
        XCTAssertEqual(try store.relayTicket(for: "mac1"), "ticket")
        XCTAssertEqual(try store.signer(for: "mac1").rawRepresentation, try store.signer(for: "mac1").rawRepresentation)
    }
}

extension ComputerStoreTests {
    @MainActor
    func testBrokenExplicitKeyCannotUseRelay() throws {
        let data = Data(repeating: 3, count: 32)
        let route = RelayRoute(url: URL(string: "https://relay.example.com")!, key: Tunnel.encodeKey(data), kid: Tunnel.keyID(data))
        var row = Computer(id: "m", name: "Mac", hosts: [], port: 47621, relay: route)
        row.key = "broken"
        XCTAssertNil(row.hostKey)
    }
}
