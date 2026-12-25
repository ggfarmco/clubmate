import Foundation

import ClubmateProtocol

public struct QuickPlace: Decodable, Equatable, Sendable {
    public let worktree: String
    public let label: String
    public let agentLabel: String
}

@MainActor
public struct CaptureCaller {
    public typealias Run = @MainActor (CommandInvocation) async -> Result<JSONValue, ClubmateError>

    public static let limit: Duration = .seconds(12)
    static let placeLimit: Duration = .seconds(3)
    static let command = "agents.new"

    let run: Run
    let connected: @MainActor () -> Bool
    let worktree: @MainActor () -> String?
    let limit: Duration

    public init(run: @escaping Run, connected: @escaping @MainActor () -> Bool, worktree: @escaping @MainActor () -> String?, limit: Duration = CaptureCaller.limit) {
        self.run = run
        self.connected = connected
        self.worktree = worktree
        self.limit = limit
    }

    func start(_ thought: CaptureThought) async -> Result<JSONValue, ClubmateError> {
        var args: [String: JSONValue] = ["prompt": .string(CaptureText.trimmed(thought.text)), "session": .string(thought.session)]
        var worktree = thought.worktree
        if worktree == nil { worktree = await place(nil)?.worktree }
        if let worktree, !worktree.isEmpty { args["worktree"] = .string(worktree) }
        return await run(CommandInvocation(id: Self.command, args: .object(args)))
    }

    func find(_ session: String) async -> Bool? {
        let reply = await within(min(limit, Self.placeLimit)) { await run(CommandInvocation(id: "agents.sessions", args: .object(["session": .string(session)]))) }
        guard case .success(let rows) = reply, let rows = rows.arrayValue else { return nil }
        return rows.contains { $0["id"]?.stringValue == session }
    }

    func place(_ worktree: String?) async -> QuickPlace? {
        var args: [String: JSONValue] = ["selected": .bool(true)]
        args["worktree"] = worktree.map(JSONValue.string)
        guard case .success(let reply) = await within(min(limit, Self.placeLimit), { await run(CommandInvocation(id: "agents.place", args: .object(args))) }) else { return nil }
        return try? reply.decode(QuickPlace.self)
    }

    func within(_ limit: Duration, _ work: @escaping @MainActor () async -> Result<JSONValue, ClubmateError>) async -> Result<JSONValue, ClubmateError> {
        let (replies, reply) = AsyncStream.makeStream(of: Result<JSONValue, ClubmateError>.self)
        Task { reply.yield(await work()) }
        let timer = Task {
            try? await Task.sleep(for: limit)
            reply.yield(.failure(.timeout))
        }
        defer { timer.cancel() }
        var first = replies.makeAsyncIterator()
        return await first.next() ?? .failure(.timeout)
    }
}
