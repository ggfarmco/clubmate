import Foundation
import Synchronization

import ClubmateClient
import ClubmateKit

/// Carries the calls of the windows to another computer. It lives as long as the pairing.
/// With no line it still answers from the last catalog, so the windows of that computer open and show their kept screens.
final class RemoteTransport: CoreTransport {
    static let catalog = ["ui.sections", "command.list", "workspace.list"]

    private struct State {
        var channel: (any CoreChannel)?
        var kept: [String: JSONValue] = [:]
        var name: String
    }

    /// Nothing comes here: the host reads the events of the line and gives the windows a new catalog.
    let notifications: AsyncStream<RPCNotification>
    let requests: AsyncStream<RPCRequest>
    private let notify: AsyncStream<RPCNotification>.Continuation
    private let ask: AsyncStream<RPCRequest>.Continuation
    private let state: Mutex<State>

    init(name: String) {
        state = Mutex(State(name: name))
        (notifications, notify) = AsyncStream.makeStream()
        (requests, ask) = AsyncStream.makeStream()
    }

    var kept: [String: JSONValue] { state.withLock { $0.kept } }

    func use(_ channel: (any CoreChannel)?, name: String) {
        state.withLock { ($0.channel, $0.name) = (channel, name) }
    }

    /// True when it is not what was here before.
    @discardableResult
    func keep(_ answers: [String: JSONValue]) -> Bool {
        state.withLock {
            let next = $0.kept.merging(answers) { $1 }
            defer { $0.kept = next }
            return next != $0.kept
        }
    }

    func call<P: Encodable & Sendable, R: Decodable & Sendable>(_ method: String, _ params: P, timeout: Duration) async throws -> R {
        try await answer(method, .encoding(params)).decode(R.self)
    }

    private func answer(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        if Self.catalog.contains(method) {
            guard let kept = state.withLock({ $0.kept[method] }) else { throw ClubmateError.notRunning }
            guard method != "workspace.list" else { return kept }
            let places = Self.places(kept)
            return places[params["workspace"]?.stringValue ?? ""] ?? places[""] ?? .array([])
        }
        switch method {
        case "bus.subscribe": return .object(["subscription": .string("host")])
        case "bus.unsubscribe": return .object([:])
        default: break
        }
        let (channel, name) = state.withLock { ($0.channel, $0.name) }
        guard let channel else { throw ClubmateError.rpc(code: 0, message: "\(name) is offline") }
        do {
            return try await channel.call(method, params)
        } catch let error as ChannelError {
            throw switch error {
            case .notSent: ClubmateError.rpc(code: 0, message: "\(name) is offline")
            case .lost: ClubmateError.outcomeUnknown("\(name) went offline. The action may have run.")
            case .revoked: ClubmateError.rpc(code: 0, message: "\(name) revoked the access of this Mac")
            case .refused(let code, _, let message): ClubmateError.rpc(code: code, message: message)
            }
        }
    }

    /// A catalog by workspace. An older app kept one list.
    static func places(_ kept: JSONValue?) -> [String: JSONValue] {
        kept?.objectValue ?? (kept?.arrayValue).map { ["": .array($0)] } ?? [:]
    }

    func reply<R: Encodable & Sendable>(id: Int, result: R) async throws {}
    func replyError(id: Int, code: Int, message: String) async throws {}

    func close() async {
        notify.finish()
        ask.finish()
    }
}
