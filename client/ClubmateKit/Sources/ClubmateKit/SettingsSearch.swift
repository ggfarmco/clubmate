import Foundation

import ClubmateProtocol

public struct SettingsSearchEntry: Equatable, Sendable, Identifiable {
    public let page: SettingsPage
    public let group: String?
    public let anchor: String
    public let title: String
    public let caption: String
    public let keywords: [String]
    public let options: [String]
    public let value: String
    public let safe: Bool

    public var id: String { anchor }

    public init(page: SettingsPage, group: String? = nil, anchor: String, title: String, caption: String = "", keywords: [String] = [], options: [String] = [], value: String = "", safe: Bool = true) {
        self.page = page
        self.group = group
        self.anchor = anchor
        self.title = title
        self.caption = caption
        self.keywords = keywords
        self.options = options
        self.value = value
        self.safe = safe
    }
}

public struct SettingsHit: Equatable, Sendable, Identifiable {
    public let entry: SettingsSearchEntry
    public let option: String?

    public var id: String { entry.id }
}

public struct SettingsHitGroup: Equatable, Sendable, Identifiable {
    public let page: SettingsPage
    public let group: String?
    public let formerly: String?
    public let hits: [SettingsHit]
    public let more: Int

    public var id: String { "\(page.rawValue)/\(group ?? "")" }

    public var title: String {
        if let group { return "\(page.title) › \(group)" }
        return formerly.map { "\(page.title) · formerly \($0)" } ?? page.title
    }
}

public enum SettingsSearch {
    public static let shortcutLimit = 6

    public static func entries(tree: SDUINode, plugin: String, page: SettingsPage, group: String? = nil) -> [SettingsSearchEntry] {
        let slot = SettingsPage.slot(plugin: plugin)
        return SettingsTree.sections(tree).flatMap { section in
            section.rows.compactMap { row in
                guard let anchor = row.anchor else { return nil }
                let control = row.controls.first
                let title = row.title.isEmpty ? control?.string("label") ?? "" : row.title
                return SettingsSearchEntry(
                    page: page,
                    group: group ?? (section.kind == .group ? section.title : nil),
                    anchor: "\(slot)/\(anchor)",
                    title: title,
                    caption: row.caption.map(\.text).joined(separator: " "),
                    keywords: row.keywords.isEmpty ? [] : [row.keywords],
                    options: row.controls.filter { $0.type == "select" }.flatMap { $0.options().map(\.label) },
                    value: value(row),
                    safe: row.safe
                )
            }
        }
    }

    public static let secrets = SettingsSearchEntry(page: .secrets, anchor: SettingsPage.secrets.pageAnchor, title: SettingsPage.secrets.title, caption: "Agents use a token or a key by its name and never see the value.", keywords: ["api token", "password", "ssh key", "keychain", ".env", "audit"])

    public static func entries(native state: NativeSettingsState) -> [SettingsSearchEntry] {
        NativeSetting.allCases.filter(state.shows).map { setting in
            SettingsSearchEntry(page: setting.page, group: setting.group, anchor: setting.anchor, title: setting.title, caption: state.caption(setting), keywords: setting.keywords, value: state.values[setting] ?? "", safe: setting.safe)
        }
    }

    public static func entries(plugins: [PluginStatus]) -> [SettingsSearchEntry] {
        plugins.map { plugin in
            let topic = SettingsPage.topic(plugin: plugin.id)
            return SettingsSearchEntry(page: .plugins, anchor: SettingsPage.pluginAnchor(plugin.id), title: plugin.name, caption: topic.map { "The plugin behind \($0.title)." } ?? "", keywords: [plugin.id], value: plugin.isEnabled ? "On" : "Off", safe: false)
        }
    }

    public static func entries(shortcuts sections: [ShortcutSection], keys: (ShortcutEntry) -> [String]) -> [SettingsSearchEntry] {
        sections.flatMap(\.entries).map { entry in
            SettingsSearchEntry(page: .shortcuts, anchor: SettingsPage.shortcutAnchor(entry.id), title: entry.action, value: keys(entry).map(ShortcutCatalog.label).joined(separator: " "), safe: entry.editable)
        }
    }

    public static func words(_ query: String) -> [String] {
        query.lowercased().split(whereSeparator: \.isWhitespace).map(String.init)
    }

    public static func results(_ query: String, in entries: [SettingsSearchEntry]) -> [SettingsHitGroup] {
        let words = words(query)
        guard !words.isEmpty else { return [] }
        let whole = words.joined(separator: " ")
        let ranked = entries.enumerated().compactMap { index, entry -> (hit: SettingsHit, formerly: Bool, order: [Int])? in
            var ranks: [Int] = []
            var option: String?
            var formerly = false
            for word in words {
                guard let match = match(word, entry) else { return nil }
                ranks.append(match.rank)
                option = option ?? match.option
                formerly = formerly || match.formerly
            }
            if isPlugin(entry), entry.title.lowercased().hasPrefix(whole) { ranks = [namedPlugin] }
            return (SettingsHit(entry: entry, option: option), formerly, [tier(entry, ranks), ranks.max() ?? 0, ranks.reduce(0, +), index])
        }.sorted { $0.order.lexicographicallyPrecedes($1.order) }
        var groups: [(page: SettingsPage, group: String?, formerly: Bool, hits: [SettingsHit])] = []
        for item in ranked {
            let entry = item.hit.entry
            if let index = groups.firstIndex(where: { $0.page == entry.page && $0.group == entry.group }) {
                groups[index].hits.append(item.hit)
                groups[index].formerly = groups[index].formerly || item.formerly
            } else {
                groups.append((entry.page, entry.group, item.formerly, [item.hit]))
            }
        }
        return groups.map { group in
            let limit = group.page == .shortcuts ? shortcutLimit : group.hits.count
            return SettingsHitGroup(page: group.page, group: group.group, formerly: group.formerly ? group.page.formerly : nil, hits: Array(group.hits.prefix(limit)), more: max(0, group.hits.count - limit))
        }
    }

    private static let namedPlugin = 5

    private static func isPlugin(_ entry: SettingsSearchEntry) -> Bool {
        entry.page == .plugins && entry.group == nil
    }

    private static func tier(_ entry: SettingsSearchEntry, _ ranks: [Int]) -> Int {
        if entry.page == .shortcuts { return 1 }
        return isPlugin(entry) && ranks != [namedPlugin] ? 2 : 0
    }

    private static func match(_ word: String, _ entry: SettingsSearchEntry) -> (rank: Int, option: String?, formerly: Bool)? {
        let title = place(word, in: entry.title)
        if let title, title < 2 || entry.page == .shortcuts { return (title, nil, false) }
        if entry.page == .shortcuts { return nil }
        if entry.keywords.contains(where: { place(word, in: $0) != nil }) { return (3, nil, matches(word, entry.page.formerly)) }
        if matches(word, entry.page.formerly) { return (4, nil, true) }
        if entry.page != .plugins, matches(word, entry.page.title) || matches(word, entry.group) { return (4, nil, false) }
        if title != nil { return (5, nil, false) }
        if matches(word, entry.caption) || !["On", "Off"].contains(entry.value) && matches(word, entry.value) { return (6, nil, false) }
        return entry.options.first { matches(word, $0) }.map { (7, $0, false) }
    }

    private static func matches(_ word: String, _ text: String?) -> Bool {
        text.flatMap { place(word, in: $0) } != nil
    }

    private static func place(_ word: String, in text: String) -> Int? {
        let text = text.lowercased()
        guard let range = text.range(of: word) else { return nil }
        if range.lowerBound == text.startIndex { return 0 }
        let starts = text.ranges(of: word).contains { !text[text.index(before: $0.lowerBound)].isLetter && !text[text.index(before: $0.lowerBound)].isNumber || $0.lowerBound == text.startIndex }
        return starts ? 1 : 2
    }

    private static func value(_ row: SettingsTreeRow) -> String {
        guard let control = row.controls.first else { return "" }
        switch control.type {
        case "toggle": return control.bool("value") == true ? "On" : "Off"
        case "select": return control.options().first { $0.value == control.string("value") }?.label ?? ""
        default: return ""
        }
    }
}
