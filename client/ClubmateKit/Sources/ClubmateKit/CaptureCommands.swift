import Foundation

import ClubmateProtocol

public enum CaptureCommand {
    public static let backlog = "backlog"
    public static let off = "Capture is off. Turn it on in Settings"

    public static func open(_ open: CaptureOpen) -> CommandInvocation? {
        switch (open.kind, open.place) {
        case (.card, true): CommandInvocation(id: "factory.reveal", args: .object(["page": .string("board:" + open.id)]))
        case (.card, false): CommandInvocation(id: "factory.reveal", args: .object(["card": .string(open.id)]))
        case (.task, true): nil
        case (.task, false): CommandInvocation(id: "backlog.reveal", args: .object(["id": .number(Double(open.id) ?? 0)]))
        case (.session, _): CommandInvocation(id: "agents.reveal", args: .object(["session": .string(open.id)]))
        }
    }
}

@MainActor
public struct CaptureCaller {
    public typealias Run = @MainActor (CommandInvocation) async -> Result<JSONValue, ClubmateError>

    public static let limit: Duration = .seconds(12)
    static let placeLimit: Duration = .seconds(3)
    static let pluginUnavailable = -32012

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

    public func model(_ store: CaptureDraftStore) -> CaptureModel {
        CaptureModel(draft: store.load(), save: { store.save($0) }, propose: propose, look: look, worktree: worktree, deliver: deliver)
    }

    func propose(_ text: String, _ kinds: [CaptureKind]) async -> CaptureKind? {
        guard case .success(let reply) = await run(CommandInvocation(id: CaptureAsk.propose, args: CaptureAsk.args(text, kinds))) else { return nil }
        return CaptureAsk.kind(reply)
    }

    func look(_ board: String?) async -> CaptureLook? {
        var args: [String: JSONValue] = ["selected": .bool(true)]
        args["board"] = board.map(JSONValue.string)
        args["worktree"] = worktree().map(JSONValue.string)
        guard case .success(let reply) = await run(CommandInvocation(id: CaptureAsk.look, args: .object(args))) else { return nil }
        return try? reply.decode(CaptureLook.self)
    }

    func deliver(_ thought: CaptureThought) async -> CaptureOutcome {
        guard connected() else { return .refused(ClubmateError.notRunning.message) }
        var args = thought.args
        if thought.kind == .session {
            args["session"] = .string(thought.session)
            if thought.worktree == nil { args["worktree"] = await place() }
        }
        switch await within(limit, CommandInvocation(id: thought.command, args: .object(args))) {
        case .success(let reply): return .sent(reply)
        case .failure(.rpc(Self.pluginUnavailable, _)): return .refused("\(thought.kind.plugin) is not running")
        case .failure(let error): if case .rpc = error { return .refused(error.commandText) } else { return .unknown }
        }
    }

    private func place() async -> JSONValue? {
        guard case .success(let reply) = await within(min(limit, Self.placeLimit), CommandInvocation(id: "agents.place", args: .object(["selected": .bool(true)]))), let worktree = reply["worktree"]?.stringValue, !worktree.isEmpty else { return nil }
        return .string(worktree)
    }

    private func within(_ limit: Duration, _ invocation: CommandInvocation) async -> Result<JSONValue, ClubmateError> {
        let (replies, reply) = AsyncStream.makeStream(of: Result<JSONValue, ClubmateError>.self)
        Task { reply.yield(await run(invocation)) }
        let timer = Task {
            try? await Task.sleep(for: limit)
            reply.yield(.failure(.timeout))
        }
        defer { timer.cancel() }
        var first = replies.makeAsyncIterator()
        return await first.next() ?? .failure(.timeout)
    }
}
