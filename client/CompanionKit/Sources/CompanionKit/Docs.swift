import Foundation
import Observation
import ClubmateProtocol

public enum DocLink {
    // The renderer resolves relative links against the source file on the Mac.
    // Keep the full path and never fall back from a board to a workspace file.
    public static func saved(_ link: String, source: [String: String], grants: [String: JSONValue]?) -> Destination? {
        let (path, anchor) = split(link)
        guard path.hasPrefix("/") else { return nil }
        var params = ["path": path]
        if let anchor, !anchor.isEmpty { params["anchor"] = anchor }
        if let sourceGrant = source["grant"] {
            guard let grant = source["path"] == path ? sourceGrant : grants?[path]?.stringValue, !grant.isEmpty else { return nil }
            params["grant"] = grant
        }
        return .screen(route: ScreenRoute.doc, params: params)
    }

    public static func split(_ link: String) -> (path: String, anchor: String?) {
        guard let hash = link.lastIndex(of: "#"), [".md", ".markdown", ".mmd", ".html", ".htm"].contains(where: { link[..<hash].lowercased().hasSuffix($0) }) else { return (link, nil) }
        return (String(link[..<hash]), String(link[link.index(after: hash)...]))
    }
}

extension DocEntry: SyncedItem {
    public static let field = "docs"
}

public struct DocsList: Decodable, Sendable {
    public let docs: [DocEntry]
    public let truncated: Bool
    public let etag: String?
    public let unchanged: Bool

    private enum CodingKeys: String, CodingKey {
        case docs, truncated, etag, unchanged
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        docs = try c.decodeIfPresent([DocEntry].self, forKey: .docs) ?? []
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
        etag = try c.decodeIfPresent(String.self, forKey: .etag)
        unchanged = try c.decodeIfPresent(Bool.self, forKey: .unchanged) ?? false
    }
}

@MainActor
@Observable
public final class DocsListStore {
    public let workspace: String
    public let session: String?
    @ObservationIgnored private var list = SyncedList<DocEntry>()
    public private(set) var docs: [DocEntry] = []
    public private(set) var truncated = false
    public private(set) var loaded = false
    public private(set) var error: String?
    @ObservationIgnored public private(set) var syncedAt: Date?

    @ObservationIgnored private weak var runner: (any CommandRunner)?
    @ObservationIgnored private let cache: ListCache
    @ObservationIgnored private let key: ListCache.Key
    @ObservationIgnored private var etag: String?
    @ObservationIgnored private let saves = SaveThrottle()
    @ObservationIgnored private var inflight = false
    @ObservationIgnored private var again = false
    @ObservationIgnored private let offMain = OffMain()

    public init(workspace: String, session: String?, runner: any CommandRunner, cache: ListCache = ListCache(dir: nil), computer: String = "") {
        self.workspace = workspace
        self.session = session
        self.runner = runner
        self.cache = cache
        key = ListCache.Key(computer: computer, workspace: workspace, collection: "docs", scope: session ?? "")
        if let saved = cache.load(key, as: Snapshot.self), let rows = saved.list["docs"]?.arrayValue, let list = try? SyncedList<DocEntry>(rows: rows, cursor: saved.list["cursor"]?.stringValue) {
            self.list = list
            docs = list.items
            truncated = saved.list["truncated"]?.boolValue ?? false
            etag = saved.list["etag"]?.stringValue
            syncedAt = saved.at
            loaded = true
        }
    }

    public func ageLine(now: Date = .now) -> String? {
        ListCache.ageLine(syncedAt: syncedAt, error: error, empty: docs.isEmpty, now: now)
    }

    public func matching(_ query: String) -> [DocEntry] {
        let query = query.trimmingCharacters(in: .whitespaces)
        guard !query.isEmpty else { return docs }
        return docs.filter { $0.rel.localizedCaseInsensitiveContains(query) }
    }

    public func handle(_ signal: ConnectionSignal) {
        switch signal {
        case .online:
            Task { await refresh() }
        case .event(let event) where event.topic == Topic.docsChanged || (event.topic == Topic.agentsChanged && event.payload["kind"]?.stringValue != "resolved"):
            let target = event.payload["workspace"]?.stringValue ?? event.workspace
            guard target.isEmpty || target == workspace else { return }
            Task { await refresh() }
        case .event:
            break
        }
    }

    public func refresh() async {
        guard !inflight else {
            again = true
            return
        }
        inflight = true
        defer { inflight = false }
        repeat {
            again = false
            await load()
        } while again
    }

    private func load() async {
        guard let runner else { return }
        do {
            var args: [String: JSONValue] = ["since": .string(list.cursor ?? "")]
            if let session { args["session"] = .string(session) }
            if let etag { args["ifNoneMatch"] = .string(etag) }
            let reply = try await runner.command(DocsCommand.list, workspace: workspace, args: .object(args))
            let base = list
            let applied = try await offMain.run("docs") { () throws -> Applied? in
                var list = base
                if SyncedList<DocEntry>.synced(reply) {
                    try list.apply(reply)
                    return Applied(list: list, truncated: reply["truncated"]?.boolValue ?? false, etag: nil)
                }
                let legacy = try reply.decode(DocsList.self)
                if legacy.unchanged { return nil }
                try list.replace(reply["docs"]?.arrayValue ?? [])
                return Applied(list: list, truncated: legacy.truncated, etag: legacy.etag)
            }
            if let applied {
                list = applied.list
                set(\.truncated, applied.truncated)
                etag = applied.etag
            }
            set(\.docs, list.items)
            syncedAt = .now
            set(\.error, nil)
            saves.request { [weak self] in
                guard let self, let at = self.syncedAt else { return }
                var saved: [String: JSONValue] = ["docs": .array(self.list.rows), "truncated": .bool(self.truncated)]
                if let cursor = self.list.cursor { saved["cursor"] = .string(cursor) }
                if let etag = self.etag { saved["etag"] = .string(etag) }
                self.cache.store(Snapshot(list: .object(saved), at: at), self.key)
            }
        } catch {
            set(\.error, (error as? RemoteError)?.message ?? error.localizedDescription)
        }
        set(\.loaded, true)
    }

    private func set<T: Equatable>(_ key: ReferenceWritableKeyPath<DocsListStore, T>, _ value: T) {
        if self[keyPath: key] != value { self[keyPath: key] = value }
    }

    private struct Applied: Sendable {
        let list: SyncedList<DocEntry>
        let truncated: Bool
        let etag: String?
    }

    private struct Snapshot: Codable, Sendable {
        let list: JSONValue
        let at: Date
    }
}
