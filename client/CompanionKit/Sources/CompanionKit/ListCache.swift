import CryptoKit
import Foundation
import Synchronization

public struct ListCache: Sendable {
    public struct Key: Hashable, Sendable {
        public let computer: String
        public let workspace: String
        public let collection: String
        public let scope: String

        public init(computer: String, workspace: String, collection: String, scope: String = "") {
            self.computer = computer
            self.workspace = workspace
            self.collection = collection
            self.scope = scope
        }
    }

    public static let staleAfter: TimeInterval = 600

    private final class Forgotten: Sendable {
        let computers = Mutex<Set<String>>([])
    }

    private static let queues = (0..<8).map { DispatchQueue(label: "clubmate.list-cache.\($0)", qos: .utility) }

    private let dir: URL?
    private let forgotten = Forgotten()

    public init(dir: URL?) {
        self.dir = dir
    }

    public func load<T: Decodable>(_ key: Key, as type: T.Type) -> T? {
        guard let file = file(key), !refused(key) else { return nil }
        return Self.queue(file).sync {
            guard let data = try? Data(contentsOf: file) else { return nil }
            return try? JSONDecoder.clubmate.decode(T.self, from: data)
        }
    }

    public func loadOffMain<T: Decodable, R: Sendable>(_ key: Key, as type: T.Type, _ prepare: @escaping @Sendable (T) -> R?) -> CacheLoad<R>? {
        guard let file = file(key), !refused(key) else { return nil }
        return CacheLoad {
            guard let data = Self.queue(file).sync(execute: { try? Data(contentsOf: file) }), let value = try? JSONDecoder.clubmate.decode(T.self, from: data) else { return nil }
            return prepare(value)
        }
    }

    @discardableResult
    public func save<T: Encodable>(_ value: T, _ key: Key) -> Int? {
        guard let file = file(key), !refused(key) else { return nil }
        return Self.queue(file).sync { refused(key) ? nil : Self.write(value, to: file) }
    }

    public func store<T: Encodable & Sendable>(_ value: T, _ key: Key) {
        guard let file = file(key), !refused(key) else { return }
        Self.queue(file).async { [self] in
            guard !refused(key) else { return }
            Self.write(value, to: file)
        }
    }

    public func remove(_ key: Key) {
        guard let file = file(key) else { return }
        Self.queue(file).async { try? FileManager.default.removeItem(at: file) }
    }

    public func forget(computer: String) throws {
        close(computer: computer)
        guard let dir else { return }
        let folder = dir.appending(path: Self.hash(computer), directoryHint: .isDirectory)
        for queue in Self.queues {
            queue.sync {}
        }
        if FileManager.default.fileExists(atPath: folder.path) { try FileManager.default.removeItem(at: folder) }
    }

    /// Until `allow`, nothing of the computer is read or kept.
    public func close(computer: String) {
        forgotten.computers.withLock { _ = $0.insert(computer) }
    }

    public func allow(computer: String) {
        forgotten.computers.withLock { _ = $0.remove(computer) }
    }

    private func refused(_ key: Key) -> Bool {
        forgotten.computers.withLock { $0.contains(key.computer) }
    }

    private static func queue(_ file: URL) -> DispatchQueue {
        let hash = SHA256.hash(data: Data(file.standardizedFileURL.path().utf8)).withUnsafeBytes { $0[0] }
        return queues[Int(hash) % queues.count]
    }

    @discardableResult
    private static func write<T: Encodable>(_ value: T, to file: URL) -> Int? {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        guard let data = try? encoder.encode(value) else { return nil }
        try? FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        guard (try? data.write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])) != nil else { return nil }
        return data.count
    }

    public static func ageLine(syncedAt: Date?, error: String?, empty: Bool, now: Date) -> String? {
        guard error != nil, !empty, let syncedAt, now.timeIntervalSince(syncedAt) > staleAfter else { return nil }
        return "as of " + LinkStatus.clock(syncedAt)
    }

    private func file(_ key: Key) -> URL? {
        dir?.appending(path: Self.hash(key.computer), directoryHint: .isDirectory)
            .appending(path: Self.hash([key.workspace, key.collection, key.scope].joined(separator: "\u{1F}")) + ".json")
    }

    private static func hash(_ text: String) -> String {
        SHA256.hash(data: Data(text.utf8)).prefix(16).map { String(format: "%02x", $0) }.joined()
    }
}

public final class CacheLoad<Value: Sendable>: Sendable {
    private final class Box: Sendable {
        let value = Mutex<Value?>(nil)
    }

    private let box: Box
    nonisolated(unsafe) private let item: DispatchWorkItem

    init(_ work: @escaping @Sendable () -> Value?) {
        let box = Box()
        self.box = box
        item = DispatchWorkItem(qos: .userInitiated) {
            let value = work()
            box.value.withLock { $0 = value }
        }
        DispatchQueue.global(qos: .userInitiated).async(execute: item)
    }

    public func wait() -> Value? {
        item.wait()
        return box.value.withLock { $0 }
    }

    public var value: Value? {
        get async {
            await withCheckedContinuation { done in
                item.notify(queue: .global(qos: .userInitiated)) { done.resume() }
            }
            return box.value.withLock { $0 }
        }
    }
}

@MainActor
final class CacheAdoption<Value: Sendable> {
    private var load: CacheLoad<Value>?

    var pending: Bool { load != nil }

    func expect(_ load: CacheLoad<Value>?) {
        self.load = load
    }

    func settle(_ adopt: (Value?) -> Void) {
        guard let load else { return }
        let value = load.wait()
        self.load = nil
        adopt(value)
    }

    func wait(_ adopt: (Value?) -> Void) async {
        guard let load else { return }
        let value = await load.value
        guard self.load === load else { return }
        self.load = nil
        adopt(value)
    }
}

@MainActor
final class SaveThrottle {
    private let interval: Duration
    private var last: ContinuousClock.Instant?
    private var pending: Task<Void, Never>?

    init(interval: Duration = .seconds(5)) {
        self.interval = interval
    }

    func request(_ save: @escaping @MainActor () -> Void) {
        guard let last, ContinuousClock.now - last < interval else {
            pending?.cancel()
            pending = nil
            last = .now
            save()
            return
        }
        guard pending == nil else { return }
        pending = Task { [weak self, interval] in
            try? await Task.sleep(until: last + interval)
            guard let self, !Task.isCancelled else { return }
            self.pending = nil
            self.last = .now
            save()
        }
    }
}
