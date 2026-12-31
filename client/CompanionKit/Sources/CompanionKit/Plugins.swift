import Foundation

public protocol CompanionPlugin {
    var id: String { get }
    var title: String { get }
    var systemImage: String { get }
    var requiredCommands: [String] { get }
}

public struct PluginRegistry {
    public let plugins: [any CompanionPlugin]

    public init(_ plugins: [any CompanionPlugin]) {
        self.plugins = plugins
    }

    @MainActor
    public func supported(by connection: ComputerConnection, in workspace: String) -> [any CompanionPlugin] {
        guard connection.hello != nil else { return [] }
        return plugins.filter { $0.requiredCommands.allSatisfy { connection.supports($0, in: workspace) } }
    }

    public func plugin(_ id: String) -> (any CompanionPlugin)? {
        plugins.first { $0.id == id }
    }
}

public enum AgentsPluginInfo {
    public static let id = "agents"
    public static let newSession = "new"
    public static let openQueue = "open"

    public static func isSession(_ detail: String) -> Bool {
        detail != newSession && detail != openQueue
    }
    public static let requiredCommands = [AgentCommand.sessions, AgentCommand.transcript, AgentCommand.prompt]
}

public enum BacklogPluginInfo {
    public static let id = "backlog"
    public static let newTask = "new"
    public static let requiredCommands = [BacklogCommand.list, BacklogCommand.add, BacklogCommand.update]
}

public enum DocsPluginInfo {
    public static let id = "docs"
    public static let requiredCommands = [DocsCommand.list]
}

public enum MorePluginInfo {
    public static let id = "more"
}

public enum InboxPluginInfo {
    public static let id = "inbox"
}

public enum FactoryPluginInfo {
    public static let id = "factory"
}

public enum WikiPluginInfo {
    public static let id = "wiki"
}
