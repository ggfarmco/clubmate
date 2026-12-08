import Foundation
import Observation
import os

import ClubmateProtocol

public struct TranscriptRow: Sendable, Equatable, Identifiable {
    public let id: String
    public let item: TranscriptItem
    public let rev: Int
    public let prepared: TranscriptPrepared
    public let width: CGFloat

    public init(id: String, item: TranscriptItem, rev: Int, prepared: TranscriptPrepared, width: CGFloat) {
        self.id = id
        self.item = item
        self.rev = rev
        self.prepared = prepared
        self.width = width
    }
}

public struct TranscriptPrepared: Sendable, Equatable {
    public var shape: String?
    public var height: CGFloat?
    public var guess: CGFloat?

    public init(shape: String? = nil, height: CGFloat? = nil, guess: CGFloat? = nil) {
        self.shape = shape
        self.height = height
        self.guess = guess
    }
}

public protocol TranscriptPreparing: Sendable {
    var key: String { get }
    func prepare(_ item: TranscriptItem, width: CGFloat) -> TranscriptPrepared
}

public struct TranscriptChanges: Sendable, Equatable {
    public var removed: [Int] = []
    public var inserted: [Int] = []
    public var updated: [Int] = []
    public var resized = false

    public init(removed: [Int] = [], inserted: [Int] = [], updated: [Int] = [], resized: Bool = false) {
        self.removed = removed
        self.inserted = inserted
        self.updated = updated
        self.resized = resized
    }

    public var isEmpty: Bool {
        removed.isEmpty && inserted.isEmpty && updated.isEmpty && !resized
    }
}

public struct TranscriptPosition: Sendable, Equatable {
    public var row: String?
    public var offset: CGFloat
    public var pinned: Bool

    public init(row: String? = nil, offset: CGFloat = 0, pinned: Bool = true) {
        self.row = row
        self.offset = offset
        self.pinned = pinned
    }
}

public struct TranscriptHeight: Sendable, Equatable {
    public let value: CGFloat
    public let exact: Bool

    public init(value: CGFloat, exact: Bool) {
        self.value = value
        self.exact = exact
    }
}

public struct TranscriptDigest: Sendable, Equatable {
    public var fullDiff: String?
    public var lastAgent: String?
    public var bytes = 0
}

public enum TranscriptSignposts {
    public static let signposter = OSSignposter(subsystem: Diagnostics.logSubsystem, category: .pointsOfInterest)
}

@MainActor
@Observable
public final class TranscriptStore {
    public static let estimate: CGFloat = 44

    public let id: String
    public private(set) var ready = false
    public private(set) var applied = 0
    @ObservationIgnored public private(set) var rows: [TranscriptRow] = []
    @ObservationIgnored public private(set) var node: SDUINode?
    @ObservationIgnored public private(set) var digest = TranscriptDigest()
    @ObservationIgnored public private(set) var prepares = 0
    @ObservationIgnored public var position: TranscriptPosition?
    @ObservationIgnored public var anchorSeen: String?
    @ObservationIgnored public private(set) var previous: SDUINode?
    @ObservationIgnored private var watchers: [ObjectIdentifier: @MainActor (TranscriptChanges) -> Void] = [:]

    @ObservationIgnored private var measured: [String: Measured] = [:]
    @ObservationIgnored private var learned: [Shape: CGFloat] = [:]
    @ObservationIgnored private var waiting: Input?
    @ObservationIgnored private var running: Task<Void, Never>?
    @ObservationIgnored private var last: Input?
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var key: String?

    private struct Measured {
        let height: CGFloat
        let width: CGFloat
        let rev: Int
    }

    private struct Shape: Hashable {
        let shape: String
        let width: CGFloat
    }

    private struct Input: Sendable {
        let node: SDUINode
        let width: CGFloat
        let tools: ToolExpansionState
        let preparer: any TranscriptPreparing
    }

    private struct Output: Sendable {
        let input: Input
        let rekeyed: Bool
        let rows: [TranscriptRow]
        let changes: TranscriptChanges
        let digest: TranscriptDigest
    }

    public init(id: String) {
        self.id = id
    }

    public var bytes: Int { digest.bytes }

    public func watch(_ owner: AnyObject, _ changed: @escaping @MainActor (TranscriptChanges) -> Void) {
        watchers[ObjectIdentifier(owner)] = changed
    }

    public func unwatch(_ owner: AnyObject) {
        watchers[ObjectIdentifier(owner)] = nil
    }

    public func submit(_ node: SDUINode, width: CGFloat, tools: ToolExpansionState = ToolExpansionState(), preparer: any TranscriptPreparing) {
        if let last, waiting == nil, last.width == width, last.preparer.key == preparer.key, last.tools == tools, last.node == node { return }
        let input = Input(node: node, width: width, tools: tools, preparer: preparer)
        last = input
        waiting = input
        pump()
    }

    public func resize(_ width: CGFloat) {
        guard let last, last.width != width else { return }
        submit(last.node, width: width, tools: last.tools, preparer: last.preparer)
    }

    public func settled() async {
        while let running {
            await running.value
        }
    }

    public func height(of row: TranscriptRow, width: CGFloat) -> TranscriptHeight {
        if let known = measured[row.id], known.rev == row.rev, known.width == width { return TranscriptHeight(value: known.height, exact: true) }
        if let height = row.prepared.height, row.width == width { return TranscriptHeight(value: height, exact: true) }
        if let shape = row.prepared.shape, let height = learned[Shape(shape: shape, width: width)] { return TranscriptHeight(value: height, exact: false) }
        return TranscriptHeight(value: row.prepared.guess ?? Self.estimate, exact: false)
    }

    public func measure(_ row: TranscriptRow, width: CGFloat, height: CGFloat, plain: Bool) {
        measured[row.id] = Measured(height: height, width: width, rev: row.rev)
        if plain, let shape = row.prepared.shape { learned[Shape(shape: shape, width: width)] = height }
    }

    private func pump() {
        guard running == nil, let input = waiting else { return }
        waiting = nil
        generation += 1
        prepares += 1
        let previous = rows
        let generation = generation
        let rekeyed = key != input.preparer.key
        running = Task { [weak self] in
            let output = await Self.prepare(input, previous: previous, generation: generation, rekeyed: rekeyed)
            guard let self else { return }
            self.running = nil
            self.apply(output)
            self.pump()
        }
    }

    private func apply(_ output: Output) {
        let state = TranscriptSignposts.signposter.beginInterval("transcript.apply")
        defer { TranscriptSignposts.signposter.endInterval("transcript.apply", state) }
        rows = output.rows
        previous = node
        node = output.input.node
        digest = output.digest
        key = output.input.preparer.key
        if output.rekeyed {
            measured = [:]
            learned = [:]
        }
        if !output.changes.removed.isEmpty {
            let kept = Set(rows.map(\.id))
            measured = measured.filter { kept.contains($0.key) }
        }
        if !ready { ready = true }
        for changed in watchers.values {
            changed(output.changes)
        }
        applied += 1
    }

    @concurrent private static func prepare(_ input: Input, previous: [TranscriptRow], generation: Int, rekeyed: Bool) async -> Output {
        assert(!Thread.isMainThread, "a transcript is prepared off the main thread")
        let state = TranscriptSignposts.signposter.beginInterval("transcript.prepare")
        defer { TranscriptSignposts.signposter.endInterval("transcript.prepare", state) }
        let width = input.width
        let old = rekeyed ? [:] : Dictionary(previous.map { ($0.id, $0) }) { first, _ in first }
        var seen = Set<String>()
        let rows = input.node.transcriptItems(tools: input.tools).filter { seen.insert($0.id).inserted }.map { item -> TranscriptRow in
            if let was = old[item.id], was.item == item {
                if was.width == width { return was }
                return TranscriptRow(id: was.id, item: was.item, rev: was.rev, prepared: input.preparer.prepare(item, width: width), width: width)
            }
            return TranscriptRow(id: item.id, item: item, rev: generation, prepared: input.preparer.prepare(item, width: width), width: width)
        }
        return Output(input: input, rekeyed: rekeyed, rows: rows, changes: changes(from: previous, to: rows), digest: digest(input.node))
    }

    nonisolated static func changes(from old: [TranscriptRow], to new: [TranscriptRow]) -> TranscriptChanges {
        var changes = TranscriptChanges()
        for change in new.map(\.id).difference(from: old.map(\.id)) {
            switch change {
            case .remove(let offset, _, _): changes.removed.append(offset)
            case .insert(let offset, _, _): changes.inserted.append(offset)
            }
        }
        changes.removed.sort()
        changes.inserted.sort()
        let before = Dictionary(old.map { ($0.id, $0) }) { first, _ in first }
        let inserted = Set(changes.inserted)
        for (index, row) in new.enumerated() where !inserted.contains(index) {
            guard let was = before[row.id] else { continue }
            if was.rev != row.rev { changes.updated.append(index) }
            if was.width != row.width || was.prepared != row.prepared { changes.resized = true }
        }
        return changes
    }

    nonisolated private static func digest(_ node: SDUINode) -> TranscriptDigest {
        TranscriptDigest(fullDiff: node.fullDiffCard?.id, lastAgent: node.lastAgentMessage?.id, bytes: node.approximateBytes)
    }
}

extension SDUINode {
    public var lastAgentMessage: SDUINode? {
        if type == "message", string("role") == "agent" { return self }
        return children.reversed().lazy.compactMap(\.lastAgentMessage).first
    }

    public var approximateBytes: Int {
        var total = type.utf8.count + (id?.utf8.count ?? 0) + 32
        for (key, value) in props {
            total += key.utf8.count + value.approximateBytes
        }
        for child in children {
            total += child.approximateBytes
        }
        return total
    }
}

extension JSONValue {
    var approximateBytes: Int {
        switch self {
        case .string(let text): text.utf8.count + 16
        case .array(let values): values.reduce(16) { $0 + $1.approximateBytes }
        case .object(let fields): fields.reduce(16) { $0 + $1.key.utf8.count + $1.value.approximateBytes }
        default: 16
        }
    }
}

@MainActor
public final class TranscriptStores {
    public static let defaultLimit = 48 << 20

    public let limit: Int
    private var stores: [String: TranscriptStore] = [:]
    private var order: [String] = []
    private var shown: [String: Int] = [:]

    public init(limit: Int = TranscriptStores.defaultLimit) {
        self.limit = limit
    }

    public var ids: [String] { order }

    public func store(_ id: String) -> TranscriptStore {
        order.removeAll { $0 == id }
        order.append(id)
        if let store = stores[id] { return store }
        let store = TranscriptStore(id: id)
        stores[id] = store
        return store
    }

    public func peek(_ id: String) -> TranscriptStore? {
        stores[id]
    }

    public func show(_ id: String) {
        shown[id, default: 0] += 1
    }

    public func hide(_ id: String) {
        guard let count = shown[id] else { return }
        shown[id] = count > 1 ? count - 1 : nil
        trim()
    }

    public func drop(_ id: String) {
        guard shown[id] == nil else { return }
        stores[id] = nil
        order.removeAll { $0 == id }
    }

    public func trim() {
        var total = stores.values.reduce(0) { $0 + $1.bytes }
        for id in order where total > limit && shown[id] == nil {
            total -= stores[id]?.bytes ?? 0
            stores[id] = nil
        }
        order.removeAll { stores[$0] == nil }
    }
}
