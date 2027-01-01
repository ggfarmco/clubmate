import Foundation

public struct CommandInvocation: Sendable, Equatable {
    public let id: String
    public let args: JSONValue

    public init(id: String, args: JSONValue = .null) {
        self.id = id
        self.args = args
    }

    public static func new(section: String?, commands: [Command], args: JSONValue = .null) -> CommandInvocation? {
        resolve("new", section: section, commands: commands).map { CommandInvocation(id: $0, args: args) }
    }

    public static func new(_ target: ShellNew, commands: [Command]) -> CommandInvocation? {
        let section = if case .plugin(let plugin) = target { plugin } else { AgentsSection.id }
        return new(section: section, commands: commands)
    }

    /// The computer lists only the commands that the person has a right for. An empty list has not arrived yet.
    public static func offersNew(_ target: ShellNew, commands: [Command]) -> Bool {
        let section = if case .plugin(let plugin) = target { plugin } else { AgentsSection.id }
        let id = [FactorySection.id: "factory.idea", "wiki": "wiki.write"][section] ?? "\(section).new"
        return commands.isEmpty || commands.contains { $0.id == id }
    }

    public static func close(section: String?, main: SDUINode?, commands: [Command]) -> CommandInvocation? {
        guard let session = main?.surfaceSessionID, let id = resolve("close", section: section, commands: commands) else { return nil }
        return CommandInvocation(id: id, args: .object(["sessionId": .string(session)]))
    }

    private static func resolve(_ verb: String, section: String?, commands: [Command]) -> String? {
        guard let section else { return nil }
        let id = "\(section).\(verb)"
        return commands.contains { $0.id == id } ? id : nil
    }
}

public enum TerminalsSection {
    public static let id = "terminals"
    public static let busyCommand = "terminals.busy"
    public static let closeCommand = "terminals.close"
    public static let newCommand = "terminals.new"
    public static let restartCommand = "terminals.restart"
    public static let renameCommand = "terminals.rename"
    public static let instancesCommand = "terminals.instances"
    public static let instancesTopic = "terminals.instances"
    public static let closedTopic = "terminals.closed"
    public static let sidebarSlot = "terminals.sidebar"
    public static let listSlot = "terminals.list"

    public static func close(_ id: String) -> CommandInvocation {
        CommandInvocation(id: closeCommand, args: .object(["sessionId": .string(id)]))
    }

    public static func asking(_ id: String, restart: Bool = false) -> CommandInvocation {
        CommandInvocation(id: busyCommand, args: .object(["sessionId": .string(id), "for": .string(restart ? "restart" : "close")]))
    }

    public static func selectEvent(workspace: String, session: String) -> UIEvent {
        UIEvent(workspaceId: workspace, slot: sidebarSlot, nodeId: id, action: "select", value: .string(session))
    }

    public static func close(sidebar: SDUINode?, commands: [Command]) -> CommandInvocation? {
        guard let selected = sidebar?.node(type: "list", id: id)?.string("selected"), !selected.isEmpty,
              commands.contains(where: { $0.id == closeCommand }) else { return nil }
        return CommandInvocation(id: closeCommand, args: .object(["sessionId": .string(selected)]))
    }

    public static func question(_ result: JSONValue, action: String) -> CloseQuestion? {
        if let question = try? result["close"]?.decode(CloseQuestion.self) { return question }
        guard result["busy"]?.boolValue == true else { return nil }
        return CloseQuestion(title: "“\(result["process"]?.stringValue ?? "")” is running. \(action) the terminal?", action: action)
    }
}

public struct CloseQuestion: Decodable, Equatable, Sendable {
    public let title: String
    public let text: String
    public let files: [String]?
    public let button: String
    public private(set) var loses = true

    private enum CodingKeys: CodingKey {
        case title, text, files, button
    }

    public init(title: String, action: String) {
        self.title = title
        text = ""
        files = nil
        button = action
        loses = false
    }
}

public enum AgentsSection {
    public static let sheetSlot = "agents.sheet"
    public static let foldersSlot = "agents.folders"
    public static let id = "agents"
    public static let closeCommand = "agents.close"
    public static let discardCommand = "agents.discard"
    public static let busyCommand = "agents.busy"
    public static let stepCommand = "agents.step"
    public static let jumpCommand = "agents.jump"
    public static let lastCommand = "agents.last"
    public static let offerTakeCommand = "agents.offer-take"
    public static let needsCommand = "agents.needs"
    public static let searchCommand = "agents.search"
    public static let decideCommand = "agents.decide"
    static let refusedAction = "refusedStart"
    public static let newAction = "new"
    public static let decideLocal = "decide"
    public static let decidePage = id + ":page/" + decideLocal
    public static let awayCommand = "agents.away-open"
    public static let awayActivity = "agents:page/away"
    public static let startActivity = "agents:page/start"
    public static let openToggleCommand = "agents.open-toggle"
    public static let sidebarSlot = "agents.sidebar"
    public static let asideSlot = "agents.aside"
    public static let successorTopic = "agents.successor"
    public static let asideHideAction = "asideHide"
    public static let mainSlot = "agents.main"
    public static let sessionViewPrefix = "agents.view/session/"
    public static let pageViewPrefix = "agents.view/page/"
    static let trees = ["sessions", "searchResults"]

    public static func showsAside(_ tree: SDUINode?) -> Bool {
        guard let tree else { return false }
        return tree.type != "empty"
    }

    public static func isSession(_ id: String) -> Bool {
        id.hasPrefix("agt_") && !id.contains(":") && !id.contains("/")
    }

    public static func shownSession(_ tree: SDUINode?) -> String? {
        [tree?.firstNode(type: "header")?.headerCorner?.id, tree?.firstNode(type: "composer")?.id]
            .compactMap { $0.map { String($0.prefix { $0 != "/" }) } }
            .first(where: isSession)
    }

    public static func hideAside(_ tree: SDUINode?, workspace: String) -> UIEvent? {
        guard let tree, showsAside(tree) else { return nil }
        guard let session = shownSession(tree) else { return nil }
        return UIEvent(workspaceId: workspace, slot: asideSlot, nodeId: session + "/" + asideHideAction, action: asideHideAction)
    }

    public static func close(sidebar: SDUINode?, aside: SDUINode? = nil, focused: String? = nil, inAside: Bool = false, commands: [Command]) -> CommandInvocation? {
        guard commands.contains(where: { $0.id == closeCommand }) else { return nil }
        let shown = shownSession(aside)
        if let shown, inAside || focused.map({ String($0.prefix { $0 != "/" }) }) == shown {
            return CommandInvocation(id: closeCommand, args: .object(["session": .string(shown)]))
        }
        guard let selected = selected(sidebar: sidebar) else { return nil }
        return CommandInvocation(id: closeCommand, args: .object(["session": .string(selected)]))
    }

    public static func tree(_ sidebar: SDUINode?) -> SDUINode? {
        trees.lazy.compactMap { sidebar?.node(type: "tree", id: $0) }.first
    }

    static func roots(_ sidebar: SDUINode?) -> [SDUITreeRoot] {
        tree(sidebar)?.treeRoots() ?? []
    }

    public static func branch(of root: String, sidebar: SDUINode?) -> String? {
        roots(sidebar).first { $0.path == root }?.name
    }

    public static func worktree(of row: String, sidebar: SDUINode?, home: String?) -> String? {
        let roots = roots(sidebar)
        return roots.isEmpty ? home : roots.first { $0.asides.contains(row) }?.path
    }

    public static func title(of session: String, sidebar: SDUINode?) -> String? {
        func find(_ items: [SDUITreeItem]) -> String? {
            for item in items {
                if item.id == session { return item.item.label }
                if let label = find(item.children) { return label }
            }
            return nil
        }
        return trees.lazy.compactMap { sidebar?.node(type: "tree", id: $0).flatMap { find($0.treeItems()) } }.first
    }

        public static func selected(sidebar: SDUINode?) -> String? {
        trees.lazy.compactMap { sidebar?.node(type: "tree", id: $0)?.string("selected") }.first { !$0.isEmpty }
    }

    public static func busyMessage(_ result: JSONValue) -> String? {
        guard case .object(let fields) = result, fields["busy"] == .bool(true), let message = fields["message"]?.stringValue, !message.isEmpty else { return nil }
        return message
    }

    /// The window does step and jump by itself on the rows it shows. The plugin has no such commands; it only has to run.
    private static func moves(_ commands: [Command]) -> Bool {
        commands.contains { $0.id == needsCommand }
    }

    public static func step(_ by: Int, commands: [Command]) -> CommandInvocation? {
        guard moves(commands) else { return nil }
        return CommandInvocation(id: stepCommand, args: .object(["by": .number(Double(by))]))
    }

    public static func jump(_ n: Int, commands: [Command]) -> CommandInvocation? {
        guard moves(commands) else { return nil }
        return CommandInvocation(id: jumpCommand, args: .object(["n": .number(Double(n))]))
    }

    public static func needs(_ by: Int, commands: [Command]) -> CommandInvocation? {
        guard commands.contains(where: { $0.id == needsCommand }) else { return nil }
        return CommandInvocation(id: needsCommand, args: .object(["by": .number(Double(by))]))
    }

    public static func decide(commands: [Command]) -> CommandInvocation? {
        guard commands.contains(where: { $0.id == decideCommand }) else { return nil }
        return CommandInvocation(id: decideCommand, args: .object([:]))
    }

    public static func openToggle(commands: [Command]) -> CommandInvocation? {
        guard commands.contains(where: { $0.id == openToggleCommand }) else { return nil }
        return CommandInvocation(id: openToggleCommand, args: .object([:]))
    }

    public static func last(section: String?, commands: [Command]) -> CommandInvocation? {
        guard section == id, commands.contains(where: { $0.id == lastCommand }) else { return nil }
        return CommandInvocation(id: lastCommand, args: .object([:]))
    }
}

extension SDUINode {
    public func node(type: String, id: String) -> SDUINode? {
        if self.type == type, self.id == id { return self }
        return children.lazy.compactMap { $0.node(type: type, id: id) }.first
    }

    public var surfaceSessionID: String? {
        if type == "surface" { return string("sessionId") }
        return children.lazy.compactMap(\.surfaceSessionID).first
    }
}
