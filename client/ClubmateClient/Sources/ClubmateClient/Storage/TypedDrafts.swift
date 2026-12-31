import Foundation
import Synchronization

import ClubmateProtocol

final class TypedDrafts: Sendable {
    struct Typed: Sendable {
        var value: JSONValue?
        var number: Int
    }

    private struct State {
        var waiting: [ScreenRef: Typed] = [:]
        var number = 0
        var last: [ScreenRef: Int] = [:]
        var due = false
        /// Pages whose text an action takes along that is not on the disk yet. The disk keeps the text it has.
        var held: [String: ScreenRef] = [:]
    }

    private static let retryDelay: Duration = .seconds(5)

    private let delay: Duration
    private let state = Mutex(State())

    init(delay: Duration) {
        self.delay = delay
    }

    func put(_ ref: ScreenRef, _ value: JSONValue?, write: @escaping @Sendable () async -> Void) {
        state.withLock {
            $0.number += 1
            $0.waiting[ref] = Typed(value: value, number: $0.number)
            $0.last[ref] = $0.number
        }
        schedule(after: delay, write)
    }

    func again(_ write: @escaping @Sendable () async -> Void) {
        schedule(after: Self.retryDelay, write)
    }

    func peek(_ ref: ScreenRef) -> Typed? {
        state.withLock { $0.waiting[ref] }
    }

    func snapshot(freeing actions: Set<String> = []) -> [ScreenRef: Typed] {
        state.withLock { state in
            let held = Set(state.held.filter { !actions.contains($0.key) }.values)
            return state.waiting.filter { !held.contains($0.key) }
        }
    }

    /// Grows with each edit, also with one that clears a page.
    var edits: Int { state.withLock { $0.number } }

    func hold(_ ref: ScreenRef, for action: String) {
        state.withLock { $0.held[action] = ref }
    }

    func release(_ actions: [String], write: @escaping @Sendable () async -> Void) {
        let isFreed = state.withLock { state in actions.filter { state.held.removeValue(forKey: $0) != nil }.isEmpty == false }
        if isFreed { schedule(after: delay, write) }
    }

    func mark(_ ref: ScreenRef, holding value: JSONValue) -> Int {
        state.withLock { state in
            guard let typed = state.waiting[ref], typed.value != value else { return state.number }
            return typed.number - 1
        }
    }

    func isNewer(_ ref: ScreenRef, than mark: Int) -> Bool {
        state.withLock { ($0.last[ref] ?? 0) > mark }
    }

    func written(_ drafts: [ScreenRef: Typed]) {
        state.withLock { state in
            for (ref, draft) in drafts where state.waiting[ref]?.number == draft.number {
                state.waiting[ref] = nil
            }
        }
    }

    func drop(where gone: (ScreenRef) -> Bool) {
        state.withLock { state in
            for ref in state.last.keys where gone(ref) { (state.waiting[ref], state.last[ref]) = (nil, nil) }
        }
    }

    private func schedule(after delay: Duration, _ write: @escaping @Sendable () async -> Void) {
        let starts = state.withLock { state in
            guard !state.waiting.isEmpty, !state.due else { return false }
            state.due = true
            return true
        }
        guard starts else { return }
        Task { [self] in
            try? await Task.sleep(for: delay)
            state.withLock { $0.due = false }
            await write()
        }
    }
}

extension TypedDrafts {
    func hasHeldDrafts(of id: String) -> Bool {
        state.withLock { $0.held.values.contains { $0.workspace.computer == id } }
    }
}
