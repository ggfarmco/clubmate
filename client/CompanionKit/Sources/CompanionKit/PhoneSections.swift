import Foundation

public enum PhoneSections {
    public static let native: Set<String> = [AgentsPluginInfo.id, BacklogPluginInfo.id, DocsPluginInfo.id, WikiPluginInfo.id, "terminals", "editor-nvim", "editor-vscode", "lazygit"]

    public static let away = Destination.section(id: "agents.away", item: nil)

    public static func page(_ section: String, _ item: String?) -> Destination {
        section == AgentsPluginInfo.id && item == "away" ? away : Destination.section(id: section, item: item).moved
    }

    /// A row of More.
    public struct Row: Identifiable, Equatable, Sendable {
        public let id, title, icon: String
        let order: Int
        /// The route that this person must have. Nil for a section of the rail, which the computer lists only for them.
        var route: String?
    }

    /// Pages that the Mac has in the settings of a workspace. They have no section of the rail.
    private static let settings = [
        Row(id: ScreenRoute.graphsSection, title: "Graphs", icon: "point.3.connected.trianglepath.dotted", order: 37, route: ScreenRoute.graphs),
        Row(id: GateEntry.section, title: "Land gates", icon: "checkmark.shield", order: 38, route: ScreenRoute.gates),
    ]

    public static func settings(_ id: String) -> Row? { settings.first { $0.id == id } }

    public static func more(_ sections: [SectionInfo], tabs: [CompanionTab] = [], has: (String) -> Bool = { _ in false }) -> [Row] {
        let rail = sections
            .filter { $0.id != FactoryPluginInfo.id || !tabs.contains(.factory) }
            .filter { $0.scope == "workspace" && $0.host == nil && ($0.rail || $0.phone == true) && $0.phone != false && !native.contains($0.id) && settings($0.id) == nil }
            .map { Row(id: $0.id, title: $0.title, icon: $0.icon, order: $0.order) }
        return (rail + settings.filter { $0.route.map(has) == true }).sorted { $0.order < $1.order }
    }

    public static func root(_ section: String, sidebar: SlotView?, main: SlotView?) -> String? {
        if let sidebar, !cleared(sidebar.tree) { return sidebar.slot }
        return main == nil ? nil : "\(section).main"
    }

    public static func title(of main: SDUINode?) -> String? {
        guard let main else { return nil }
        if main.type == "header" { return main.bool("large") == true ? main.string("title").flatMap { $0.isEmpty ? nil : $0 } : nil }
        guard main.type == "scroll" || main.type == "stack", let first = main.children.first else { return nil }
        return title(of: first)
    }

    public static func shows(_ main: SDUINode, page id: String, path: String) -> Bool {
        guard let shown = document(in: main)?.string("path") else { return true }
        if !path.isEmpty { return shown == path || shown.hasPrefix(path + "@") }
        let page = id.split(separator: "/", maxSplits: 1).last.map(String.init) ?? id
        return shown.hasSuffix("/" + page) || shown.contains("/" + page + "@")
    }

    public static func sidebar(of main: String) -> String? {
        main.hasSuffix(".main") ? String(main.dropLast(5)) + ".sidebar" : nil
    }

    public static func main(of sidebar: String) -> String? {
        sidebar.hasSuffix(".sidebar") ? String(sidebar.dropLast(8)) + ".main" : nil
    }

    public static func list(in node: SDUINode) -> SDUINode? {
        if node.type == "list" || node.type == "tree", node.id != nil { return node }
        return node.children.lazy.compactMap(list(in:)).first
    }

    public static func selected(in view: SlotView?) -> String? {
        view.flatMap { list(in: $0.tree) }.flatMap { $0.string("selected") }
    }

    public static func pageReady(_ page: String, sidebar: SlotView?) -> Bool {
        guard let sidebar else { return false }
        guard let list = list(in: sidebar.tree) else { return true }
        return list.string("selected") == page
    }

    static func document(in node: SDUINode) -> SDUINode? {
        if node.type == "document" { return node }
        return node.children.lazy.compactMap(document(in:)).first
    }

    private static func cleared(_ tree: SDUINode) -> Bool {
        tree.type == "empty" && (tree.string("text") ?? "").isEmpty && tree.children.isEmpty
    }
}
