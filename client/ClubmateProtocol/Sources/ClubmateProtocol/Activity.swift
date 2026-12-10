import Foundation

public enum ActivityKind: String, Codable, Sendable {
    case session
    case nvim
    case terminal
    case page

    public init(from decoder: any Decoder) throws {
        let raw = try decoder.singleValueContainer().decode(String.self)
        self = ActivityKind(rawValue: raw) ?? .page
    }
}

public enum ActivityState: String, Codable, Sendable {
    case running
    case needsYou
    case done
    case exited
    case notStarted

    public init(from decoder: any Decoder) throws {
        let raw = try decoder.singleValueContainer().decode(String.self)
        self = ActivityState(rawValue: raw) ?? .running
    }
}

public struct Activity: Codable, Sendable, Equatable, Identifiable {
    public let id: String
    public let kind: ActivityKind
    public let title: String
    public let glyph: String?
    public let model: String?
    public let root: String?
    public let state: ActivityState
    public let word: String
    public let ask: Bool

    public init(id: String, kind: ActivityKind, title: String, glyph: String? = nil, model: String? = nil, root: String? = nil, state: ActivityState = .running, word: String = "", ask: Bool = false) {
        self.id = id
        self.kind = kind
        self.title = title
        self.glyph = glyph
        self.model = model
        self.root = root
        self.state = state
        self.word = word
        self.ask = ask
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        kind = try container.decode(ActivityKind.self, forKey: .kind)
        title = try container.decodeIfPresent(String.self, forKey: .title) ?? ""
        glyph = try container.decodeIfPresent(String.self, forKey: .glyph)
        model = try container.decodeIfPresent(String.self, forKey: .model)
        root = try container.decodeIfPresent(String.self, forKey: .root)
        state = try container.decodeIfPresent(ActivityState.self, forKey: .state) ?? .running
        word = try container.decodeIfPresent(String.self, forKey: .word) ?? ""
        ask = try container.decodeIfPresent(Bool.self, forKey: .ask) ?? false
    }
}

public struct Activities: Codable, Sendable, Equatable {
    public let workspace: String
    public let plugin: String
    public let list: [Activity]

    public init(workspace: String, plugin: String, list: [Activity]) {
        self.workspace = workspace
        self.plugin = plugin
        self.list = list
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try container.decode(String.self, forKey: .workspace)
        plugin = try container.decode(String.self, forKey: .plugin)
        list = try container.decodeIfPresent([Activity].self, forKey: .list) ?? []
    }
}

public struct ActivitySuggestion: Codable, Sendable, Equatable {
    public let suggested: [String]
    public let recent: [String]

    public init(suggested: [String] = [], recent: [String] = []) {
        self.suggested = suggested
        self.recent = recent
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        suggested = try container.decodeIfPresent([String].self, forKey: .suggested) ?? []
        recent = try container.decodeIfPresent([String].self, forKey: .recent) ?? []
    }
}

public enum ActivityID {
    public static let sessionPrefix = "agents:session/"
    public static let nvimPrefix = "editor-nvim:"
    public static let terminalPrefix = "terminals:"

    public static func session(_ id: String) -> String { sessionPrefix + id }
    public static func nvim(root: String) -> String { nvimPrefix + root }
    public static func terminal(_ id: String) -> String { terminalPrefix + id }

    public static let mainLocal = "main"

    public static func main(_ plugin: String) -> String {
        plugin + ":" + mainLocal
    }

    public static func kind(of activity: String) -> ActivityKind {
        if local(of: activity) == mainLocal { return .page }
        if activity.hasPrefix(sessionPrefix) { return .session }
        if activity.hasPrefix(nvimPrefix) { return .nvim }
        if activity.hasPrefix(terminalPrefix) { return .terminal }
        return .page
    }

    public static func sessionID(of activity: String) -> String? {
        activity.hasPrefix(sessionPrefix) ? String(activity.dropFirst(sessionPrefix.count)) : nil
    }

    public static func nvimRoot(of activity: String) -> String? {
        kind(of: activity) == .nvim ? String(activity.dropFirst(nvimPrefix.count)) : nil
    }

    public static func terminalID(of activity: String) -> String? {
        kind(of: activity) == .terminal ? String(activity.dropFirst(terminalPrefix.count)) : nil
    }

    public static func plugin(of activity: String) -> String {
        String(activity.prefix { $0 != ":" })
    }

    public static func local(of activity: String) -> String {
        String(activity.drop { $0 != ":" }.dropFirst())
    }
}
