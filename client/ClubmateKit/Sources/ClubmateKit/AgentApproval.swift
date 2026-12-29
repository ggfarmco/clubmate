import Foundation

extension ConfirmRequest {
    static let tooLong = "args too long to display"
    static let timedOut = "approval timed out"
    static let withdrawn = "approval withdrawn"
    static let margin = 5000

    public var deadline: Duration? {
        timeoutMs.map { .milliseconds(max($0 - Self.margin, 0)) }
    }

    public var detail: String {
        var lines = ["Workspace: \(workspaceName.isEmpty ? "none" : Self.capped(workspaceName))", "Command: \(Self.capped(command))"]
        if let computer { lines.insert("Computer: \(Self.capped(computer))", at: 0) }
        if let session {
            let title = session.title.isEmpty ? "untitled" : Self.capped(session.title)
            let place = session.workspaceName.isEmpty ? "" : " in \(Self.capped(session.workspaceName))"
            lines.append("Session: \(title) (\(Self.capped(session.id)))\(place)")
        }
        if let from {
            lines.append(from.title.isEmpty ? "From: \(Self.capped(from.id))" : "From: \(Self.capped(from.title)) (\(Self.capped(from.id)))")
        }
        return lines.joined(separator: "\n")
    }

    public var facts: String {
        arguments.map { "\($0.name): \($0.value)" }.joined(separator: "\n")
    }

    @MainActor
    public static func answer(_ request: ConfirmRequest, expiry: ConfirmExpiry? = nil, ask: @MainActor (ConfirmRequest, ConfirmExpiry) async -> Bool) async -> ConfirmReply {
        guard request.fitsDisplay else { return ConfirmReply(approved: false, reason: tooLong) }
        let expiry = expiry ?? ConfirmExpiry()
        if expiry.expired { return ConfirmReply(approved: false, reason: expiry.reason) }
        let timer = request.deadline.map { deadline in
            Task { @MainActor in
                guard (try? await Task.sleep(for: deadline)) != nil else { return }
                expiry.expire()
            }
        }
        defer { timer?.cancel() }
        let approved = await ask(request, expiry)
        if expiry.expired { return ConfirmReply(approved: false, reason: expiry.reason) }
        return ConfirmReply(approved: approved, reason: nil)
    }

    /// Answers a question of another computer. The line cancels the task when the question is withdrawn or the line goes away, and then the sheet closes too.
    @MainActor
    public static func answer(_ params: JSONValue, from computer: String, ask: @escaping @MainActor (ConfirmRequest, ConfirmExpiry) async -> Bool) async throws -> Bool {
        var request = try params.decode(ConfirmRequest.self)
        request.computer = computer
        let expiry = ConfirmExpiry()
        return await withTaskCancellationHandler {
            await answer(request, expiry: expiry, ask: ask).approved
        } onCancel: {
            Task { @MainActor in expiry.expire(withdrawn) }
        }
    }
}

@MainActor
public final class ConfirmExpiry {
    public private(set) var expired = false
    public private(set) var reason = ConfirmRequest.timedOut
    private var actions: [@MainActor () -> Void] = []

    public init() {}

    public func onExpire(_ action: @escaping @MainActor () -> Void) {
        if expired { return action() }
        actions.append(action)
    }

    func expire(_ reason: String = ConfirmRequest.timedOut) {
        guard !expired else { return }
        expired = true
        self.reason = reason
        let pending = actions
        actions = []
        pending.forEach { $0() }
    }
}

@MainActor
struct Withdrawals {
    static let earlyCap = 32
    static let earlyAge: Duration = .seconds(30)

    private var open: [String: (expiry: ConfirmExpiry, reason: String)] = [:]
    private var early: [(id: String, at: ContinuousClock.Instant)] = []

    mutating func track(_ id: String?, reason: String, now: ContinuousClock.Instant = .now) -> ConfirmExpiry {
        let expiry = ConfirmExpiry()
        guard let id else { return expiry }
        prune(now)
        if let index = early.firstIndex(where: { $0.id == id }) {
            early.remove(at: index)
            expiry.expire(reason)
        }
        open[id] = (expiry, reason)
        return expiry
    }

    mutating func finish(_ id: String?) {
        if let id { open[id] = nil }
    }

    mutating func withdraw(_ id: String, now: ContinuousClock.Instant = .now) {
        if let entry = open[id] { return entry.expiry.expire(entry.reason) }
        prune(now)
        early.append((id, now))
        if early.count > Self.earlyCap { early.removeFirst(early.count - Self.earlyCap) }
    }

    private mutating func prune(_ now: ContinuousClock.Instant) {
        early.removeAll { now - $0.at > Self.earlyAge }
    }
}

public struct ConfirmReply: Encodable, Sendable, Equatable {
    public let approved: Bool
    public let reason: String?

    public init(approved: Bool, reason: String?) {
        self.approved = approved
        self.reason = reason
    }
}
