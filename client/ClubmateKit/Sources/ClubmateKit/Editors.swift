import Foundation
import Observation

public struct EditorCommand: Codable, Hashable, Sendable {
    public let id: String
    public let title: String
    public let detail: String

    public init(id: String, title: String, detail: String) {
        self.id = id
        self.title = title
        self.detail = detail
    }
}

public struct EditorState: Codable, Hashable, Sendable {
    public static let plugin = "editors"
    public static let stateCommand = "editors.state"
    static let changedTopic = "editors.changed"
    public static let openWorktreeCommand = "editors.open-worktree"

    public let commands: [EditorCommand]

    public init(commands: [EditorCommand]) {
        self.commands = commands
    }

    /// Whether the editors.state in the reply has a program that opens a worktree.
    public static func opensWorktrees(_ reply: Result<JSONValue, ClubmateError>) -> Bool {
        guard case .success(let state) = reply else { return false }
        return state["worktree"]?.objectValue != nil
    }
}

@MainActor
@Observable
public final class EditorsModel {
    public private(set) var state: EditorState?
    /// Whether the chosen editor can open a worktree.
    public private(set) var opensWorktrees = false

    @ObservationIgnored private var client: CoreClient?

    public init() {}

    public func follow(_ client: CoreClient) async {
        self.client = client
        let events = try? await client.busEvents(pattern: Topic.pluginChanged + "," + EditorState.changedTopic)
        await load()
        guard let events else { return }
        for await _ in events {
            await load()
        }
    }

    public func load() async {
        guard let client else { return }
        if let state = try? await client.editorState(), state != self.state { self.state = state }
        let opens = EditorState.opensWorktrees((try? await client.commandRun(id: EditorState.stateCommand, workspaceID: "")).map(Result.success) ?? .success(.null))
        if opens != opensWorktrees { opensWorktrees = opens }
    }
}
