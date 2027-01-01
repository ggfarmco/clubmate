import Foundation
import Observation

public struct FilePickerMatch: Equatable, Sendable, Identifiable {
    public let path: String
    public let absPath: String
    public let positions: [Int]

    public init(path: String, absPath: String, positions: [Int]) {
        self.path = path
        self.absPath = absPath
        self.positions = positions
    }

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let path = fields["path"]?.stringValue,
              let absPath = fields["absPath"]?.stringValue else { return nil }
        self.path = path
        self.absPath = absPath
        positions = fields["positions"]?.arrayValue?.compactMap { $0.numberValue.map(Int.init) } ?? []
    }

    public var id: String { absPath }

    public var nameStart: Int {
        let scalars = Array(path.unicodeScalars)
        return (scalars.lastIndex(of: "/").map { $0 + 1 }) ?? 0
    }

    public func runs(in range: Range<Int>) -> [HighlightRun] {
        let matched = Set(positions)
        return HighlightRun.split(path, in: range) { matched.contains($0) }
    }
}

public struct HighlightRun: Equatable, Sendable {
    public let text: String
    public let matched: Bool

    public init(text: String, matched: Bool) {
        self.text = text
        self.matched = matched
    }

    public static func split(_ text: String, in range: Range<Int>? = nil, matched: (Int) -> Bool) -> [HighlightRun] {
        let scalars = Array(text.unicodeScalars)
        let wanted = range ?? 0..<scalars.count
        let bounded = max(wanted.lowerBound, 0)..<max(min(wanted.upperBound, scalars.count), max(wanted.lowerBound, 0))
        var runs: [HighlightRun] = []
        var current = String.UnicodeScalarView()
        var hit = false
        for index in bounded {
            let next = matched(index)
            if next != hit, !current.isEmpty {
                runs.append(HighlightRun(text: String(current), matched: hit))
                current = String.UnicodeScalarView()
            }
            hit = next
            current.append(scalars[index])
        }
        if !current.isEmpty { runs.append(HighlightRun(text: String(current), matched: hit)) }
        return runs
    }
}

public enum FilePickerStatus: Equatable, Sendable {
    case ready
    case indexing
    case failed(String)
}

@MainActor
@Observable
public final class FilePickerModel {
    public static let searchCommand = "search.files"

    public typealias Run = @MainActor (CommandInvocation) async -> Result<JSONValue, ClubmateError>

    public private(set) var query = ""
    public private(set) var results: [FilePickerMatch] = []
    public private(set) var selection = 0
    public private(set) var status = FilePickerStatus.ready
    public private(set) var truncated = false
    public private(set) var capped = false

    @ObservationIgnored private let run: Run
    @ObservationIgnored private let dismiss: @MainActor () -> Void
    @ObservationIgnored private let pick: @MainActor (String) -> Void
    @ObservationIgnored private let search: DebouncedSearch
    @ObservationIgnored private let retry: Duration
    @ObservationIgnored public private(set) var choosing = false

    public init(
        debounce: Duration = .milliseconds(40),
        retry: Duration = .milliseconds(500),
        run: @escaping Run,
        dismiss: @escaping @MainActor () -> Void,
        pick: @escaping @MainActor (String) -> Void
    ) {
        search = DebouncedSearch(debounce: debounce)
        self.retry = retry
        self.run = run
        self.dismiss = dismiss
        self.pick = pick
    }

    public func update(_ query: String) {
        self.query = query
        search.start { [weak self] in await self?.fetch(query, $0) }
    }

    public func move(_ delta: Int) {
        guard !results.isEmpty else { return }
        selection = (selection + delta + results.count) % results.count
    }

    public func select(_ index: Int) {
        if results.indices.contains(index) { selection = index }
    }

    public func choose() async {
        guard !choosing, status != .indexing else { return }
        choosing = true
        defer { choosing = false }
        guard await search.settle(while: { status != .indexing }), results.indices.contains(selection) else { return }
        let match = results[selection]
        cancel()
        dismiss()
        pick(match.absPath)
    }

    public func cancel() {
        search.cancel()
    }

    private func fetch(_ query: String, _ serial: Int) async {
        guard search.isCurrent(serial) else { return }
        let reply = await run(CommandInvocation(id: Self.searchCommand, args: .object(["query": .string(query)])))
        guard search.isCurrent(serial) else { return }
        switch reply {
        case .success(let value):
            let fields = value.objectValue ?? [:]
            if fields["indexing"]?.boolValue == true {
                status = .indexing
                results = []
                search.retry(after: retry, serial) { [weak self] in await self?.fetch(query, $0) }
                return
            }
            results = fields["matches"]?.arrayValue?.compactMap(FilePickerMatch.init) ?? []
            truncated = fields["truncated"]?.boolValue == true
            capped = fields["capped"]?.boolValue == true
            status = .ready
        case .failure(let error):
            results = []
            truncated = false
            capped = false
            status = .failed(error.commandText)
        }
        selection = 0
    }
}
