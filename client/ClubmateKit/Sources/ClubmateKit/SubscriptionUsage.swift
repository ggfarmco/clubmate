import Foundation
import Observation

import ClubmateShared

/// The limits of the accounts of one computer.
@MainActor
@Observable
public final class SubscriptionUsageModel: BusFollower {
    public typealias Run = @MainActor (CommandInvocation) async -> Result<JSONValue, ClubmateError>

    public static let topic = "agents.usage"
    public static let command = "agents.usage"
    private static let refreshCommand = "agents.quotas-refresh"

    public private(set) var report: UsageReport?
    public private(set) var refreshing = false
    public private(set) var failed = false

    /// Gets each answer as it came, to keep it for the time with no line.
    @ObservationIgnored public var onAnswer: ((JSONValue) -> Void)?
    @ObservationIgnored private let run: Run
    /// An answer that was asked for before the last news is old.
    @ObservationIgnored private var turn = 0
    @ObservationIgnored private var reset: Task<Void, Never>?

    public init(run: @escaping Run) {
        self.run = run
    }

    public func load() async {
        await ask(Self.command)
    }

    /// Asks each provider that can tell. It runs no turn.
    public func refresh() async {
        guard !refreshing else { return }
        refreshing = true
        defer { refreshing = false }
        // A Mac from before this command has only what its turns told.
        if await ask(Self.refreshCommand) { return failed = false }
        failed = await !ask(Self.command)
    }

    @discardableResult
    private func ask(_ command: String) async -> Bool {
        let asked = turn
        guard case .success(let value) = await run(CommandInvocation(id: command, args: .object([:]))) else { return false }
        if asked == turn { receive(value) }
        return true
    }

    public func receive(_ value: JSONValue) {
        guard let report = try? value.decode(UsageReport.self) else { return }
        turn += 1
        show(report)
        onAnswer?(value)
    }

    /// What the last line left. An answer of this run is newer.
    public func recall(_ value: JSONValue) {
        guard report == nil, let kept = try? value.decode(UsageReport.self) else { return }
        report = kept
    }

    public func clear() {
        turn += 1
        reset?.cancel()
        (report, failed) = (nil, false)
    }

    private func show(_ report: UsageReport) {
        if report != self.report { self.report = report }
        failed = false
        reset?.cancel()
        guard let next = report.nextReset(after: .now) else { return }
        // The plugin tells which window counts after the reset. It publishes nothing by itself then.
        reset = Task { [weak self] in
            try? await Task.sleep(for: .seconds(next.timeIntervalSinceNow + 1), clock: .continuous)
            if !Task.isCancelled { await self?.load() }
        }
    }
}
