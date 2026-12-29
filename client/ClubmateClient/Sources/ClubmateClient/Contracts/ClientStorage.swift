import Foundation

import ClubmateProtocol

public struct StoredScreen: Sendable, Equatable {
    public var body: JSONValue
    public var epoch: String
    public var rev: Int64
    public var at: Date

    public init(body: JSONValue, epoch: String, rev: Int64, at: Date) {
        self.body = body
        self.epoch = epoch
        self.rev = rev
        self.at = at
    }
}

public struct StorageChange: Sendable, Equatable {
    public struct Frame: Codable, Sendable, Equatable {
        public var ref: ScreenRef
        public var epoch: String
        public var base: Int64
        public var rev: Int64
        public var ops: [ScreenOp]
        public var marks: ScreenMarks?

        public init(ref: ScreenRef, epoch: String, base: Int64, rev: Int64, ops: [ScreenOp], marks: ScreenMarks? = nil) {
            self.ref = ref
            self.epoch = epoch
            self.base = base
            self.ops = ops
            self.rev = rev
            self.marks = marks
        }
    }

    public var frames: [Frame] = []
    public var drafts: [ScreenRef: JSONValue?] = [:]
    public var queued: [QueuedAction] = []
    public var unqueued: [String] = []

    public init() {}
}

public typealias FrameFold = @Sendable (StoredScreen, [StorageChange.Frame]) throws -> StoredScreen

public protocol ClientStorage: Sendable {
    func screen(_ ref: ScreenRef) async throws -> StoredScreen?
    func documentCopy(_ ref: ScreenRef) async throws -> (screen: StoredScreen, exact: Bool)?
    func keep(_ screen: StoredScreen, for ref: ScreenRef) async throws
    func draft(_ ref: ScreenRef) async throws -> JSONValue?
    func type(_ ref: ScreenRef, _ value: JSONValue?)
    func flush() async throws
    func queued(of computer: String) async throws -> [QueuedAction]
    func apply(_ change: StorageChange) async throws
    func hasRoom(for workspace: WorkspaceRef) async throws -> Bool
    func local(_ ref: ScreenRef) async throws -> JSONValue?
    func write(local value: JSONValue, of ref: ScreenRef) async throws
    func place(_ window: String, _ workspace: WorkspaceRef?) async throws -> WindowPlace?
    func write(_ place: WindowPlace, window: String) async throws
    func dropPlaces(window: String) async throws
}

extension ClientStorage {
    public func apply(_ frame: StorageChange.Frame) async throws {
        var change = StorageChange()
        change.frames = [frame]
        try await apply(change)
    }
}
