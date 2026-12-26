import Foundation
import Observation

import ClubmateProtocol

@MainActor
@Observable
public final class BeforeUpdate {
    static let shownMark = "legacyShown"
    private static let command = "command.run"

    public private(set) var entries: [LegacyEntry]
    public private(set) var opensByItself: Bool
    public private(set) var sending: Set<String> = []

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

    public func canSend(_ entry: LegacyEntry) -> Bool {
        entry.kind == .action && !entry.sent && !sending.contains(entry.id)
    }

    public func dismiss(_ id: String) async throws {
        guard !sending.contains(id) else { return }
        try await storage.dismissLegacy(id)
        entries.removeAll { $0.id == id }
    }

    public func forgotten(computer: String) {
        entries.removeAll { $0.computer == computer }
    }

    public func send(_ id: String, over channel: any CoreChannel) async throws {
        guard var entry = entries.first(where: { $0.id == id }), canSend(entry), let command = entry.command else { return }
        sending.insert(id)
        defer { sending.remove(id) }
        // The person said yes to a send over the newer value.
        if entry.changed == true, case .object(var args)? = entry.args {
            args["seen"] = nil
            entry.args = .object(args)
        }
        entry.sent = true
        entry.message = nil
        // A row that is gone from the disk was forgotten: nothing of it goes out.
        guard try await storage.write(entry) else { return entries.removeAll { $0.id == id } }
        put(entry)
        do {
            _ = try await channel.call(Self.command, .object([
                "id": .string(command), "workspaceId": .string(entry.workspace),
                "args": entry.args ?? .object([:]), "requestId": .string(UUID().uuidString),
            ]))
        } catch {
            guard let message = OutboxRules.notRun(error) else { return }
            entry.sent = false
            entry.message = message.isEmpty ? nil : message
            entry.changed = OutboxRules.isStale(error) ? true : entry.changed
            put(entry)
            _ = try await storage.write(entry)
            return
        }
        entries.removeAll { $0.id == id }
        try await storage.dismissLegacy(id)
    }

    private func put(_ entry: LegacyEntry) {
        guard let index = entries.firstIndex(where: { $0.id == entry.id }) else { return }
        entries[index] = entry
    }
}
