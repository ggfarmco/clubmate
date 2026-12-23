import Foundation
import Observation

import ClubmateProtocol

public struct WaitingThing: Sendable, Equatable, Hashable {
    public let place: WorkspaceKey
    public let id: String
    public let target: NotifyOpen?

    public init(place: WorkspaceKey, id: String, target: NotifyOpen? = nil) {
        self.place = place
        self.id = id
        self.target = target
    }
}

@MainActor
@Observable
public final class AnswerHold {
    public static let fade: Duration = .milliseconds(200)
    public static let length: Duration = .milliseconds(600)

    public private(set) var thing: WaitingThing?
    @ObservationIgnored private var until: ContinuousClock.Instant?
    @ObservationIgnored private let now: @Sendable () -> ContinuousClock.Instant
    @ObservationIgnored private let sleep: @Sendable (Duration) async throws -> Void

    public init(now: @escaping @Sendable () -> ContinuousClock.Instant = { .now }, sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }) {
        self.now = now
        self.sleep = sleep
    }

    public func begin(_ thing: WaitingThing) {
        let end = now() + Self.length
        self.thing = thing
        until = end
        Task { [weak self, sleep] in
            try? await sleep(Self.length)
            guard let self, until == end else { return }
            self.thing = nil
            until = nil
        }
    }

    public func holds(session: String, in place: WorkspaceKey) -> Bool {
        held.map { $0.place == place && $0.id == session } ?? false
    }

    public func holds(slot: String, in place: WorkspaceKey) -> Bool {
        held.map { $0.place == place && $0.target.map { slot.hasPrefix($0.section + ".") } == true } ?? false
    }

    private var held: WaitingThing? {
        until.map { now() < $0 } == true ? thing : nil
    }
}
