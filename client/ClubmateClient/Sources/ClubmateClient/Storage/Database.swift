import Foundation
import SQLite3

struct DatabaseError: Error, Equatable {
    static let damaged = SQLITE_CORRUPT

    var code: Int32
    var message: String

    var isDamage: Bool {
        [SQLITE_CORRUPT, SQLITE_NOTADB].contains(code & 0xFF)
    }
}

enum Cell {
    case int(Int64)
    case real(Double)
    case text(String)
    case blob(Data)
}

struct Row {
    fileprivate let statement: OpaquePointer

    func int(_ column: Int32) -> Int64 {
        sqlite3_column_int64(statement, column)
    }

    func real(_ column: Int32) -> Double {
        sqlite3_column_double(statement, column)
    }

    func text(_ column: Int32) -> String {
        sqlite3_column_text(statement, column).map { String(cString: $0) } ?? ""
    }

    func blob(_ column: Int32) -> Data {
        guard let bytes = sqlite3_column_blob(statement, column) else { return Data() }
        return Data(bytes: bytes, count: Int(sqlite3_column_bytes(statement, column)))
    }
}

final class Database {
    private static let transient = unsafeBitCast(-1, to: sqlite3_destructor_type.self)
    private static let busyMilliseconds: Int32 = 5000

    private var handle: OpaquePointer?
    private var statements: [String: OpaquePointer] = [:]

    init(_ file: URL, version: Int64, schema: String, synchronous: String) throws {
        var flags = SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_FULLMUTEX
        #if os(iOS)
        flags |= SQLITE_OPEN_FILEPROTECTION_COMPLETEUNTILFIRSTUSERAUTHENTICATION
        #endif
        do {
            try check(sqlite3_open_v2(file.path, &handle, flags, nil))
            sqlite3_busy_timeout(handle, Self.busyMilliseconds)
            try run("PRAGMA journal_mode=WAL")
            try run("PRAGMA synchronous=\(synchronous)")
            try run("PRAGMA foreign_keys=ON")
            let found = try rows("PRAGMA user_version") { $0.int(0) }.first ?? 0
            guard found <= version else { throw DatabaseError(code: SQLITE_NOTADB, message: "made by a newer Clubmate") }
            guard found < version else { return }
            try transaction {
                try script(schema)
                try run("PRAGMA user_version=\(version)")
            }
        } catch {
            close()
            throw error
        }
    }

    deinit {
        close()
    }

    func close() {
        statements.values.forEach { sqlite3_finalize($0) }
        statements = [:]
        sqlite3_close_v2(handle)
        handle = nil
    }

    func isWhole() throws -> Bool {
        try rows("PRAGMA quick_check(1)") { $0.text(0) } == ["ok"]
    }

    func transaction<T>(_ body: () throws -> T) throws -> T {
        try run("BEGIN IMMEDIATE")
        do {
            let out = try body()
            try run("COMMIT")
            return out
        } catch {
            try? run("ROLLBACK")
            throw error
        }
    }

    func run(_ sql: String, _ cells: Cell...) throws {
        _ = try step(sql, cells) { _ in }
    }

    func rows<T>(_ sql: String, _ cells: Cell..., read: (Row) throws -> T) throws -> [T] {
        try step(sql, cells, read)
    }

    private func step<T>(_ sql: String, _ cells: [Cell], _ read: (Row) throws -> T) throws -> [T] {
        let statement = try prepared(sql)
        defer {
            sqlite3_reset(statement)
            sqlite3_clear_bindings(statement)
        }
        for (index, cell) in cells.enumerated() {
            try bind(cell, to: statement, at: Int32(index + 1))
        }
        var out: [T] = []
        while true {
            switch sqlite3_step(statement) {
            case SQLITE_ROW: out.append(try read(Row(statement: statement)))
            case SQLITE_DONE: return out
            default: throw failure()
            }
        }
    }

    private func bind(_ cell: Cell, to statement: OpaquePointer, at index: Int32) throws {
        switch cell {
        case .int(let value): try check(sqlite3_bind_int64(statement, index, value))
        case .real(let value): try check(sqlite3_bind_double(statement, index, value))
        case .text(let value): try check(sqlite3_bind_text(statement, index, value, -1, Self.transient))
        case .blob(let value):
            try check(value.withUnsafeBytes { sqlite3_bind_blob64(statement, index, $0.baseAddress, UInt64($0.count), Self.transient) })
        }
    }

    private func prepared(_ sql: String) throws -> OpaquePointer {
        guard handle != nil else { throw DatabaseError(code: SQLITE_MISUSE, message: "the database is closed") }
        if let statement = statements[sql] { return statement }
        var statement: OpaquePointer?
        try check(sqlite3_prepare_v2(handle, sql, -1, &statement, nil))
        guard let statement else { throw DatabaseError(code: SQLITE_MISUSE, message: "empty statement") }
        statements[sql] = statement
        return statement
    }

    private func script(_ sql: String) throws {
        try check(sqlite3_exec(handle, sql, nil, nil, nil))
    }

    private func check(_ code: Int32) throws {
        if code != SQLITE_OK { throw failure() }
    }

    private func failure() -> DatabaseError {
        DatabaseError(code: sqlite3_extended_errcode(handle), message: String(cString: sqlite3_errmsg(handle)))
    }
}
