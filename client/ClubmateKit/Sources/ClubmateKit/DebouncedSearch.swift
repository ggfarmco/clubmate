import Foundation

@MainActor
final class DebouncedSearch {
    private let debounce: Duration
    private var pending: Task<Void, Never>?
    private var serial = 0
    private var epoch = 0

    init(debounce: Duration) {
        self.debounce = debounce
    }

    func start(_ fetch: @escaping @MainActor (Int) async -> Void) {
        serial += 1
        let serial = serial
        pending?.cancel()
        pending = Task { [debounce] in
            if debounce > .zero {
                do { try await Task.sleep(for: debounce) } catch { return }
            }
            await fetch(serial)
        }
    }

    func retry(after delay: Duration, _ serial: Int, _ fetch: @escaping @MainActor (Int) async -> Void) {
        pending = Task {
            do { try await Task.sleep(for: delay) } catch { return }
            await fetch(serial)
        }
    }

    func isCurrent(_ serial: Int) -> Bool {
        serial == self.serial && !Task.isCancelled
    }

    func settle(while ready: () -> Bool = { true }) async -> Bool {
        let epoch = epoch
        while let task = pending {
            await task.value
            guard epoch == self.epoch, ready() else { return false }
            if pending == task { break }
        }
        return true
    }

    func cancel() {
        epoch += 1
        serial += 1
        pending?.cancel()
        pending = nil
    }
}
