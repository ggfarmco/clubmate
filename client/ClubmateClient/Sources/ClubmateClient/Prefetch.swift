import Foundation
import Observation

import ClubmateProtocol

@MainActor
public final class Prefetch {
    private static let delay: Duration = .seconds(3)
    private static let pause: Duration = .milliseconds(200)
    private static let batch = 16

    public var isAllowed = true {
        didSet { if isAllowed != oldValue { restart() } }
    }

    private let client: ClientWorkspace
    private let storage: any ClientStorage
    private var routes: [String] = []
    private var kept: [ScreenRef: Kept] = [:]
    private var running: Task<Void, Never>?

    private struct Kept {
        var caps: JSONValue
        var marks: [String: String] = [:]
        var changed = false

        var json: JSONValue { .object(["caps": caps, "marks": .object(marks.mapValues(JSONValue.string))]) }
    }

    private struct Page: Sendable {
        let index: ScreenRef
        let key: String
        let ref: ScreenRef
        let mark: String
    }

    public init(_ client: ClientWorkspace, storage: any ClientStorage) {
        self.client = client
        self.storage = storage
    }

    public func start(_ routes: [String]) {
        self.routes = routes
        restart()
    }

    public func stop() {
        routes = []
        restart()
    }

    private func restart() {
        running?.cancel()
        running = nil
        guard isAllowed, !routes.isEmpty else { return }
        let indexes = routes.map { ScreenRef(workspace: client.ref, route: $0) }
        running = Task { [weak self] in
            try? await Task.sleep(for: Self.delay)
            await self?.run(indexes)
        }
    }

    private func run(_ indexes: [ScreenRef]) async {
        for index in indexes where kept[index] == nil { kept[index] = await marks(of: index) }
        guard !Task.isCancelled else { return }
        let models = indexes.map { client.open($0, presence: false) }
        defer { for index in indexes { client.close(index) } }
        for await lists in Observations({ models.map { $0.status == .live ? $0.tree : nil } }) {
            await take(zip(indexes, lists).compactMap { index, tree in tree.map { pages(in: $0, of: index) } })
            guard !Task.isCancelled else { return }
        }
    }

    private func marks(of index: ScreenRef) async -> Kept {
        let caps = client.caps.flatMap { try? JSONValue.encoding($0) } ?? .null
        guard await client.stored(index) != nil, let old = try? await storage.local(index), old["caps"] == caps else { return Kept(caps: caps) }
        return Kept(caps: caps, marks: (old["marks"]?.objectValue ?? [:]).compactMapValues(\.stringValue))
    }

    private func pages(in tree: SDUINode, of index: ScreenRef) -> [Page] {
        let rows = tree.firstNode(type: "list")?.items() ?? []
        let ids = Set(rows.map(\.id))
        if let gone = kept[index]?.marks.keys.filter({ !ids.contains($0) }), !gone.isEmpty {
            for id in gone { kept[index]?.marks[id] = nil }
            kept[index]?.changed = true
        }
        return rows.compactMap { row in
            guard let mark = row.detail, kept[index]?.marks[row.id] != mark, let ref = ScreenRef(address: row.id, in: client.ref) else { return nil }
            return Page(index: index, key: row.id, ref: ref, mark: mark)
        }
    }

    @MainActor
    private final class Work {
        var left: ArraySlice<Page>
        var large: [Page] = []

        init(_ lists: [[Page]]) {
            left = (0..<(lists.map(\.count).max() ?? 0)).flatMap { at in lists.compactMap { $0.indices.contains(at) ? $0[at] : nil } }[...]
        }
    }

    private func read(_ work: Work) async {
        while await isFree(), !work.left.isEmpty {
            let pages = Array(work.left.prefix(Self.batch))
            work.left = work.left.dropFirst(Self.batch)
            guard let read = try? await client.read(pages.map(\.ref)) else { return }
            work.large += pages.filter { read.large.contains($0.ref) }
            keep(pages.filter { !read.large.contains($0.ref) && !read.skipped.contains($0.ref) })
        }
    }

    private func take(_ lists: [[Page]]) async {
        let work = Work(lists)
        async let first: Void = read(work)
        async let second: Void = read(work)
        _ = await (first, second)
        for page in work.large where await isFree() {
            guard let done = try? await client.fetchLarge(page.ref) else { break }
            if done { keep([page]) }
        }
        try? await client.flush()
        for (index, held) in kept where held.changed {
            kept[index]?.changed = false
            try? await storage.write(local: held.json, of: index)
        }
    }

    private func isFree() async -> Bool {
        while !Task.isCancelled, client.isOpening { try? await Task.sleep(for: Self.pause) }
        guard !Task.isCancelled, client.line != nil, (try? await client.flush()) != nil else { return false }
        return (try? await storage.hasRoom(for: client.ref)) == true
    }

    private func keep(_ pages: [Page]) {
        for page in pages {
            kept[page.index]?.marks[page.key] = page.mark
            kept[page.index]?.changed = true
        }
    }
}

extension ScreenRef {
    init?(address: String, in workspace: WorkspaceRef) {
        let parts = address.split(separator: "?", maxSplits: 1).map(String.init)
        guard let route = parts.first else { return nil }
        var params: [String: String] = [:]
        for pair in parts.count > 1 ? parts[1].split(separator: "&") : [] {
            let words = pair.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false).map { $0.replacing("+", with: " ").removingPercentEncoding }
            guard words.count == 2, let key = words[0], let value = words[1] else { return nil }
            params[key] = value
        }
        self.init(workspace: workspace, route: route, params: params)
    }
}
