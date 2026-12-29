import Foundation

import ClubmateProtocol

final class KeptStore {
    static let name = "kept.db"
    private static let schema = """
    CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT NOT NULL) WITHOUT ROWID;
    CREATE TABLE drafts(
        key TEXT PRIMARY KEY, computer TEXT NOT NULL,
        ref BLOB NOT NULL, value BLOB NOT NULL, at REAL NOT NULL
    ) WITHOUT ROWID;
    CREATE TABLE queue(
        seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE,
        computer TEXT NOT NULL, body BLOB NOT NULL
    );
    CREATE TABLE places(
        id TEXT NOT NULL, computer TEXT NOT NULL, workspace TEXT NOT NULL,
        body BLOB NOT NULL, at REAL NOT NULL, PRIMARY KEY(id, computer, workspace)
    ) WITHOUT ROWID;
    CREATE TABLE locals(key TEXT PRIMARY KEY, computer TEXT NOT NULL, value BLOB NOT NULL) WITHOUT ROWID;
    CREATE TABLE legacy(
        seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE,
        computer TEXT NOT NULL, body BLOB
    );
    """

    let setAside: URL?
    private let db: Database

    init(folder: URL, now: Date) throws {
        let file = folder.appending(path: Self.name)
        func open() throws -> Database {
            let db = try Database(file, version: 1, schema: Self.schema, synchronous: "FULL")
            guard try db.isWhole() else {
                db.close()
                throw DatabaseError(code: DatabaseError.damaged, message: "kept.db is damaged")
            }
            return db
        }
        do {
            db = try open()
            setAside = nil
        } catch let error as DatabaseError where error.isDamage {
            setAside = try StorageFiles.setAside(file, now: now)
            db = try open()
        }
    }

    private static func read<T: Decodable>(_ row: Row, _ column: Int32 = 0) -> T? {
        try? StorageCoding.value(row.blob(column))
    }

    func draft(_ ref: ScreenRef) throws -> JSONValue? {
        try db.rows("SELECT value FROM drafts WHERE key=?", .text(ref.key)) { Self.read($0) }.first ?? nil
    }

    func drafts(of computer: String, retiredOnly: Bool = false) throws -> [ActionDraft] {
        let archived = retiredOnly ? " AND substr(key,1,1)<>'['" : ""
        return try db.rows("SELECT ref, value FROM drafts WHERE computer=?" + archived + " ORDER BY at", .text(computer)) { row -> ActionDraft? in
            guard let ref: ScreenRef = Self.read(row), let value: JSONValue = Self.read(row, 1) else { return nil }
            return ActionDraft(ref: ref, value: value)
        }.compactMap(\.self)
    }

    func queued() throws -> [QueuedAction] {
        try db.rows("SELECT body FROM queue ORDER BY seq") { Self.read($0) }.compactMap(\.self)
    }

    func unreadable(of computer: String) throws -> Int {
        let drafts = try db.rows("SELECT ref, value FROM drafts WHERE computer=?", .text(computer)) { (Self.read($0) as ScreenRef?) == nil || (Self.read($0, 1) as JSONValue?) == nil }
        let queue = try db.rows("SELECT body FROM queue WHERE computer=?", .text(computer)) { (Self.read($0) as QueuedAction?) == nil }
        let legacy = try db.rows("SELECT body FROM legacy WHERE computer=? AND body IS NOT NULL", .text(computer)) { (Self.read($0) as LegacyEntry?) == nil }
        return (drafts + queue + legacy).count { $0 }
    }

    func write(drafts: [ScreenRef: JSONValue?], queue: [QueuedAction], unqueue: [String], older: [LegacyEntry] = [], now: Date) throws {
        try db.transaction {
            try add(older)
            for (ref, value) in drafts {
                if let value {
                    try db.run(
                        "INSERT INTO drafts(key, computer, ref, value, at) VALUES(?, ?, ?, ?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, at=excluded.at",
                        .text(ref.key), .text(ref.workspace.computer), .blob(try StorageCoding.data(ref)), .blob(try StorageCoding.data(value)), .real(now.timeIntervalSince1970)
                    )
                } else {
                    try db.run("DELETE FROM drafts WHERE key=?", .text(ref.key))
                }
            }
            for id in unqueue { try db.run("DELETE FROM queue WHERE id=?", .text(id)) }
            for action in queue {
                try db.run(
                    "INSERT INTO queue(id, computer, body) VALUES(?, ?, ?) ON CONFLICT(id) DO UPDATE SET body=excluded.body",
                    .text(action.id), .text(action.computer), .blob(try StorageCoding.data(action))
                )
            }
        }
    }

    func place(_ window: String, _ workspace: WorkspaceRef) throws -> WindowPlace? {
        try db.rows("SELECT body FROM places WHERE id=? AND computer=? AND workspace=?", .text(window), .text(workspace.computer), .text(workspace.workspace)) { Self.read($0) }.first ?? nil
    }

    func lastPlace(_ window: String) throws -> WindowPlace? {
        try db.rows("SELECT body FROM places WHERE id=? ORDER BY at DESC LIMIT 1", .text(window)) { Self.read($0) }.first ?? nil
    }

    func write(_ place: WindowPlace, window: String, now: Date) throws {
        try db.run(
            "INSERT INTO places(id, computer, workspace, body, at) VALUES(?, ?, ?, ?, ?) ON CONFLICT(id, computer, workspace) DO UPDATE SET body=excluded.body, at=excluded.at",
            .text(window), .text(place.workspace.computer), .text(place.workspace.workspace), .blob(try StorageCoding.data(place)), .real(now.timeIntervalSince1970)
        )
    }

    func dropPlaces(window: String) throws {
        try db.run("DELETE FROM places WHERE id=?", .text(window))
    }

    func local(_ ref: ScreenRef) throws -> JSONValue? {
        try db.rows("SELECT value FROM locals WHERE key=?", .text(ref.key)) { Self.read($0) }.first ?? nil
    }

    func write(local value: JSONValue, of ref: ScreenRef) throws {
        try db.run(
            "INSERT INTO locals(key, computer, value) VALUES(?, ?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
            .text(ref.key), .text(ref.workspace.computer), .blob(try StorageCoding.data(value))
        )
    }

    func legacy() throws -> [LegacyEntry] {
        try db.rows("SELECT body FROM legacy WHERE body IS NOT NULL ORDER BY seq") { Self.read($0) }.compactMap(\.self)
    }

    func importLegacy(_ entries: [LegacyEntry], once mark: String?) throws {
        try db.transaction {
            if let mark {
                guard try !has(mark) else { return }
                try db.run("INSERT INTO meta(key, value) VALUES(?, '1')", .text(mark))
            }
            try add(entries)
        }
    }

    private func add(_ entries: [LegacyEntry]) throws {
        for entry in entries {
            try db.run(
                "INSERT INTO legacy(id, computer, body) VALUES(?, ?, ?) ON CONFLICT(id) DO NOTHING",
                .text(entry.id), .text(entry.computer), .blob(try StorageCoding.data(entry))
            )
        }
    }

    /// False when the entry is not there any more.
    func write(_ entry: LegacyEntry) throws -> Bool {
        try !db.rows("UPDATE legacy SET body=? WHERE id=? AND body IS NOT NULL RETURNING seq", .blob(try StorageCoding.data(entry)), .text(entry.id)) { $0.int(0) }.isEmpty
    }

    func dismissedLegacyIDs() throws -> [String] {
        try db.rows("SELECT id FROM legacy WHERE body IS NULL") { $0.text(0) }
    }

    func dismissLegacy(_ id: String) throws {
        try db.run("UPDATE legacy SET body=NULL WHERE id=?", .text(id))
    }

    func has(_ mark: String) throws -> Bool {
        try !db.rows("SELECT 1 FROM meta WHERE key=?", .text(mark)) { $0.int(0) }.isEmpty
    }

    func set(_ mark: String) throws {
        try db.run("INSERT OR IGNORE INTO meta(key, value) VALUES(?, '1')", .text(mark))
    }

    func forget(computer: String) throws {
        try db.transaction {
            for table in ["drafts", "queue", "places", "locals"] {
                try db.run("DELETE FROM \(table) WHERE computer=?", .text(computer))
            }
            try db.run("UPDATE legacy SET body=NULL WHERE computer=?", .text(computer))
        }
    }
}

/// Only the local Mac shell advances this record. The plain "computer" file
/// is a compatibility copy. After interruption this transaction wins.
public struct LocalHistory: Codable, Sendable, Equatable {
    public internal(set) var active: String?
    public internal(set) var references = LocalReferences()
    public internal(set) var retiredRequests: Set<String> = []
    public internal(set) var revision = UUID()
}

extension KeptStore {
    func history() throws -> LocalHistory? {
        try db.rows("SELECT value FROM meta WHERE key='local-history'") {
            try StorageCoding.value(Data($0.text(0).utf8)) as LocalHistory
        }.first
    }

    func advance(_ next: LocalHistory, retiring previous: String?, expected: UUID?) throws {
        try db.transaction {
            guard try history()?.revision == expected else { throw StorageError.changed }
            if let previous {
                // ScreenRef.key always starts with '['. Preserve the original ref
                // for unsent, but do not preload this draft on a returning id.
                try db.run("""
                    UPDATE drafts SET key=? || key
                    WHERE computer=? AND substr(key,1,1)='['
                    """, .text(next.revision.uuidString), .text(previous))
            }
            let json = String(decoding: try StorageCoding.data(next), as: UTF8.self)
            try db.run("INSERT OR REPLACE INTO meta(key,value) VALUES('local-history',?)", .text(json))
        }
    }
}
