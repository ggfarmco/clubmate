import Foundation

public struct Workspace: Codable, Sendable, Equatable {
    public struct Folder: Codable, Sendable, Equatable {
        public let path: String
        public let worktree: String?
        public let missing: Bool
        public let addedBy: String?
        public let addedAt: Date?
        public let addedAfk: Bool
        public let seen: Bool

        public init(from decoder: any Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            path = try container.decode(String.self, forKey: .path)
            worktree = try container.decodeIfPresent(String.self, forKey: .worktree)
            missing = try container.decodeIfPresent(Bool.self, forKey: .missing) ?? false
            addedBy = try container.decodeIfPresent(String.self, forKey: .addedBy)
            addedAt = try container.decodeIfPresent(Date.self, forKey: .addedAt)
            addedAfk = try container.decodeIfPresent(Bool.self, forKey: .addedAfk) ?? false
            seen = try container.decodeIfPresent(Bool.self, forKey: .seen) ?? true
        }
    }

    public let id: String
    public let name: String
    public let folders: [Folder]
    public let createdAt: Date
    public let home: Bool
    public let lastOpenedAt: Date?

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        name = try container.decode(String.self, forKey: .name)
        folders = try container.decodeIfPresent([Folder].self, forKey: .folders) ?? []
        createdAt = try container.decode(Date.self, forKey: .createdAt)
        home = try container.decodeIfPresent(Bool.self, forKey: .home) ?? false
        lastOpenedAt = try container.decodeIfPresent(Date.self, forKey: .lastOpenedAt)
    }

    private init(_ other: Workspace, id: String) {
        self.id = id
        name = other.name
        folders = other.folders
        createdAt = other.createdAt
        home = false
        lastOpenedAt = other.lastOpenedAt
    }

    /// The workspace of another computer under its key on this Mac. Only this Mac has the home workspace of the windows.
    public func on(_ computer: String) -> Workspace {
        Workspace(self, id: WorkspaceKey.mark(id, of: computer))
    }

    public static func home(in workspaces: [Workspace]) -> Workspace? {
        workspaces.first { $0.home }
    }

    public static func recents(_ workspaces: [Workspace], hiddenBefore cutoff: Date? = nil) -> [Workspace] {
        workspaces
            .filter { workspace in
                guard !workspace.home else { return false }
                guard let cutoff else { return true }
                return workspace.lastOpenedAt.map { $0 > cutoff } ?? false
            }
            .sorted { ($0.lastOpenedAt ?? .distantPast, $0.createdAt) > ($1.lastOpenedAt ?? .distantPast, $1.createdAt) }
    }
}

public struct Command: Codable, Sendable, Equatable {
    public let id: String
    public let title: String
    public let plugin: String
    public let pluginName: String
    public let hidden: Bool
    public let confirm: String
    public let running: Bool
    public let needs: [String]

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        title = try container.decode(String.self, forKey: .title)
        plugin = try container.decode(String.self, forKey: .plugin)
        pluginName = try container.decodeIfPresent(String.self, forKey: .pluginName) ?? ""
        hidden = try container.decode(Bool.self, forKey: .hidden)
        confirm = try container.decodeIfPresent(String.self, forKey: .confirm) ?? ""
        running = try container.decodeIfPresent(Bool.self, forKey: .running) ?? true
        needs = try container.decodeIfPresent([String].self, forKey: .needs) ?? []
    }

    /// A window does these itself, so they work also where the core refuses the command.
    private static let doneByWindow: Set<String> = [
        "agents.new", "agents.step", "agents.jump", "agents.last", "agents.needs", "agents.decide", "agents.open-toggle",
        "agents.away-open", "agents.times-open", "agents.gates-open", "agents.graph-start", "agents.cleanup-sheet", "backlog.new",
        "factory.idea",
    ]

    /// False for a command that the core of another computer refuses.
    public var worksRemotely: Bool {
        !needs.contains("local") || Self.doneByWindow.contains(id)
    }
}

public struct PingResult: Codable, Sendable, Equatable {
    public let version: String
    public let pid: Int
    public let sessionProtocol: Int?
    public let flavor: String?
    public let bundle: String?
}
