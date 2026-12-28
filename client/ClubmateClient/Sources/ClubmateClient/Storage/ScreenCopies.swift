import Foundation

final class ScreenCopies {
    static let name = "screens.db"
    private static let longLog: Int64 = 128
    private static let schema = """
    CREATE TABLE screens(
        key TEXT PRIMARY KEY, computer TEXT NOT NULL, workspace TEXT NOT NULL,
        epoch TEXT NOT NULL, base INTEGER NOT NULL, rev INTEGER NOT NULL,
        at REAL NOT NULL, used REAL NOT NULL,
        body BLOB NOT NULL, log INTEGER NOT NULL DEFAULT 0, logs INTEGER NOT NULL DEFAULT 0
    ) WITHOUT ROWID;
    CREATE INDEX screens_used ON screens(computer, workspace, used);
    CREATE TABLE frames(
        key TEXT NOT NULL REFERENCES screens(key) ON DELETE CASCADE,
        rev INTEGER NOT NULL, frame BLOB NOT NULL, PRIMARY KEY(key, rev)
    ) WITHOUT ROWID;
    """

    private struct Head {
        var epoch: String
        var base: Int64
        var rev: Int64
        var at: Date
        var log: Int64
        var logs: Int64
        var size: Int64
    }

    private let file: URL
    private let limit: Int64
    private let fold: FrameFold
    private var db: Database

    init(folder: URL, limit: Int64, fold: @escaping FrameFold) throws {
        file = folder.appending(path: Self.name)
        self.limit = limit
        self.fold = fold
        db = try Self.open(file)
    }

    private static func open(_ file: URL) throws -> Database {
        func make() throws -> Database { try Database(file, version: 1, schema: schema, synchronous: "NORMAL") }
        do {
            return try make()
        } catch let error as DatabaseError where error.isDamage {
            try remove(file)
            return try make()
        }
    }

    static func remove(_ file: URL) throws {
        for part in StorageFiles.parts(of: file) where FileManager.default.fileExists(atPath: part.path) {
            try FileManager.default.removeItem(at: part)
        }
    }

    private func healing<T>(_ body: () throws -> T) throws -> T {
        do {
            return try body()
        } catch let error as DatabaseError where error.isDamage {
            db.close()
            try Self.remove(file)
            db = try Self.open(file)
            return try body()
        }
    }

    func read(_ ref: ScreenRef, now: Date) throws -> StoredScreen? {
        try healing {
            try db.transaction {
                try read(ref.key, now: now)
            }
        }
    }

    private func read(_ key: String, now: Date) throws -> StoredScreen? {
        guard let head = try head(key) else { return nil }
        try db.run("UPDATE screens SET used=? WHERE key=?", .real(now.timeIntervalSince1970), .text(key))
        return try folded(key, head)
    }

    // Existing keys are JSON arrays of computer, workspace, route, then sorted
    // name/value pairs. Restrict the search to that route before decoding keys.
    func documentCopy(_ ref: ScreenRef, now: Date) throws -> (screen: StoredScreen, exact: Bool)? {
        guard ref.route == "docs.doc", ref.params["path"] != nil else { return nil }
        let prefix = ScreenRef(workspace: ref.workspace, route: ref.route).key.dropLast()
        let exact = ref.key
        var base = ref
        base.params["anchor"] = nil
        let plain = base.key
        return try healing {
            try db.transaction {
                // The next byte after the comma in the binary key order is a dash.
                let keys = try db.rows("SELECT key FROM screens WHERE key>=? AND key<? ORDER BY at DESC, key=? DESC",
                                       .text(prefix + ","), .text(prefix + "-"), .text(exact)) { $0.text(0) }
                for key in keys {
                    let same = key.utf8.elementsEqual(exact.utf8)
                    if !same && !key.utf8.elementsEqual(plain.utf8) {
                        guard let parts = try? StorageCoding.value(Data(key.utf8)) as [String],
                              parts.count == 5 + base.params.count * 2,
                              let index = stride(from: 3, to: parts.count, by: 2).first(where: { parts[$0] == "anchor" }) else { continue }
                        var candidate = base
                        candidate.params["anchor"] = parts[index + 1]
                        guard candidate.key.utf8.elementsEqual(key.utf8) else { continue }
                    }
                    if let screen = try read(key, now: now) { return (screen, same) }
                }
                return nil
            }
        }
    }

    func keep(_ screen: StoredScreen, for ref: ScreenRef, now: Date) throws {
        try healing {
            try db.transaction {
                if let head = try head(ref.key), head.epoch == screen.epoch ? screen.rev < head.rev : screen.at < head.at { return }
                try put(screen, ref, now: now)
                try trim(ref.workspace, keeping: ref.key)
            }
        }
    }

    func apply(_ frames: [StorageChange.Frame], now: Date) throws {
        guard !frames.isEmpty else { return }
        try healing {
            try db.transaction {
                for frame in frames { try append(frame, now: now) }
                for workspace in Set(frames.map(\.ref.workspace)) { try trim(workspace, keeping: nil) }
            }
        }
    }

    func forget(computer: String) throws {
        try healing { try db.run("DELETE FROM screens WHERE computer=?", .text(computer)) }
    }

    func size(of workspace: WorkspaceRef) throws -> Int64 {
        try healing { try total(workspace) }
    }

    private func append(_ frame: StorageChange.Frame, now: Date) throws {
        let key = frame.ref.key
        guard let head = try head(key), head.epoch == frame.epoch, head.rev == frame.base, frame.rev > head.rev else { return }
        let body = try StorageCoding.data(frame)
        try db.run("INSERT INTO frames(key, rev, frame) VALUES(?, ?, ?)", .text(key), .int(frame.rev), .blob(body))
        try db.run("UPDATE screens SET rev=?, at=?, used=?, log=log+1, logs=logs+? WHERE key=?", .int(frame.rev), .real(now.timeIntervalSince1970), .real(now.timeIntervalSince1970), .int(Int64(body.count)), .text(key))
        guard head.log + 1 >= Self.longLog || head.logs + Int64(body.count) > max(head.size, StorageLimits.smallLog) else { return }
        guard let next = try self.head(key), let whole = try folded(key, next) else { return }
        try db.run("UPDATE screens SET base=?, rev=?, at=?, body=?, log=0, logs=0 WHERE key=?", .int(whole.rev), .int(whole.rev), .real(whole.at.timeIntervalSince1970), .blob(try StorageCoding.data(whole.body)), .text(key))
        try db.run("DELETE FROM frames WHERE key=?", .text(key))
    }

    private func put(_ screen: StoredScreen, _ ref: ScreenRef, now: Date) throws {
        try db.run("DELETE FROM screens WHERE key=?", .text(ref.key))
        try db.run(
            "INSERT INTO screens(key, computer, workspace, epoch, base, rev, at, used, body) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)",
            .text(ref.key), .text(ref.workspace.computer), .text(ref.workspace.workspace), .text(screen.epoch), .int(screen.rev), .int(screen.rev),
            .real(screen.at.timeIntervalSince1970), .real(now.timeIntervalSince1970), .blob(try StorageCoding.data(screen.body))
        )
    }

    private func head(_ key: String) throws -> Head? {
        try db.rows("SELECT epoch, base, rev, at, log, logs, length(body) FROM screens WHERE key=?", .text(key)) {
            Head(epoch: $0.text(0), base: $0.int(1), rev: $0.int(2), at: Date(timeIntervalSince1970: $0.real(3)), log: $0.int(4), logs: $0.int(5), size: $0.int(6))
        }.first
    }

    private func folded(_ key: String, _ head: Head) throws -> StoredScreen? {
        guard let body = try db.rows("SELECT body FROM screens WHERE key=?", .text(key), read: { $0.blob(0) }).first else { return nil }
        do {
            let base = StoredScreen(body: try StorageCoding.value(body), epoch: head.epoch, rev: head.base, at: head.at)
            guard head.log > 0 else { return base }
            let frames = try db.rows("SELECT frame FROM frames WHERE key=? ORDER BY rev", .text(key)) { try StorageCoding.value($0.blob(0)) as StorageChange.Frame }
            var whole = try fold(base, frames)
            (whole.epoch, whole.rev, whole.at) = (head.epoch, head.rev, head.at)
            return whole
        } catch let error as DatabaseError {
            throw error
        } catch {
            try db.run("DELETE FROM screens WHERE key=?", .text(key))
            return nil
        }
    }

    private func total(_ workspace: WorkspaceRef) throws -> Int64 {
        try db.rows("SELECT coalesce(sum(length(body) + logs), 0) FROM screens WHERE computer=? AND workspace=?", .text(workspace.computer), .text(workspace.workspace)) { $0.int(0) }.first ?? 0
    }

    private func trim(_ workspace: WorkspaceRef, keeping key: String?) throws {
        var over = try total(workspace) - limit
        guard over > 0 else { return }
        let oldest = try db.rows("SELECT key, length(body) + logs FROM screens WHERE computer=? AND workspace=? ORDER BY used", .text(workspace.computer), .text(workspace.workspace)) { ($0.text(0), $0.int(1)) }
        for (old, size) in oldest where old != key && over > 0 {
            try db.run("DELETE FROM screens WHERE key=?", .text(old))
            over -= size
        }
    }
}
