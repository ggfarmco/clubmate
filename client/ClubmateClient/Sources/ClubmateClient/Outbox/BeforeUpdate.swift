import Foundation
import Observation

import ClubmateProtocol

@MainActor
@Observable
public final class BeforeUpdate {
    static let shownMark = "legacyShown"

    public private(set) var entries: [LegacyEntry]
    public private(set) var opensByItself: Bool

    @ObservationIgnored private let storage: Storage

    /// `isHeld` names the computers that are being forgotten: what they left is removed soon and does not show.
    public static func open(_ storage: Storage, isHeld: @MainActor (String) -> Bool = { _ in false }) async throws -> BeforeUpdate {
        let entries = try await storage.legacy().filter { !isHeld($0.computer) }
        let shown = try await storage.has(shownMark)
        return BeforeUpdate(storage: storage, entries: entries, opensByItself: !shown && entries.contains { $0.kind != .older })
    }

    private init(storage: Storage, entries: [LegacyEntry], opensByItself: Bool) {
        self.storage = storage
        self.entries = entries
        self.opensByItself = opensByItself
    }

    public func shown() async throws {
        guard opensByItself else { return }
        opensByItself = false
        try await storage.set(Self.shownMark)
    }

    public func dismiss(_ id: String) async throws {
        try await storage.dismissLegacy(id)
        entries.removeAll { $0.id == id }
    }

    public func forgotten(computer: String) {
        entries.removeAll { $0.computer == computer }
    }
}
