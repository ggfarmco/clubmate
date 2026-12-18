import Darwin
import Foundation

public final class AppRunLog: @unchecked Sendable {
    public static let fileName = "app.log"
    public static let previousName = "app.previous.log"
    public static let markerName = "app-run.json"
    public static let fileMax = 4 << 20
    public static let pendingMax = 200
    public static let beat: TimeInterval = 30

    public struct Marker: Codable, Equatable, Sendable {
        public let pid: Int32
        public let version: String
        public let started: Date
        public var heartbeat: Date
        public var alive: Date?
        public var voice: Bool

        public init(pid: Int32, version: String, started: Date, heartbeat: Date, alive: Date?, voice: Bool) {
            self.pid = pid
            self.version = version
            self.started = started
            self.heartbeat = heartbeat
            self.alive = alive
            self.voice = voice
        }
    }

    private let dir: URL
    private let alive: @Sendable (Int32) -> Bool
    private let queue = DispatchQueue(label: "app.clubmate.run-log")
    private var handle: FileHandle?
    private var marker: Marker?
    private var pending: [String] = []
    private var ticker: DispatchSourceTimer?

    public init(dir: URL, alive: @escaping @Sendable (Int32) -> Bool = AppRunLog.processAlive) {
        self.dir = dir
        self.alive = alive
    }

    public static func processAlive(_ pid: Int32) -> Bool {
        kill(pid, 0) == 0 || errno == EPERM
    }

    var logURL: URL { dir.appending(path: Self.fileName) }
    var previousURL: URL { dir.appending(path: Self.previousName) }
    var markerURL: URL { dir.appending(path: Self.markerName) }

    @discardableResult
    public func start(pid: Int32, version: String, now: Date = Date()) -> Marker? {
        queue.sync {
            let files = FileManager.default
            try? files.createDirectory(at: dir, withIntermediateDirectories: true)
            var crashed: Marker?
            if let data = try? Data(contentsOf: markerURL), let old = try? JSONDecoder.iso.decode(Marker.self, from: data), old.pid != pid, !alive(old.pid) {
                crashed = old
            }
            let unclean = crashed.map(Self.uncleanLine)
            if files.fileExists(atPath: logURL.path(percentEncoded: false)) {
                try? files.removeItem(at: previousURL)
                try? files.moveItem(at: logURL, to: previousURL)
            }
            if let unclean, let previous = try? FileHandle(forWritingTo: previousURL) {
                _ = try? previous.seekToEnd()
                try? previous.write(contentsOf: Data(Self.line("run", unclean, now).utf8))
                try? previous.close()
            }
            files.createFile(atPath: logURL.path(percentEncoded: false), contents: nil, attributes: [.posixPermissions: 0o600])
            handle = try? FileHandle(forWritingTo: logURL)
            marker = Marker(pid: pid, version: version, started: now, heartbeat: now, alive: now, voice: false)
            saveMarker()
            append("run", "launch pid \(pid), \(version)", now)
            for line in pending { try? handle?.write(contentsOf: Data(line.utf8)) }
            pending = []
            let ticker = DispatchSource.makeTimerSource(queue: queue)
            ticker.schedule(deadline: .now() + Self.beat, repeating: Self.beat)
            ticker.setEventHandler { [weak self] in
                self?.marker?.alive = Date()
                self?.saveMarker()
            }
            ticker.resume()
            self.ticker = ticker
            if let unclean { append("run", unclean, now) }
            return crashed
        }
    }

    public func write(_ category: String, _ message: String, now: Date = Date()) {
        queue.async { self.append(category, message, now) }
    }

    public func writeNow(_ category: String, _ message: String, now: Date = Date()) {
        queue.sync { append(category, message, now) }
    }

    public func heartbeat(now: Date = Date()) {
        queue.async {
            self.marker?.heartbeat = now
            self.saveMarker()
        }
    }

    public func voice(_ on: Bool, now: Date = Date()) {
        queue.async {
            guard self.marker?.voice != on else { return }
            self.marker?.voice = on
            self.marker?.heartbeat = now
            self.saveMarker()
            self.append("run", "voice capture \(on ? "on" : "off")", now)
        }
    }

    public func end(now: Date = Date()) {
        queue.sync {
            guard marker != nil else { return }
            ticker?.cancel()
            ticker = nil
            append("run", "quit", now)
            try? handle?.close()
            handle = nil
            marker = nil
            try? FileManager.default.removeItem(at: markerURL)
        }
    }

    private func append(_ category: String, _ message: String, _ now: Date) {
        guard let handle else {
            if pending.count < Self.pendingMax { pending.append(Self.line(category, message, now)) }
            return
        }
        try? handle.write(contentsOf: Data(Self.line(category, message, now).utf8))
        if let size = try? handle.offset(), size > Self.fileMax { trim() }
    }

    private func trim() {
        guard let data = try? Data(contentsOf: logURL) else { return }
        var tail = data.suffix(Self.fileMax / 2)
        if let newline = tail.firstIndex(of: UInt8(ascii: "\n")) { tail = tail[tail.index(after: newline)...] }
        try? handle?.truncate(atOffset: 0)
        try? handle?.write(contentsOf: Data(tail))
    }

    private func saveMarker() {
        guard let marker, let data = try? JSONEncoder.iso.encode(marker) else { return }
        try? data.write(to: markerURL, options: .atomic)
    }

    public static func uncleanLine(_ old: Marker) -> String {
        let alive = old.alive.map { "last background heartbeat \(stamp($0)), " } ?? ""
        return "previous run (pid \(old.pid), \(old.version), started \(stamp(old.started))) ended without a clean quit; last main-thread heartbeat \(stamp(old.heartbeat)), \(alive)voice capture \(old.voice ? "on" : "off")"
    }

    static func line(_ category: String, _ message: String, _ now: Date) -> String {
        "\(stamp(now)) [\(category)] \(message)\n"
    }

    static func stamp(_ date: Date) -> String {
        date.ISO8601Format(Date.ISO8601FormatStyle(includingFractionalSeconds: true))
    }
}

private extension JSONDecoder {
    static var iso: JSONDecoder {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        return decoder
    }
}

private extension JSONEncoder {
    static var iso: JSONEncoder {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        return encoder
    }
}
