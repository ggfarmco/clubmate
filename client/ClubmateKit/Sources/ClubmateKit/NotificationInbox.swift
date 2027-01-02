import Foundation
import Synchronization

public struct InboxEntry: Sendable, Equatable, Codable, Identifiable {
    public let note: HubNotification
    public let date: Date
    public var handled: Bool
    public var words: String?

    public var id: String { note.id }
}

extension InboxEntry {
    public var line: InboxNote {
        let alert = note.source == .agentsSection
        return InboxNote(
            id: note.id,
            item: (note.session ?? note.question).map { HubNotification.item(note.workspace, $0) },
            request: note.request,
            kind: note.kind,
            name: alert ? note.message : note.what,
            point: words ?? (alert ? note.title.split(separator: " · ", maxSplits: 1).dropFirst().first.map(String.init) ?? "" : InboxNote.point(note.message, kind: note.kind)),
            date: date,
            since: note.closed ? note.date : nil,
            read: handled,
            listed: InboxNote.listed(note.listed, session: note.session, viaAgent: note.viaAgent),
            workspace: note.workspace
        )
    }
}

public struct NotificationInbox: Sendable, Equatable, Codable {
    public static let limit = 200
    static let closedLimit = 50
    public static let maxAge: TimeInterval = 7 * 24 * 60 * 60

    public private(set) var entries: [InboxEntry] = []
    public private(set) var lastSeq: Int64 = 0

    public init() {}

    private enum CodingKeys: String, CodingKey {
        case entries
        case lastSeq
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        entries = (try? container.decode([Lossy<InboxEntry>].self, forKey: .entries))?.compactMap(\.value) ?? []
        lastSeq = (try? container.decode(Int64.self, forKey: .lastSeq)) ?? 0
    }

    @discardableResult
    public mutating func add(_ note: HubNotification, at date: Date, handled: Bool, now: Date) -> Bool {
        guard !entries.contains(where: { $0.id == note.id }) else { return false }
        let index = entries.firstIndex { $0.date <= date } ?? entries.endIndex
        entries.insert(InboxEntry(note: note, date: date, handled: handled), at: index)
        prune(now: now)
        return entries.contains { $0.id == note.id }
    }

    public mutating func record(seq: Int64) {
        lastSeq = seq
    }

    public mutating func forgetSeq() {
        lastSeq = 0
    }

    public mutating func prune(now: Date) {
        var closed = 0
        entries = Array(entries.filter { entry in
            if entry.note.closed { closed += 1 }
            return now.timeIntervalSince(entry.date) < Self.maxAge && (!entry.note.closed || closed <= Self.closedLimit)
        }.prefix(Self.limit))
    }

    public mutating func handle(_ id: String) {
        handle { $0.id == id }
    }

    public mutating func handleStuck() {
        handle { $0.note.kind == .stuck }
    }

    public mutating func handleShown(_ focus: HubFocus) {
        handle { $0.note.session != nil && focus.shows(workspace: $0.note.workspace, session: $0.note.session) }
    }

    func asked(_ row: HubRow) -> Bool {
        entries.contains { $0.note.kind.asks && $0.line.belongs(to: row) }
    }

    mutating func learn(_ rows: [HubRow]) {
        for row in rows {
            entries.removeAll { $0.note.closed && $0.line.belongs(to: row) }
            guard !row.row.point.isEmpty else { continue }
            for index in entries.indices where entries[index].note.kind.asks && entries[index].line.belongs(to: row) {
                entries[index].words = row.isRevocable ? nil : row.row.point
            }
        }
    }

    mutating func keep(where stays: (String) -> Bool) {
        entries.removeAll { !stays($0.note.workspace) }
    }

    @discardableResult
    public mutating func handle(where matches: (InboxEntry) -> Bool) -> [String] {
        var handled: [String] = []
        for index in entries.indices where !entries[index].handled && matches(entries[index]) {
            entries[index].handled = true
            handled.append(entries[index].id)
        }
        return handled
    }

    public static func load(from url: URL) -> NotificationInbox {
        try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
        guard let data = try? Data(contentsOf: url), let inbox = try? JSONDecoder().decode(NotificationInbox.self, from: data) else { return NotificationInbox() }
        return inbox
    }

    public func save(to url: URL) throws {
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        let temporary = url.deletingLastPathComponent().appending(path: ".\(url.lastPathComponent).\(UUID().uuidString)")
        guard FileManager.default.createFile(atPath: temporary.path, contents: try JSONEncoder().encode(self), attributes: [.posixPermissions: 0o600]) else {
            throw CocoaError(.fileWriteUnknown)
        }
        guard rename(temporary.path, url.path) == 0 else {
            let code = errno
            try? FileManager.default.removeItem(at: temporary)
            throw POSIXError(POSIXErrorCode(rawValue: code) ?? .EIO)
        }
    }

    public static func resumePoint(lastSeq: Int64, read: Result<JSONValue, any Error>) -> Int64 {
        guard lastSeq > 0 else { return .max }
        guard case .success(let events) = read else { return lastSeq }
        guard case .number(let seq)? = events.arrayValue?.first?.objectValue?["seq"], Int64(seq) == lastSeq else { return .max }
        return lastSeq
    }
}

public final class InboxWriter: Sendable {
    private let url: URL
    private let written = Mutex<UInt64>(0)

    public init(url: URL) {
        self.url = url
    }

    public func save(_ inbox: NotificationInbox, generation: UInt64) {
        written.withLock { last in
            guard generation > last else { return }
            last = generation
            try? inbox.save(to: url)
        }
    }
}

public enum SystemNotifications {
    public enum Status: Sendable {
        case notDetermined
        case denied
        case allowed
    }

    public enum Step: Sendable, Equatable {
        case hold
        case deliver
        case off
    }

    public static func step(_ status: Status, asked: Bool) -> Step {
        switch status {
        case .allowed: .deliver
        case .denied: .off
        case .notDetermined: asked ? .off : .hold
        }
    }

    public static func asks(_ status: Status, sessions: Int, asked: Bool) -> Bool {
        status == .notDetermined && sessions > 0 && !asked
    }
}

private struct Lossy<Value: Decodable>: Decodable {
    let value: Value?

    init(from decoder: any Decoder) throws {
        value = try? decoder.singleValueContainer().decode(Value.self)
    }
}
