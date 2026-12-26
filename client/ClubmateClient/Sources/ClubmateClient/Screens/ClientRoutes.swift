import Foundation

import ClubmateProtocol

public struct ClientRoutes: Sendable, Equatable {
    public struct Route: Codable, Sendable, Equatable {
        struct Action: Codable, Sendable, Equatable {
            var needs: [String]?
        }

        var id: String
        var presentation: String?
        var offlineIndex: String?
        var needs: [String]?
        var actions: [String: Action]?
    }

    private static let acts = ["reveal": "use Finder", "edit": "edit this page", "newPage": "add a page", "openFile": "open this file"]

    private var byID: [String: Route]

    public init(_ routes: [Route] = []) {
        byID = Dictionary(routes.map { ($0.id, $0) }) { $1 }
    }

    public static func load(_ computer: String, from storage: any ClientStorage) async -> ClientRoutes {
        ClientRoutes((try? await storage.local(place(computer))?.decode([Route].self)) ?? [])
    }

    public static func ask(_ line: ClientLine, storage: any ClientStorage) async throws -> ClientRoutes {
        let routes: [Route] = try await line.call("ui.screens", JSONValue.object([:]))
        try await storage.write(local: JSONValue.encoding(routes), of: place(line.signedIn.computer.id))
        return ClientRoutes(routes)
    }

    private static func place(_ computer: String) -> ScreenRef {
        ScreenRef(workspace: WorkspaceRef(computer: computer, workspace: ""), route: "ui.screens")
    }

    public func isSheet(_ route: String) -> Bool { byID[route]?.presentation == "sheet" }

    public var offlineIndexes: [String] {
        Set(byID.values.compactMap(\.offlineIndex)).sorted()
    }

    public func needs(_ action: String, of route: String) -> [String] {
        (byID[route]?.needs ?? []) + (byID[route]?.actions?[action]?.needs ?? [])
    }

    public func elsewhere(_ action: String, of route: String, open place: String, on status: LinkStatus) -> String? {
        status.elsewhere(needs: needs(action, of: route), open: place, to: Self.acts[action] ?? "do this")
    }

    public struct Marked: Sendable {
        public var tree: SDUINode
        public var line: String?
        public var isOffline = false
    }

    /// Greys out what this device cannot do now. Without a link that is an action that its plugin marks `refuse`; one with no mark is refused when it destroys.
    public func marked(_ tree: SDUINode, of route: String, open place: String, on status: LinkStatus) -> Marked {
        var marked = Marked(tree: tree)
        guard !status.local else { return marked }
        var offline: [String] = []
        func block(_ action: String?, _ label: String, refused: Bool) -> (line: String, isOffline: Bool)? {
            if let line = action.flatMap({ elsewhere($0, of: route, open: place, on: status) }) { return (line, false) }
            return refused ? status.blockedSince(label.lowercased()).map { ($0, true) } : nil
        }
        func entries(_ value: JSONValue?) -> JSONValue? {
            value?.arrayValue.map { menu in
                .array(menu.map { entry in
                    guard case .object(var fields) = entry,
                          let line = block(fields["action"]?.stringValue, fields["label"]?.stringValue ?? "", refused: fields["confirm"] != nil)?.line else { return entry }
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
        /// A button that asks first is as destructive as the button of its form.
        func destroys(_ node: SDUINode) -> Bool {
            node.type == "button" && node.string("variant") == "danger" || node.children.contains(where: destroys)
        }
        /// The button of a form has no action of its own: it sends the form.
        func refuses(_ node: SDUINode, in form: String?) -> Bool {
            let rule = node.string("offline") ?? node.children.first { $0.type == "form" }?.string("offline") ?? (node.string("action") == nil ? form : nil)
            return rule.map { $0 == "refuse" } ?? destroys(node)
        }
        func mark(_ node: SDUINode, in form: String? = nil) -> SDUINode {
            let form = node.type == "form" ? node.string("offline") : form
            var node = node
            if node.type == "button" {
                let label = node.string("label") ?? ""
                guard let found = block(node.string("action"), label, refused: refuses(node, in: form)) else {
                    node.children = node.children.map { mark($0, in: form) }
                    return node
                }
                if node.bool("overflow") != true {
                    if found.isOffline { offline.append(found.line) } else if marked.line == nil { marked.line = found.line }
                }
                node.props["disabled"] = .bool(true)
                node.props["menu"] = .object(["label": .string(label), "detail": .string(found.line)])
                return node
            }
            node.children = node.children.map { mark($0, in: form) }
            for key in ["menu", "rowMenu"] {
                if let menu = entries(node.props[key]) { node.props[key] = menu }
            }
            if let items = rows(node.props["items"]) { node.props["items"] = items }
            return node
        }
        marked.tree = mark(tree)
        if marked.line == nil, offline.count == 1 { (marked.line, marked.isOffline) = (offline[0], true) }
        return marked
    }
}
