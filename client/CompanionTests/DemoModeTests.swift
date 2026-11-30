import Foundation
import Security
import XCTest

import CompanionKit

@testable import Companion

@MainActor
final class DemoModeTests: XCTestCase {
    func testDemoLeavesTheRealStateAsItWas() async throws {
        let support = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString, directoryHint: .isDirectory)
        defer { try? FileManager.default.removeItem(at: support) }
        let real = support.appending(path: "Companion", directoryHint: .isDirectory)
        for (path, text) in [("computers.json", "[]"), ("queue.json", "[]"), ("lists/mac-real.json", "{}"), ("reports/r1/report.txt", "real")] {
            let file = real.appending(path: path)
            try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
            try Data(text.utf8).write(to: file)
        }
        let files = try snapshot(real)
        let tokens = keychainAccounts()
        let cursors = UserDefaults.standard.dictionaryRepresentation().keys.filter { $0.hasPrefix("companion.cursor.") }.sorted()

        let demo = DemoMode(support: support, device: DeviceIdentity(id: "device-test", name: "Test", model: "iPhone"))
        await demo.enter()
        let session = try XCTUnwrap(demo.session)
        try await waitUntil { session.model.connection(FixtureMac.studio.id)?.state == .online }
        XCTAssertTrue(FileManager.default.fileExists(atPath: session.folder.appending(path: "computers.json").path()))
        XCTAssertEqual(session.folder.deletingLastPathComponent().standardizedFileURL, demo.folder.standardizedFileURL)
        XCTAssertEqual(session.model.policy, .tailnet)
        demo.exit()

        XCTAssertNil(demo.session)
        XCTAssertEqual(try snapshot(real), files)
        XCTAssertEqual(keychainAccounts(), tokens)
        XCTAssertEqual(UserDefaults.standard.dictionaryRepresentation().keys.filter { $0.hasPrefix("companion.cursor.") }.sorted(), cursors)
        XCTAssertFalse(FileManager.default.fileExists(atPath: demo.folder.path()))
        XCTAssertNil(UserDefaults(suiteName: DemoMode.suite)?.object(forKey: "companion.cursor." + FixtureMac.studio.id))
    }

    private func snapshot(_ folder: URL) throws -> [String: Data] {
        var out: [String: Data] = [:]
        let base = folder.standardizedFileURL.path()
        guard let files = FileManager.default.enumerator(at: folder, includingPropertiesForKeys: nil) else { return out }
        for case let url as URL in files {
            guard !url.hasDirectoryPath else { continue }
            out[String(url.standardizedFileURL.path().dropFirst(base.count))] = try Data(contentsOf: url)
        }
        return out
    }

    private func keychainAccounts() -> [String] {
        let query: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: KeychainTokenVault.service, kSecReturnAttributes as String: true, kSecMatchLimit as String: kSecMatchLimitAll]
        var items: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &items) == errSecSuccess, let rows = items as? [[String: Any]] else { return [] }
        return rows.compactMap { $0[kSecAttrAccount as String] as? String }.sorted()
    }

    private func waitUntil(_ condition: () -> Bool) async throws {
        let scale = Double(ProcessInfo.processInfo.environment["TEST_TIMEOUT_SCALE"] ?? "").flatMap { $0 > 0 ? $0 : nil } ?? 3
        let deadline = ContinuousClock.now + .seconds(5 * scale)
        while !condition() {
            guard ContinuousClock.now < deadline else { throw CancellationError() }
            try await Task.sleep(for: .milliseconds(10))
        }
    }
}
