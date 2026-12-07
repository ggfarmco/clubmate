import Foundation
import Observation

@MainActor
@Observable
public final class ConnectionSupervisor {
    public enum Phase: Equatable {
        case connecting
        case ready
        case reconnecting(attempt: Int)
        case failed(String)
    }

    public private(set) var phase: Phase = .connecting
    public private(set) var client: CoreClient?

    @ObservationIgnored private let connect: @MainActor () async throws -> CoreClient
    @ObservationIgnored private let sleep: @Sendable (Duration) async throws -> Void
    @ObservationIgnored private let stores: @MainActor () -> [WorkspaceUIStore]
    @ObservationIgnored private let browser: Bool
    @ObservationIgnored private var started = false
    @ObservationIgnored private var running = false
    @ObservationIgnored private var pausing: Task<Void, Never>?
    @ObservationIgnored private var skipped = false

    public init(
        connect: @escaping @MainActor () async throws -> CoreClient,
        stores: @escaping @MainActor () -> [WorkspaceUIStore] = { [] },
        browser: Bool = false,
        sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }
    ) {
        self.connect = connect
        self.stores = stores
        self.browser = browser
        self.sleep = sleep
    }

    public func start() {
        guard !started else { return }
        started = true
        supervise()
    }

    public func retry() {
        if case .reconnecting = phase {
            skipped = true
            pausing?.cancel()
            return
        }
        guard !running, case .failed = phase else { return }
        supervise()
    }

    public func attach(_ store: WorkspaceUIStore) {
        guard phase == .ready, let client else { return }
        Task { await attach(store, client) }
    }

    private func supervise() {
        running = true
        Task {
            phase = .failed(await loop())
            running = false
        }
    }

    private func loop() async -> String {
        var immediate = true
        do {
            while let client = try await establish(immediate: immediate) {
                await bind(client)
                for await _ in client.subscribeNotifications() {}
                await client.close()
                if client.stoppedIntentionally { return "Core stopped" }
                immediate = false
            }
            return "Core unreachable"
        } catch {
            return error.message
        }
    }

    private func establish(immediate: Bool) async throws(ClubmateError) -> CoreClient? {
        if immediate {
            phase = .connecting
            if let client = try await attempt() { return client }
        }
        var attempt = 1
        while attempt <= 10 {
            phase = .reconnecting(attempt: attempt)
            await pause(min(.milliseconds(500) * (1 << (attempt - 1)), .seconds(5)))
            if let client = try await self.attempt() { return client }
            attempt = skipped ? 1 : attempt + 1
            skipped = false
        }
        return nil
    }

    private func pause(_ delay: Duration) async {
        let sleep = self.sleep
        let wait = Task { _ = try? await sleep(delay) }
        pausing = wait
        await wait.value
        pausing = nil
    }

    private func attempt() async throws(ClubmateError) -> CoreClient? {
        do {
            let client = try await connect()
            do {
                try await client.register(handles: ["workspace.show", "ui.confirm", "ui.report"] + (TestMode.current ? ["ui.snapshot", "ui.present", "ui.key", "ui.pointer", "ui.latency"] : []) + (browser ? ["browser.call", "board.render"] : []))
            } catch {
                await client.close()
                throw error
            }
            return client
        } catch let error as ClubmateError where !error.isTransient {
            throw error
        } catch {
            return nil
        }
    }

    private func attach(_ store: WorkspaceUIStore, _ client: CoreClient) async {
        guard stores().contains(where: { $0 === store }) else { return }
        await store.attach(client)
    }

    private func bind(_ client: CoreClient) async {
        self.client = client
        skipped = false
        phase = .ready
        await withTaskGroup(of: Void.self) { group in
            for store in stores() {
                group.addTask { await self.attach(store, client) }
            }
        }
    }
}
