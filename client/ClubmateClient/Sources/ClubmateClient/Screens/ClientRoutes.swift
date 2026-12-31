import Foundation

import ClubmateProtocol

/// Keep a version only with the decoded items it identifies. Each computer
/// owns its copies. A late reply cannot mutate the next connection's cache.
public struct ClientCatalog<Item: Decodable & Sendable>: Sendable {
    private let method: String
    private var tag = ""
    public private(set) var items: [Item] = []

    public init(_ method: String) { self.method = method }

    public func refreshed(over channel: any CoreChannel, in workspace: String = "") async throws -> Self {
        var params: [String: JSONValue] = ["ifTag": .string(tag)]
        if !workspace.isEmpty { params["workspace"] = .string(workspace) }
        let reply = try await channel.call(method, .object(params))
        guard let next = reply["tag"]?.stringValue, !next.isEmpty else { throw ChannelError.lost }
        if next == tag { return self }
        guard let rows = reply["items"] else { throw ChannelError.lost }
        var copy = self
        copy.items = try rows.decode([Item].self)
        copy.tag = next
        return copy
    }
}

/// One catalog for each workspace of a computer: a guest has other rights in each. The owner has the same ones everywhere, so one answer is enough.
public struct PlacedCatalog<Item: Decodable & Sendable>: Sendable {
    private let method: String
    private var places: [String: ClientCatalog<Item>] = [:]

    public init(_ method: String) { self.method = method }

    public func refreshed(over channel: any CoreChannel, in workspaces: [String]) async throws -> Self {
        var next = Self(method)
        for place in [""] + workspaces {
            next.places[place] = try await (places[place] ?? ClientCatalog(method)).refreshed(over: channel, in: place)
        }
        return next
    }

    public var items: [String: [Item]] { places.mapValues(\.items) }

    public subscript(_ workspace: String) -> [Item] { (places[workspace] ?? places[""])?.items ?? [] }
}

/// The pages of a computer by workspace, as its last answer named them.
public struct RouteBook: Sendable, Equatable {
    private var places: [String: ClientRoutes] = [:]

    public init() {}
    public init(_ catalog: PlacedCatalog<ClientRoutes.Route>) { places = catalog.items.mapValues(ClientRoutes.init) }
    init(_ routes: [String: [ClientRoutes.Route]]) { places = routes.mapValues(ClientRoutes.init) }

    public subscript(_ workspace: String) -> ClientRoutes { places[workspace] ?? places[""] ?? ClientRoutes() }

    public static func load(_ computer: String, from storage: any ClientStorage) async -> RouteBook {
        guard let kept = try? await storage.local(place(computer)) else { return RouteBook() }
        // An older app kept one list.
        if let one = try? kept.decode([ClientRoutes.Route].self) { return RouteBook(["": one]) }
        return RouteBook((try? kept.decode([String: [ClientRoutes.Route]].self)) ?? [:])
    }

    /// For the core of this Mac: its app is the owner.
    public static func ask(_ line: ClientLine, storage: any ClientStorage) async throws -> RouteBook {
        let routes: [ClientRoutes.Route] = try await line.call("ui.screens", JSONValue.object([:]))
        try await storage.write(local: JSONValue.encoding(["": routes]), of: place(line.signedIn.computer.id))
        return RouteBook(["": routes])
    }

    public static func save(_ catalog: PlacedCatalog<ClientRoutes.Route>, for computer: String, in storage: any ClientStorage) async throws {
        try await storage.write(local: JSONValue.encoding(catalog.items), of: place(computer))
    }

    private static func place(_ computer: String) -> ScreenRef {
        ScreenRef(workspace: WorkspaceRef(computer: computer, workspace: ""), route: "ui.screens")
    }
}

public struct ClientRoutes: Sendable, Equatable {
    public struct Route: Codable, Sendable, Equatable {
        struct Action: Codable, Sendable, Equatable {
            var needs: [String]?
        }

        var id: String
        var parent: String?
        var params: [String]?
        var presentation: String?
        var scope: String?
        var offlineIndex: String?
        var needs: [String]?
        var actions: [String: Action]?
        var behaves: ScreenBehaviour?
    }

    private static let fields: Set<String> = ["textField", "select", "toggle", "choice", "header"]

    private var byID: [String: Route]
    /// No screen of an older computer says how it behaves.
    private let isOld: Bool

    public init(_ routes: [Route] = []) {
        byID = Dictionary(routes.map { ($0.id, $0) }) { $1 }
        isOld = routes.allSatisfy { $0.behaves == nil }
    }

    public func contains(_ route: String) -> Bool { byID[route] != nil }

    public func isApp(_ route: String) -> Bool { byID[route]?.scope == "app" }

    public func isSheet(_ route: String) -> Bool { byID[route]?.presentation == "sheet" }

    public func behaviour(of route: String) -> ScreenBehaviour {
        isOld ? LegacyScreens.behaviour(of: route) : byID[route]?.behaves ?? ScreenBehaviour()
    }

    public var isEmpty: Bool { byID.isEmpty }

    /// The page that a screen lies over: nil for a root, a detail of a list and a route that is not known.
    public func page(under ref: ScreenRef) -> ScreenRef? {
        guard let parent = byID[ref.route]?.parent.flatMap({ byID[$0] }), parent.parent != nil else { return nil }
        let names = parent.params ?? []
        return ScreenRef(workspace: ref.workspace, route: parent.id, params: ref.params.filter { names.contains($0.key) })
    }

    public var offlineIndexes: [String] {
        Set(byID.values.compactMap(\.offlineIndex)).sorted()
    }

    public func needs(_ action: String, of route: String) -> [String] {
        (byID[route]?.needs ?? []) + (byID[route]?.actions?[action]?.needs ?? [])
    }

    /// A press on a link that only the computer itself can follow. A control with such an action never arrives.
    public func elsewhere(_ action: String, of route: String, open place: String, on status: LinkStatus) -> String? {
        status.elsewhere(needs: needs(action, of: route), open: place, to: action == "openFile" ? "open this file" : "do this")
    }

    public struct Marked: Sendable {
        public var tree: SDUINode
        public var line: String?
    }

    /// Greys out what this device cannot do now. Without a link that is each action that its plugin does not mark `queue`; what only moves on this device has no mark.
    public func marked(_ tree: SDUINode, on status: LinkStatus) -> Marked {
        var marked = Marked(tree: tree)
        guard status.blockedSince("") != nil else { return marked }
        var offline: [String] = []
        var submits: [String] = []
        func block(_ label: String, refused: Bool) -> String? {
            refused ? status.blockedSince(label.lowercased()) : nil
        }
        func entries(_ value: JSONValue?) -> JSONValue? {
            value?.arrayValue.map { menu in
                .array(menu.map { entry in
                    guard case .object(var fields) = entry, fields["clientAction"] == nil else { return entry }
                    let picks = fields["children"]?.arrayValue ?? []
                    let queues = (picks.isEmpty ? [entry] : picks).contains { $0["offline"]?.stringValue == "queue" }
                    let label = fields["label"]?.stringValue ?? ""
                    guard let line = block(picks.isEmpty ? label : "change \(label)", refused: !queues) else { return entry }
                    fields["disabled"] = .bool(true)
                    fields["detail"] = .string(line)
                    return .object(fields)
                })
            }
        }
        func rows(_ value: JSONValue?) -> JSONValue? {
            value?.arrayValue.map { items in
                .array(items.map { item in
                    guard case .object(var fields) = item else { return item }
                    if let menu = entries(fields["menu"]) { fields["menu"] = menu }
                    if let children = rows(fields["children"]) { fields["children"] = children }
                    return .object(fields)
                })
            }
        }
        /// The button of a form has no action of its own: it sends the form.
        func refuses(_ node: SDUINode, in form: String?) -> Bool {
            let rule = node.string("offline") ?? node.children.first { $0.type == "form" }?.string("offline") ?? (node.string("action") == nil ? form : nil)
            return rule == "refuse"
        }
        /// A field that saves by itself is off. In a form with a button only the button is: the text stays as a draft.
        func isOff(_ node: SDUINode, saves: Bool) -> Bool {
            guard Self.fields.contains(node.type) else { return false }
            return node.string("offline") == "refuse" || saves && node.string("offline") == nil
        }
        func mark(_ node: SDUINode, in form: String? = nil, saves: Bool = false) -> SDUINode {
            let form = node.type == "form" ? node.string("offline") : form
            let saves = node.type == "form" ? node.bool("autosave") == true && form == "refuse" : saves
            var node = node
            if (node.type == "form" && form == "refuse") || isOff(node, saves: saves) { node.props["disabled"] = .bool(true) }
            node.children = node.children.map { mark($0, in: form, saves: saves) }
            if node.type == "button" {
                let label = node.string("label") ?? ""
                guard let line = block(label, refused: refuses(node, in: form)) else { return node }
                if node.bool("overflow") != true {
                    offline.append(line)
                    if form != nil, node.string("action") == nil { submits.append(line) }
                }
                node.props["disabled"] = .bool(true)
                node.props["menu"] = .object(["label": .string(label), "detail": .string(line)])
                return node
            }
            for key in ["menu", "rowMenu"] {
                if let menu = entries(node.props[key]) { node.props[key] = menu }
            }
            if let items = rows(node.props["items"]) { node.props["items"] = items }
            return node
        }
        marked.tree = mark(tree)
        if offline.count == 1 { marked.line = offline[0] }
        else if submits.count == 1 { marked.line = submits[0] }
        else if !offline.isEmpty { marked.line = status.blockedSince("perform some actions") }
        return marked
    }
}
