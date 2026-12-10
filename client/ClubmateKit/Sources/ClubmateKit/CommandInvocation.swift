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

    public static func close(section: String?, main: SDUINode?, commands: [Command]) -> CommandInvocation? {
        guard let session = main?.surfaceSessionID, let id = resolve("close", section: section, commands: commands) else { return nil }
        return CommandInvocation(id: id, args: .object(["sessionId": .string(session)]))
    }

    public static func shouldAutoNew(section: SectionInfo?, main: SDUINode?) -> Bool {
        section?.autoNew == true && main?.type == "empty"
    }

    private static func resolve(_ verb: String, section: String?, commands: [Command]) -> String? {
        guard let section else { return nil }
        let id = "\(section).\(verb)"
        return commands.contains { $0.id == id } ? id : nil
    }
}

public struct AutoNewGate: Sendable {
    public struct Key: Equatable, Sendable {
        public let section: String?
        public let loaded: Bool

        public init(section: String?, loaded: Bool) {
            self.section = section
            self.loaded = loaded
        }
    }

    private var done: String?

    public init() {}

    public mutating func fires(from old: Key, to new: Key, section: SectionInfo?, main: SDUINode?) -> Bool {
        if old == new || old.section != new.section { done = nil }
        guard let selected = new.section, main != nil, done != selected else { return false }
        done = selected
        return CommandInvocation.shouldAutoNew(section: section, main: main)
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
    public static let sidebarSlot = "terminals.sidebar"
    public static let listSlot = "terminals.list"

    public static func close(_ id: String) -> CommandInvocation {
        CommandInvocation(id: closeCommand, args: .object(["sessionId": .string(id)]))
    }

    public static func selectEvent(workspace: String, session: String) -> UIEvent {
        UIEvent(workspaceId: workspace, slot: sidebarSlot, nodeId: id, action: "select", value: .string(session))
    }

    public static func close(sidebar: SDUINode?, commands: [Command]) -> CommandInvocation? {
        guard let selected = sidebar?.node(type: "list", id: id)?.string("selected"), !selected.isEmpty,
              commands.contains(where: { $0.id == closeCommand }) else { return nil }
        return CommandInvocation(id: closeCommand, args: .object(["sessionId": .string(selected)]))
    }

    public static func busyMessage(_ result: JSONValue) -> String? {
        guard case .object(let fields) = result, fields["busy"] == .bool(true) else { return nil }
        return "“\(fields["process"]?.stringValue ?? "")” is running. Close the terminal?"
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
    public static let selectCommand = "agents.select"
    public static let offerTakeCommand = "agents.offer-take"
    public static let needsCommand = "agents.needs"
    public static let openToggleCommand = "agents.open-toggle"
    public static let sidebarSlot = "agents.sidebar"
    public static let asideSlot = "agents.aside"
    public static let successorTopic = "agents.successor"
    public static let asideHideAction = "asideHide"
    public static let tourPanelAction = "tourPanel"
    public static let mainSlot = "agents.main"
    public static let sessionViewPrefix = "agents.view/session/"
    static let trees = ["sessions", "searchResults"]

    public static func showsAside(_ tree: SDUINode?) -> Bool {
        guard let tree else { return false }
        return tree.type != "empty"
    }

    public static func isSession(_ id: String) -> Bool {
        id.hasPrefix("agt_") && !id.contains(":") && !id.contains("/")
    }

    public static func shownSession(_ tree: SDUINode?) -> String? {
        (tree?.firstNode(type: "header")?.headerCorner?.id ?? tree?.firstNode(type: "composer")?.id).map { String($0.prefix { $0 != "/" }) }
    }

    public static func hideAside(_ tree: SDUINode?, workspace: String) -> UIEvent? {
        guard let tree, showsAside(tree) else { return nil }
        if GuideTour.isTour(tree) { return tree.id.map { UIEvent(workspaceId: workspace, slot: asideSlot, nodeId: $0, action: tourPanelAction) } }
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

    public static func branch(of root: String, sidebar: SDUINode?) -> String? {
        func find(_ items: [SDUITreeItem]) -> String? {
            for item in items {
                if item.id == SidebarDrawer.groupPrefix + root { return item.item.label }
                if let found = find(item.children) { return found }
            }
            return nil
        }
        return trees.lazy.compactMap { find(sidebar?.node(type: "tree", id: $0)?.treeItems() ?? []) }.first
    }

    public static func worktree(of row: String, sidebar: SDUINode?, home: String?) -> String? {
        let prefix = SidebarDrawer.groupPrefix
        func items(_ all: [SDUITreeItem]) -> [SDUITreeItem] { all.flatMap { [$0] + items($0.children) } }
        let all = trees.flatMap { sidebar?.node(type: "tree", id: $0)?.treeItems() ?? [] }
        let session = items(all).first { $0.id == row }?.target ?? row
        func find(_ items: [SDUITreeItem], group: String?) -> String?? {
            for item in items {
                if item.id == session, item.mirrorOf == nil { return .some(group) }
                if let found = find(item.children, group: item.id.hasPrefix(prefix) ? item.id : group) { return found }
            }
            return nil
        }
        guard let found = find(all, group: nil) else { return nil }
        guard let group = found else { return home }
        let path = String(group.dropFirst(prefix.count))
        return path.hasPrefix("/") ? path : nil
    }

    public static func columnSession(_ column: SDUINode?) -> String? {
        column?.firstNode(type: "composer")?.id.map { String($0.prefix { $0 != "/" }) }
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

    public static func step(_ by: Int, commands: [Command]) -> CommandInvocation? {
        guard commands.contains(where: { $0.id == stepCommand }) else { return nil }
        return CommandInvocation(id: stepCommand, args: .object(["by": .number(Double(by))]))
    }

    public static func jump(_ n: Int, commands: [Command]) -> CommandInvocation? {
        guard commands.contains(where: { $0.id == jumpCommand }) else { return nil }
        return CommandInvocation(id: jumpCommand, args: .object(["n": .number(Double(n))]))
    }

    public static func needs(_ by: Int, commands: [Command]) -> CommandInvocation? {
        guard commands.contains(where: { $0.id == needsCommand }) else { return nil }
        return CommandInvocation(id: needsCommand, args: .object(["by": .number(Double(by))]))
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
    func node(type: String, id: String) -> SDUINode? {
        if self.type == type, self.id == id { return self }
        return children.lazy.compactMap { $0.node(type: type, id: id) }.first
    }

    func firstNode(type: String) -> SDUINode? {
        if self.type == type { return self }
        return children.lazy.compactMap { $0.firstNode(type: type) }.first
    }

    public var surfaceSessionID: String? {
        if type == "surface" { return string("sessionId") }
        return children.lazy.compactMap(\.surfaceSessionID).first
    }
}
