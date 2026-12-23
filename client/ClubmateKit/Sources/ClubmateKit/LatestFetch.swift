import Foundation

@MainActor
public final class LatestFetch {
    private static let spacing = Duration.milliseconds(250)
    private static let firstRetry = Duration.seconds(2)
    private static let lastRetry = Duration.seconds(60)

    private let fetch: @MainActor () async -> Bool
    private var running: Task<Void, Never>?
    private var pause: Task<Void, Never>?
    private var wanted = false
    private var retry = firstRetry

    public init(_ fetch: @escaping @MainActor () async -> Bool) {
        self.fetch = fetch
    }

    public func ask() {
        wanted = true
        retry = Self.firstRetry
        pause?.cancel()
        guard running == nil else { return }
        running = Task { [weak self] in
            while let self, self.wanted {
                self.wanted = false
                let good = await self.fetch()
                try? await Task.sleep(for: Self.spacing)
                if !good { await self.waitToRetry() }
            }
            self?.running = nil
        }
    }

    private func waitToRetry() async {
        guard !wanted else { return }
        let wait = Task { _ = try? await Task.sleep(for: self.retry) }
        pause = wait
        await wait.value
        pause = nil
        guard !wanted else { return }
        retry = min(retry * 2, Self.lastRetry)
        wanted = true
    }
}
