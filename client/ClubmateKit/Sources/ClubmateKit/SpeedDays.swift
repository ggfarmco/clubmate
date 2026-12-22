import Foundation

public struct SpeedDay: Codable, Equatable, Sendable {
    public struct Row: Codable, Equatable, Sendable {
        public var version: String
        public var action: String
        public var level: Int
        public var buckets: [Int: Int]?
        public var count: Int?
    }

    static let format = 1
    static let top = 136

    public var v = format
    public var day: String
    public var rows: [Row] = []

    static func bucket(_ ms: Double) -> Int {
        min(top, max(0, Int((8 * log2(max(1, ms))).rounded(.up))))
    }
}

public final class SpeedDays {
    public static let keep = 90

    private struct Key: Hashable {
        let action: String
        let level: Int
    }

    private let folder: URL
    private let version: String
    private let now: @Sendable () -> Date
    private let failed: @Sendable (String) -> Void
    private var day: SpeedDay
    private var places: [Key: Int] = [:]
    private var dirty = false

    public init(folder: URL, version: String, now: @escaping @Sendable () -> Date = { Date() }, failed: @escaping @Sendable (String) -> Void = { _ in }) {
        self.folder = folder
        self.version = version
        self.now = now
        self.failed = failed
        day = SpeedDay(day: "")
        turn(to: Self.name(now()))
    }

    public func add(_ samples: [SpeedSample], level: Int) {
        guard !samples.isEmpty else { return }
        let today = Self.name(now())
        if today != day.day {
            do { try write() } catch { failed("speed day not saved: \(error.localizedDescription)") }
            turn(to: today)
        }
        for sample in samples {
            let place = place(Key(action: sample.action, level: level))
            switch sample {
            case .time(_, let ms): day.rows[place].buckets = (day.rows[place].buckets ?? [:]).merging([SpeedDay.bucket(ms): 1], uniquingKeysWith: +)
            case .count: day.rows[place].count = (day.rows[place].count ?? 0) + 1
            }
        }
        dirty = true
    }

    public func write() throws {
        guard dirty else { return }
        let files = FileManager.default
        try files.createDirectory(at: folder, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let encoder = JSONEncoder()
        encoder.outputFormatting = .sortedKeys
        let target = file(day.day), fresh = folder.appending(path: "day.tmp")
        try? files.removeItem(at: fresh)
        guard files.createFile(atPath: fresh.path(percentEncoded: false), contents: try encoder.encode(day), attributes: [.posixPermissions: 0o600]) else {
            throw CocoaError(.fileWriteUnknown)
        }
        guard rename(fresh.path(percentEncoded: false), target.path(percentEncoded: false)) == 0 else {
            throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
        }
        dirty = false
    }

    public func hasStart(of version: String) -> Bool {
        let starts: (SpeedDay.Row) -> Bool = { $0.version == version && $0.action.hasPrefix(SpeedStart.prefix) }
        return day.rows.contains(where: starts) || saved().contains { name in (try? read(name))?.rows.contains(where: starts) == true }
    }

    private func turn(to name: String) {
        day = SpeedDay(day: name)
        dirty = false
        do {
            if FileManager.default.fileExists(atPath: file(name).path(percentEncoded: false)) { day = try read(name) }
        } catch {
            failed("speed day \(name) is damaged, starting it again")
        }
        places = [:]
        for (index, row) in day.rows.enumerated() where row.version == version {
            places[Key(action: row.action, level: row.level)] = index
        }
        prune()
    }

    private func place(_ key: Key) -> Int {
        if let place = places[key] { return place }
        day.rows.append(SpeedDay.Row(version: version, action: key.action, level: key.level))
        places[key] = day.rows.count - 1
        return day.rows.count - 1
    }

    private func read(_ name: String) throws -> SpeedDay {
        let saved = try JSONDecoder().decode(SpeedDay.self, from: Data(contentsOf: file(name)))
        guard saved.v == SpeedDay.format, saved.day == name else { throw CocoaError(.fileReadCorruptFile) }
        return saved
    }

    private func prune() {
        let oldest = Self.name(now().addingTimeInterval(TimeInterval(-Self.keep * 86400)))
        for name in saved() where name < oldest { try? FileManager.default.removeItem(at: file(name)) }
    }

    private func saved() -> [String] {
        let names = (try? FileManager.default.contentsOfDirectory(atPath: folder.path(percentEncoded: false))) ?? []
        return names.filter { $0.hasSuffix(".json") }.map { String($0.dropLast(5)) }.filter { (try? Self.style.parse($0)) != nil }
    }

    private func file(_ name: String) -> URL {
        folder.appending(path: name + ".json")
    }

    private static let style = Date.ISO8601FormatStyle(timeZone: .gmt).year().month().day()

    private static func name(_ date: Date) -> String {
        date.formatted(style)
    }
}
