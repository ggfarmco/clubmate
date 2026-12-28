import Foundation

import ClubmateProtocol

public struct PageRoute: Hashable, Sendable {
    public var route: String
    public var params: [String: String]

    public init(_ route: String, _ params: [String: String] = [:]) {
        self.route = route
        self.params = params
    }
}

/// The address of a page in a section, `<plugin>:<local>`: a window keeps the page of each section, the recents and the notifications by it.
/// `page/<name>[:<key>][?<param>=<value>&…]` names a route of the section, the other forms name an object of its own.
public enum PageAddress {
    private struct Object {
        let prefix: String
        let route: String
        let param: String
    }

    private struct Named {
        let route: String
        let param: String?
    }

    private static let objects = [
        Object(prefix: ActivityID.sessionPrefix, route: "agents.session", param: "session"),
        Object(prefix: "backlog:task/", route: "backlog.task", param: "id"),
        Object(prefix: "wiki:page/", route: "wiki.page", param: "page"),
        Object(prefix: ActivityID.terminalPrefix, route: "terminals.terminal", param: "id"),
        Object(prefix: ActivityID.nvimPrefix, route: "editor-nvim.pane", param: "root"),
    ]
    private static let agents: [String: Named] = [
        AgentsSection.decideLocal: Named(route: "agents.decide", param: nil),
        "away": Named(route: "agents.away.page", param: "report"),
        "times": Named(route: "agents.times.page", param: "day"),
        "open": Named(route: "agents.open", param: nil),
        "run": Named(route: "agents.graphs.page", param: "run"),
        "graph": Named(route: "agents.graphs.page", param: "graph"),
        "gate": Named(route: "agents.gates.page", param: "gate"),
    ]
    private static let factory: [String: String] = ["card": "card", "gate": "request", "doc": "doc", "agent": "agent", "day": "day", "page": "id", "link": "link", "needs": "", "howto": ""]
    private static let boards = ["board", "journal", "history", "team", "workflow", "people", "idea", "council", "server"]
    /// What the rows of the list call the forms of a board that does not exist yet.
    private static let newBoard = ["howto:new": "howto", "move:new": "server"]
    /// Where a list stood in the page is not a part of its address.
    private static let passing: [String: Set<String>] = ["wiki.page": ["find"]]
    private static let page = ":page/"
    private static let ask = "ask:"
    private static let askDoc = "agents.askdoc"

    public static func route(of activity: String) -> PageRoute? {
        let plugin = ActivityID.plugin(of: activity)
        guard activity != ActivityID.main(plugin), activity != AgentsSection.startActivity else { return nil }
        if let object = objects.first(where: { activity.hasPrefix($0.prefix) }) {
            let value = String(activity.dropFirst(object.prefix.count))
            return value.isEmpty ? nil : PageRoute(object.route, [object.param: value])
        }
        guard activity.hasPrefix(plugin + page) else { return nil }
        let local = activity.dropFirst(plugin.count + page.count)
        if plugin == AgentsSection.id, local.hasPrefix(ask) {
            let parts = local.dropFirst(ask.count).split(separator: "/", maxSplits: 1).map(String.init)
            return parts.count == 2 ? PageRoute(askDoc, ["session": parts[0], "doc": parts[1]]) : nil
        }
        let parts = local.split(separator: "?", maxSplits: 1).map(String.init)
        guard var head = parts.first else { return nil }
        if plugin == FactorySection.id { head = newBoard[head] ?? head }
        let words = head.split(separator: ":", maxSplits: 1).map(String.init)
        guard let name = words.first else { return nil }
        // The Workflow tab uses howto:<board>. Only howto:new opens the New board sheet.
        let workflow = plugin == FactorySection.id && name == "howto" && words.count == 2
        guard let named = named(workflow ? "workflow" : name, in: plugin) else { return nil }
        var params = parts.count > 1 ? query(parts[1]) : [:]
        if words.count > 1, let param = named.param { params[param] = words[1] }
        return PageRoute(named.route, params)
    }

    public static func activity(of page: PageRoute) -> String? {
        if let object = objects.first(where: { $0.route == page.route }) { return page.params[object.param].map { object.prefix + $0 } }
        if page.route == askDoc {
            guard let session = page.params["session"], let doc = page.params["doc"] else { return nil }
            return ActivityID.askPrefix + session + "/" + doc
        }
        guard let plugin = page.route.split(separator: ".").first.map(String.init), let (name, param) = name(of: page, in: plugin) else { return nil }
        let key = param.flatMap { page.params[$0] }.map { ":" + $0 } ?? ""
        let rest = page.params.filter { $0.key != param && !$0.value.isEmpty }.sorted { $0.key < $1.key }.map { "\($0.key)=\(escaped($0.value))" }
        return plugin + self.page + name + key + (rest.isEmpty ? "" : "?" + rest.joined(separator: "&"))
    }

    /// The same page, also when one of them holds what only passes through it.
    public static func same(_ a: PageRoute, _ b: PageRoute) -> Bool {
        a.route == b.route && a.params.filter { passing[a.route]?.contains($0.key) != true } == b.params.filter { passing[b.route]?.contains($0.key) != true }
    }

    private static func named(_ name: String, in plugin: String) -> Named? {
        if plugin == AgentsSection.id { return agents[name] }
        guard plugin == FactorySection.id else { return nil }
        if let param = factory[name] { return Named(route: "factory." + name, param: param.isEmpty ? nil : param) }
        return boards.contains(name) ? Named(route: "factory." + name, param: "board") : nil
    }

    private static func name(of page: PageRoute, in plugin: String) -> (String, String?)? {
        if plugin == AgentsSection.id {
            let named = agents.filter { $0.value.route == page.route }
            return (named.first { $0.value.param.map { page.params[$0] != nil } ?? true } ?? (named.count == 1 ? named.first : nil)).map { ($0.key, $0.value.param) }
        }
        let name = String(page.route.dropFirst(plugin.count + 1))
        return named(name, in: plugin).map { (name, $0.param) }
    }

    private static func query(_ text: String) -> [String: String] {
        var params: [String: String] = [:]
        for pair in text.split(separator: "&") {
            let words = pair.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false).map(String.init)
            if words.count == 2, let value = words[1].removingPercentEncoding { params[words[0]] = value }
        }
        return params
    }

    private static func escaped(_ value: String) -> String {
        value.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed.subtracting(CharacterSet(charactersIn: "&=+?"))) ?? value
    }
}
