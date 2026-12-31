import Foundation

import ClubmateClient
import ClubmateProtocol

public struct NotSaved: Error, Equatable, LocalizedError {
    static let text = "This device could not save it"

    public init() {}

    public var errorDescription: String? { Self.text }
}

/// Imported reports continue to own their original files, independently of new drafts.
@MainActor
public final class PreviousQueue {
    private let file: URL?
    private let reports: URL?
    private var saved: [String: JSONValue]?
    public var old: [JSONValue] { items.filter(LegacyImport.moves) }
    private var items: [JSONValue] { saved?["items"]?.arrayValue ?? [] }

    public init(file: URL?, reports: URL?) {
        self.file = file
        self.reports = reports
        _ = open()
    }

    public func open() -> Bool {
        guard saved == nil, let file else { return true }
        do {
            saved = try JSONDecoder().decode([String: JSONValue].self, from: Data(contentsOf: file))
        } catch let error as CocoaError where error.code == .fileReadNoSuchFile {
            saved = [:]
        } catch is DecodingError {
            let aside = file.deletingLastPathComponent().appending(path: "queue-unread-" + UUID().uuidString + ".json")
            guard (try? FileManager.default.moveItem(at: file, to: aside)) != nil else { return false }
            saved = [:]
        } catch { return false }
        return true
    }

    public func imported(_ entries: [JSONValue]) throws {
        try remove(discardFiles: false) { entries.contains($0) }
    }

    public func forget(computer: String, since paired: Date?) throws {
        try remove(discardFiles: true) { LegacyImport.isGone($0, computer, since: paired) }
    }

    public func attachment(_ name: String, of entry: LegacyEntry) -> URL? {
        guard entry.reportFiles?.contains(name) == true, let folder = reportFolder(entry.id) else { return nil }
        var url = folder
        for part in name.components(separatedBy: "/") {
            guard Self.valid(part) else { return nil }
            url.appendPathComponent(part)
            guard (try? url.resourceValues(forKeys: [.isSymbolicLinkKey]).isSymbolicLink) == false else { return nil }
        }
        guard (try? url.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile) == true else { return nil }
        return url
    }

    private static func valid(_ part: String) -> Bool {
        !part.isEmpty && part != "." && part != ".." && !part.contains("/") && !part.utf8.contains(0)
    }

    private func reportFolder(_ id: String) -> URL? {
        guard let reports, Self.valid(id) else { return nil }
        let folder = reports.appendingPathComponent(id)
        guard (try? folder.resourceValues(forKeys: [.isSymbolicLinkKey]).isSymbolicLink) == false else { return nil }
        return folder
    }

    public func dismiss(_ entry: LegacyEntry, from before: BeforeUpdate) async throws {
        try await before.dismiss(entry.id)
        if entry.reportFiles != nil { discard(entry.id) }
    }

    /// Retry after a stop between the database commit and file removal.
    public func cleanDismissed(in storage: Storage) async throws {
        guard let reports, FileManager.default.fileExists(atPath: reports.path) else { return }
        for id in try await storage.dismissedLegacyIDs() { discard(id) }
    }

    private func discard(_ id: String) {
        guard !items.contains(where: { $0["id"]?.stringValue == id }), let folder = reportFolder(id) else { return }
        try? FileManager.default.removeItem(at: folder)
    }

    private func remove(discardFiles: Bool, _ matches: (JSONValue) -> Bool) throws {
        guard let file else { return }
        guard open(), var next = saved else { throw NotSaved() }
        let removed = items.filter(matches)
        let left = items.filter { !matches($0) }
        guard !removed.isEmpty else { return }
        next["items"] = .array(left)
        try JSONEncoder().encode(next).write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        saved = next
        guard discardFiles else { return }
        for item in removed where item["kind"]?.stringValue == "report" {
            if let id = item["id"]?.stringValue { discard(id) }
        }
    }
}

extension JSONValue {
    func overlaid(_ changes: JSONValue?) -> JSONValue {
        guard case .object(var fields) = self, let changes = changes?.objectValue else { return self }
        fields.merge(changes) { $1 }
        return .object(fields)
    }
}

public enum ServerReason {
    public static let stale = "stale"
    public static let answered = "answered"
    public static let unknown = "unknown"
    public static let refused = "refused"
    public static let invalidParams = "invalid_params"
    public static let notAllowed = "not_allowed"

    static func drops(_ code: String) -> Bool {
        [stale, answered, unknown].contains(code)
    }

    static func final(_ code: String) -> Bool {
        drops(code) || [refused, invalidParams, notAllowed].contains(code)
    }
}

extension String {
    var nilIfEmpty: String? {
        isEmpty ? nil : self
    }
}
