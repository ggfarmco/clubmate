import Foundation

public struct Hello: Codable, Sendable, Equatable {
    public let computer: ComputerInfo
    public let version: String
    public let commands: [String]
    public let topics: [String]
    public let ui: Bool
    public let requests: Bool
    public let reports: Bool
    public let rename: Bool
    public let tunnel: RelayRoute?

    public init(computer: ComputerInfo, version: String, commands: [String], topics: [String], ui: Bool = false, requests: Bool = false, reports: Bool = false, rename: Bool = false, tunnel: RelayRoute? = nil) {
        self.computer = computer
        self.version = version
        self.commands = commands
        self.topics = topics
        self.ui = ui
        self.requests = requests
        self.reports = reports
        self.rename = rename
        self.tunnel = tunnel
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        computer = try c.decode(ComputerInfo.self, forKey: .computer)
        version = try c.decode(String.self, forKey: .version)
        commands = try c.decode([String].self, forKey: .commands)
        topics = try c.decode([String].self, forKey: .topics)
        ui = try c.decodeIfPresent(Bool.self, forKey: .ui) ?? false
        requests = try c.decodeIfPresent(Bool.self, forKey: .requests) ?? false
        reports = try c.decodeIfPresent(Bool.self, forKey: .reports) ?? false
        rename = try c.decodeIfPresent(Bool.self, forKey: .rename) ?? false
        tunnel = try? c.decodeIfPresent(RelayRoute.self, forKey: .tunnel)
    }
}

public struct Workspace: Codable, Sendable, Equatable, Identifiable, Hashable {
    public struct Folder: Codable, Sendable, Equatable, Hashable {
        public let path: String
        public var seen: Bool?

        public init(path: String, seen: Bool? = nil) {
            self.path = path
            self.seen = seen
        }
    }

    public struct Away: Codable, Sendable, Equatable, Hashable {
        public let words: String
        public let broken: Bool

        public init(words: String, broken: Bool = false) {
            self.words = words
            self.broken = broken
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            words = try c.decode(String.self, forKey: .words)
            broken = try c.decodeIfPresent(Bool.self, forKey: .broken) ?? false
        }
    }

    public struct Activity: Codable, Sendable, Equatable, Hashable {
        public let needsYou: Int
        public let running: Int
        public let failed: Int
        public let lastActiveAt: Date?
        public let away: Away?
        public let waiting: [WaitingRow]?

        public init(needsYou: Int = 0, running: Int = 0, failed: Int = 0, lastActiveAt: Date? = nil, away: Away? = nil, waiting: [WaitingRow]? = nil) {
            self.needsYou = needsYou
            self.running = running
            self.failed = failed
            self.lastActiveAt = lastActiveAt
            self.away = away
            self.waiting = waiting
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            needsYou = try c.decodeIfPresent(Int.self, forKey: .needsYou) ?? 0
            running = try c.decodeIfPresent(Int.self, forKey: .running) ?? 0
            failed = try c.decodeIfPresent(Int.self, forKey: .failed) ?? 0
            lastActiveAt = try? c.decodeIfPresent(Date.self, forKey: .lastActiveAt)
            away = try? c.decodeIfPresent(Away.self, forKey: .away)
            waiting = WaitingRow.rows(try? c.decodeIfPresent(JSONValue.self, forKey: .waiting))
        }
    }

    public struct Factory: Codable, Sendable, Equatable, Hashable {
        public let boards: Int

        public init(boards: Int) {
            self.boards = boards
        }
    }

    public let id: String
    public let name: String
    public let folders: [Folder]?
    public let home: Bool?
    public let activity: Activity?
    public let factory: Factory?

    public init(id: String, name: String, folders: [Folder]? = nil, home: Bool? = nil, activity: Activity? = nil, factory: Factory? = nil) {
        self.id = id
        self.name = name
        self.folders = folders
        self.home = home
        self.activity = activity
        self.factory = factory
    }

    public static func homeFirst(_ workspaces: [Workspace]) -> [Workspace] {
        workspaces.filter { $0.home == true } + workspaces.filter { $0.home != true }
    }

    public var foldersLine: String? {
        guard let count = folders?.count, count > 1 else { return nil }
        return "\(count) folders"
    }

    public var newFolders: String? {
        guard let count = folders?.count(where: { $0.seen == false }), count > 0 else { return nil }
        return "+\(count)"
    }
}
