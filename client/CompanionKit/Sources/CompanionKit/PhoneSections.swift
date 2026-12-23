import Foundation

public enum PhoneSections {
    public static let native: Set<String> = [AgentsPluginInfo.id, BacklogPluginInfo.id, DocsPluginInfo.id, WikiPluginInfo.id, "terminals", "editor-nvim", "editor-vscode", "lazygit"]

    public static let away = Destination.section(id: "agents.away", item: nil)

    public static func page(_ section: String, _ item: String?, in sections: [SectionInfo]) -> Destination {
        let named = section == AgentsPluginInfo.id && item == "away"
        let replaced = section == FactoryPluginInfo.id && item == "morning" && sections.contains { $0.id == "agents.away" }
        return named || replaced ? away : .section(id: section, item: item)
    }

    public static func more(_ sections: [SectionInfo], tabs: [CompanionTab] = []) -> [SectionInfo] {
        sections
            .filter { $0.id != FactoryPluginInfo.id || !tabs.contains(.factory) }
            .filter { $0.scope == "workspace" && $0.host == nil && ($0.rail || $0.phone == true) && $0.phone != false && !native.contains($0.id) }
            .sorted { $0.order < $1.order }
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
