import Foundation

import ClubmateProtocol

public enum CompanionTab: String, Codable, Sendable, CaseIterable {
    case agents
    case factory
    case backlog
    case wiki
    case more

    public init(from decoder: any Decoder) throws {
        self = Self(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .agents
    }

    /// factory.home includes one touch list for local boards and one per server.
    public static func boardCount(_ node: SDUINode) -> Int? {
        if node.type == "list", let id = node.id, id == "boards/touch" || (id.hasPrefix("server/") && id.hasSuffix("/touch")) {
            return node.items().count { !$0.section }
        }
        let counts = node.children.compactMap(boardCount)
        return counts.isEmpty ? nil : counts.reduce(0, +)
    }

    public static func shown(sections: [SectionInfo], boards: Int?, known: [CompanionTab]?) -> [CompanionTab] {
        let ids = Set(sections.map(\.id))
        return allCases.filter { tab in
            switch tab {
            case .wiki: ids.contains(WikiPluginInfo.id)
            case .backlog: ids.contains(BacklogPluginInfo.id)
            case .factory: ids.contains(FactoryPluginInfo.id) && (boards.map { $0 > 0 } ?? (known?.contains(.factory) == true))
            default: true
            }
        }
    }

    public var title: String {
        switch self {
        case .agents: "Agents"
        case .factory: "Factory"
        case .backlog: "Backlog"
        case .wiki: "Wiki"
        case .more: "More"
        }
    }
}

public enum Destination: Hashable, Codable, Sendable {
    case session(String)
    case run(String)
    case task(Int)
    case screen(route: String, params: [String: String])
    case inbox
    case section(id: String, item: String?)
    case macDetails(computer: String)
    case askDoc(session: String, request: String)
    case decide

    public var tab: CompanionTab? {
        switch self {
        case .session, .run, .askDoc, .decide: .agents
        case .task: .backlog
        case .screen(ScreenRoute.run, let params) where params["run"] != nil: .agents
        case .screen(let route, _): ScreenRoute.tab(route)
        case .section(FactoryPluginInfo.id, _): .factory
        case .section, .macDetails: .more
        case .inbox: nil
        }
    }

    public func lives(in tab: CompanionTab?) -> Bool {
        self.tab == tab || self.tab == .factory && tab == .more
    }

    public static func of(entry id: String, target: NotifyOpen? = nil) -> Destination {
        if let target { return PhoneSections.page(target.section, target.page) }
        if CardEntry.matches(id) { return .section(id: FactoryPluginInfo.id, item: CardEntry.page(of: id)) }
        if GateEntry.matches(id) { return .section(id: GateEntry.section, item: id) }
        if QuestionEntry.matches(id) { return .screen(route: QuestionEntry.route, params: [QuestionEntry.param: id]) }
        if SettingsEntry.matches(id) { return .inbox }
        return GraphRun.isRun(id) ? .run(id) : .session(id)
    }

    private static let taskActivity = "backlog:task/"
    private static let cardActivity = "factory:page/" + CardEntry.page

    public static func leaves(_ activity: String?, slot: String) -> String? {
        guard let activity, let section = PagePush.section(ofSlot: slot), !activity.hasPrefix(section + ":") else { return nil }
        return WikiCommand.page(of: activity) != nil || activity.hasPrefix(taskActivity) || activity.hasPrefix(cardActivity) ? activity : nil
    }

    public static func numbered(_ target: String) -> Destination? {
        if let task = MarkdownTaskLink.id(target) ?? Int(target.trimmingPrefix(taskActivity)) { return .task(task) }
        let card = target.hasPrefix(cardActivity) ? String(target.dropFirst(cardActivity.count)) : MarkdownCardLink.id(target)
        return card.map { .section(id: FactoryPluginInfo.id, item: CardEntry.page(of: $0)) }
    }

    public func sectionLine(workspace: String) -> String? {
        switch self {
        case .screen(ScreenRoute.doc, let params): "File · " + ((params["path"] ?? "") as NSString).lastPathComponent
        case .screen(ScreenRoute.card, _): nil
        case .session, .run, .task, .askDoc, .screen: tab.map { $0.title + " · " + workspace }
        default: nil
        }
    }
}

public enum ScreenRoute {
    public static let wikiList = "wiki.list"
    public static let wikiPage = "wiki.page"
    public static let doc = "docs.doc"
    /// The one document of a question to a person.
    public static let askedDoc = "docs.asked"
    public static let process = "processes.process"
    /// The page People of a workspace. No section of the rail has it, so the clients name it.
    public static let people = "remote.people"
    /// Which agent does each kind of work. The menu of a session opens it.
    public static let agentRoles = "agents.roles"

    public static let backlogList = "backlog.list"
    public static let backlogTask = "backlog.task"
    public static let backlogNew = "backlog.new"
    public static let backlogAsk = "backlog.ask"

    private static let pages: [String: (list: String, page: String, param: String)] = [
        WikiPluginInfo.id: (wikiList, wikiPage, "page"),
        BacklogPluginInfo.id: (backlogList, backlogTask, "id"),
        "cron": ("cron.list", "cron.job", "id"),
        "triggers": ("triggers.list", "triggers.trigger", "id"),
        "processes": ("processes.list", "processes.list", "session"),
        graphsSection: (graphs, run, "graph"),
    ]

    public static func section(_ route: String) -> String {
        String(route.prefix { $0 != "." })
    }

    public static func isList(_ route: String) -> Bool {
        list(of: section(route)) == route || columns[route] != nil
    }

    /// The lists of More that the iPad keeps in its left column, each with the parameter that names the row of a page.
    private static let columns: [String: String] = Dictionary(uniqueKeysWithValues: ["cron", "triggers", "processes", graphsSection].compactMap { pages[$0] }.map { ($0.list, $0.param) })
        .merging([audit: "record", factoryHome: "board", gates: "gate"]) { $1 }

    static func columnParam(_ route: String) -> String? { columns[route] }

    public static func list(of section: String) -> String? {
        CompanionTab.allCases.compactMap(\.route).first { self.section($0) == section } ?? pages[section]?.list
    }

    static func tab(_ route: String) -> CompanionTab? {
        switch section(route) {
        case AgentsPluginInfo.id: [graphs, run, gates, gate].contains(route) ? .more : .agents
        case FactoryPluginInfo.id: .factory
        case WikiPluginInfo.id: .wiki
        case BacklogPluginInfo.id: .backlog
        case DocsPluginInfo.id: nil
        default: .more
        }
    }

    /// The row of More that this page belongs to.
    public static func row(_ route: String) -> String {
        [graphs, run].contains(route) ? graphsSection : section(route)
    }

    static func page(_ section: String, _ item: String?) -> Destination? {
        pages[section].map { place in
            item.map { Destination(route: place.page, params: [place.param: $0]) } ?? .screen(route: place.list, params: [:])
        }
    }
}

extension Destination {
    public static func wiki(_ page: String) -> Destination {
        .screen(route: ScreenRoute.wikiPage, params: ["page": page])
    }

    public static func doc(path: String, anchor: String?) -> Destination {
        .screen(route: ScreenRoute.doc, params: ["path": path].merging(anchor.map { ["anchor": $0] } ?? [:]) { $1 })
    }

    public init(_ ref: ScreenRef) {
        self.init(route: ref.route, params: ref.params)
    }

    public var moved: Destination {
        guard case .section(let id, let item) = self else { return self }
        return ScreenRoute.page(id, item) ?? self
    }

    /// A list of More that stands in the left column of the iPad. The same route with a row is the page of that row.
    public var isColumnList: Bool {
        let place = place
        return ScreenRoute.columnParam(place.route).map { place.params[$0] == nil } ?? false
    }

    /// The page is a list, not a page of one of its rows.
    public var isList: Bool {
        ScreenRoute.isList(place.route) && (ScreenRoute.columnParam(place.route) == nil || isColumnList)
    }

    /// The row of the tab's list that this page belongs to.
    public var row: String? {
        if case .task(let id) = self { return String(id) }
        return wikiPage
    }

    public static func activity(task: Int) -> String { taskActivity + String(task) }

    public var wikiPage: String? {
        guard case .screen(ScreenRoute.wikiPage, let params) = self else { return nil }
        return params["page"]
    }

    public var reads: Bool {
        guard case .screen(let route, _) = self else { return false }
        return [ScreenRoute.wikiPage, ScreenRoute.doc, ScreenRoute.askedDoc].contains(route)
    }
}

public struct Origin: Hashable, Codable, Sendable {
    public enum Kind: String, Codable, Sendable {
        case page
        case inbox
        case notification
    }

    public let tab: CompanionTab?
    public let title: String
    public let kind: Kind

    public init(tab: CompanionTab?, title: String, kind: Kind = .page) {
        self.tab = tab
        self.title = title
        self.kind = kind
    }
}

public struct StackEntry: Hashable, Codable, Sendable {
    public let destination: Destination
    public let origin: Origin?
    public let workspace: WorkspaceKey?

    public init(_ destination: Destination, origin: Origin? = nil, workspace: WorkspaceKey? = nil) {
        self.destination = destination
        self.origin = origin
        self.workspace = workspace
    }

    private enum CodingKeys: String, CodingKey {
        case place
        /// What a build before the routes kept.
        case destination
        case origin
        case workspace
    }

    private enum OldDestination: Decodable {
        case wikiPage(id: String, path: String, title: String)
        case doc(path: String, anchor: String?)

        var moved: Destination {
            switch self {
            case .wikiPage(let id, _, _): .wiki(id)
            case .doc(let path, let anchor): .doc(path: path, anchor: anchor)
            }
        }
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        if let place = try container.decodeIfPresent(ScreenPlace.self, forKey: .place) {
            destination = Destination(place)
        } else {
            do {
                destination = try container.decode(Destination.self, forKey: .destination).moved
            } catch {
                guard let old = try? container.decode(OldDestination.self, forKey: .destination) else { throw error }
                destination = old.moved
            }
        }
        origin = try container.decodeIfPresent(Origin.self, forKey: .origin)
        workspace = try container.decodeIfPresent(WorkspaceKey.self, forKey: .workspace)
    }

    public func encode(to encoder: any Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(destination.place, forKey: .place)
        try container.encodeIfPresent(origin, forKey: .origin)
        try container.encodeIfPresent(workspace, forKey: .workspace)
    }
}

/// The path of a tab on the iPad: the pages of the left column, one over the other, and the pages at the right.
public struct ColumnPath: Equatable, Sendable {
    /// Where each page of the left column ends: that page is the last entry before the index.
    public let ends: [Int]
    private let path: [StackEntry]

    /// The Inbox is a page of the column only beside its page; a list of More also when the column is hidden.
    public init(_ path: [StackEntry], tab: CompanionTab, inbox: Bool) {
        self.path = path
        var ends: [Int] = []
        if tab == .more, path.first?.destination.isColumnList == true { ends.append(1) }
        if inbox, let index = path.firstIndex(where: { $0.destination == .inbox }) { ends.append(index + 1) }
        self.ends = ends
    }

    public var decks: [StackEntry] { ends.map { path[$0 - 1] } }
    public var end: Int { ends.last ?? 0 }
    public var detail: [StackEntry] { Array(path.dropFirst(end)) }

    /// What is left when the pages of the column from this one on close.
    public func closing(_ deck: Int) -> [StackEntry] {
        ends.indices.contains(deck) ? Array(path.prefix(ends[deck] - 1)) : path
    }

    /// The row of the list of More that the first page at the right belongs to.
    public var row: String? {
        guard ends.first == 1, let list = path.first?.destination, list.isColumnList, path.count > 1 else { return nil }
        return ScreenRoute.columnParam(list.place.route).flatMap { path[1].destination.place.params[$0] }
    }
}

public struct ScreenPlace: Hashable, Codable, Sendable {
    public let route: String
    public let params: [String: String]

    public init(route: String, params: [String: String]) {
        self.route = route
        self.params = params
    }
}

public enum BackControl: Hashable, Sendable {
    case chevron
    case chip(String)

    public static let maxLabel = 12

    public init(_ entry: StackEntry) {
        guard let origin = entry.origin, origin.kind != .page || !entry.destination.lives(in: origin.tab) else {
            self = .chevron
            return
        }
        let title = Self.short(origin.title)
        self = .chip(title.count > Self.maxLabel ? String(title.prefix(Self.maxLabel - 1)) + "…" : title)
    }

    /// A cut title does not name a card or a task; its number does.
    public static func short(_ title: String) -> String {
        let number = title.prefix { $0 != " " }
        return title.count <= maxLabel || !number.hasPrefix("#") || number.count > maxLabel ? title : String(number)
    }
}

public struct WorkspaceKey: Hashable, Codable, Sendable {
    public let computer: String
    public let workspace: String

    public init(computer: String, workspace: String) {
        self.computer = computer
        self.workspace = workspace
    }
}

public struct StackKey: Hashable, Codable, Sendable {
    public let computer: String
    public let workspace: String
    public let tab: CompanionTab

    public init(computer: String, workspace: String, tab: CompanionTab) {
        self.computer = computer
        self.workspace = workspace
        self.tab = tab
    }

    public init(_ workspace: WorkspaceKey, tab: CompanionTab) {
        self.init(computer: workspace.computer, workspace: workspace.workspace, tab: tab)
    }

    public var workspaceKey: WorkspaceKey {
        WorkspaceKey(computer: computer, workspace: workspace)
    }
}

public struct TabStacks: Equatable, Sendable {
    public static let version = 1
    public static let defaultsKey = "tabStacks"

    public private(set) var workspace: WorkspaceKey?
    private var tabs: [WorkspaceKey: CompanionTab] = [:]
    private var stacks: [StackKey: [StackEntry]] = [:]
    private var columns: [CompanionTab: ColumnStep] = [:]
    private var turned: [StackKey: [StackEntry: ScreenPlace]] = [:]

    public init() {}

    public var tab: CompanionTab {
        get { workspace.flatMap { tabs[$0] } ?? .agents }
        set {
            guard let workspace else { return }
            tabs[workspace] = newValue
        }
    }

    public var current: StackKey? {
        workspace.map { StackKey($0, tab: tab) }
    }

    public var path: [StackEntry] {
        current.map(path(for:)) ?? []
    }

    public mutating func select(computer: String, workspace: String) {
        self.workspace = WorkspaceKey(computer: computer, workspace: workspace)
    }

    public func path(for key: StackKey) -> [StackEntry] {
        stacks[key] ?? []
    }

    public mutating func setPath(_ entries: [StackEntry], for key: StackKey) {
        stacks[key] = entries.isEmpty ? nil : entries
        guard let old = turned[key] else { return }
        let left = old.filter { entries.contains($0.key) }
        turned[key] = left.isEmpty ? nil : left
    }

    public func turned(_ entry: StackEntry, in key: StackKey) -> ScreenPlace? {
        turned[key]?[entry]
    }

    public mutating func turn(_ entry: StackEntry, to place: ScreenPlace, in key: StackKey) {
        guard path(for: key).contains(entry) else { return }
        turned[key, default: [:]][entry] = place
    }

    public mutating func push(_ destination: Destination, from origin: Origin? = nil, in workspace: WorkspaceKey? = nil) {
        guard let current else { return }
        setPath(path(for: current) + [StackEntry(destination, origin: origin, workspace: own(workspace))], for: current)
    }

    public mutating func pop() {
        guard let current else { return }
        setPath(path(for: current).dropLast(), for: current)
    }

    public mutating func popToRoot() {
        guard let current else { return }
        setPath([], for: current)
    }

    public mutating func replaceTop(_ destination: Destination, in workspace: WorkspaceKey? = nil) {
        guard let current, let top = path(for: current).last else { return }
        setPath(path(for: current).dropLast() + [StackEntry(destination, origin: top.origin, workspace: own(workspace))], for: current)
    }

    private func own(_ workspace: WorkspaceKey?) -> WorkspaceKey? {
        workspace == self.workspace ? nil : workspace
    }

    public func sectionLine(at index: Int, workspace name: String) -> String? {
        guard let current, path(for: current).indices.contains(index) else { return nil }
        let destination = path(for: current)[index].destination
        guard !destination.lives(in: current.tab) else { return nil }
        return destination.sectionLine(workspace: name)
    }

    public mutating func drop(where gone: (WorkspaceKey, Destination) -> Bool) {
        for (key, entries) in stacks {
            setPath(Array(entries.prefix { !gone($0.workspace ?? key.workspaceKey, $0.destination) }), for: key)
        }
    }

    public func column(for tab: CompanionTab) -> ColumnStep {
        columns[tab] ?? .listDetail
    }

    public mutating func toggleColumns(for tab: CompanionTab) {
        columns[tab] = column(for: tab).toggled
    }

    public func save(to defaults: UserDefaults, key: String = defaultsKey) {
        guard let data = try? JSONEncoder().encode(Saved(self)) else { return }
        defaults.set(data, forKey: key)
    }

    public static func restore(from defaults: UserDefaults, key: String = defaultsKey, gone: (WorkspaceKey, Destination) -> Bool = { _, _ in false }) -> TabStacks {
        guard let data = defaults.data(forKey: key), let saved = try? JSONDecoder().decode(Saved.self, from: data) else { return TabStacks() }
        var stacks = saved.restored
        stacks.drop(where: gone)
        return stacks
    }
}

extension TabStacks {
    private struct Saved: Codable {
        struct Tab: Codable {
            let workspace: WorkspaceKey
            let tab: CompanionTab
        }

        struct Stack: Codable {
            enum CodingKeys: String, CodingKey {
                case key
                case entries
                case turned
            }

            enum KeyKeys: String, CodingKey {
                case tab
            }

            let key: StackKey
            let entries: [Lossy<StackEntry>]
            let turned: [Lossy<Turned>]
            var known = true

            init(key: StackKey, entries: [Lossy<StackEntry>], turned: [Lossy<Turned>]) {
                self.key = key
                self.entries = entries
                self.turned = turned
            }

            init(from decoder: any Decoder) throws {
                let container = try decoder.container(keyedBy: CodingKeys.self)
                key = try container.decode(StackKey.self, forKey: .key)
                entries = try container.decode([Lossy<StackEntry>].self, forKey: .entries)
                turned = try container.decodeIfPresent([Lossy<Turned>].self, forKey: .turned) ?? []
                let raw = try container.nestedContainer(keyedBy: KeyKeys.self, forKey: .key).decode(String.self, forKey: .tab)
                known = CompanionTab(rawValue: raw) != nil
            }

            func encode(to encoder: any Encoder) throws {
                var container = encoder.container(keyedBy: CodingKeys.self)
                try container.encode(key, forKey: .key)
                try container.encode(entries, forKey: .entries)
                if !turned.isEmpty { try container.encode(turned, forKey: .turned) }
            }
        }

        struct Turned: Codable {
            let entry: StackEntry
            let place: ScreenPlace
        }

        struct Column: Codable {
            let tab: CompanionTab
            let step: ColumnStep
        }

        let version: Int
        let workspace: WorkspaceKey?
        let tabs: [Tab]
        let stacks: [Stack]
        let columns: [Column]

        init(_ stacks: TabStacks) {
            version = TabStacks.version
            workspace = stacks.workspace
            tabs = stacks.tabs.map { Tab(workspace: $0.key, tab: $0.value) }
            self.stacks = stacks.stacks.map { key, entries in
                Stack(key: key, entries: entries.map { Lossy(value: $0) }, turned: (stacks.turned[key] ?? [:]).map { Lossy(value: Turned(entry: $0.key, place: $0.value)) })
            }
            columns = stacks.columns.map { Column(tab: $0.key, step: $0.value) }
        }

        init(from decoder: any Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            version = try container.decode(Int.self, forKey: .version)
            guard version == TabStacks.version else {
                workspace = nil
                tabs = []
                stacks = []
                columns = []
                return
            }
            workspace = try container.decodeIfPresent(WorkspaceKey.self, forKey: .workspace)
            tabs = try container.decode([Tab].self, forKey: .tabs)
            stacks = try container.decode([Stack].self, forKey: .stacks)
            columns = try container.decode([Column].self, forKey: .columns)
        }

        var restored: TabStacks {
            var result = TabStacks()
            result.workspace = workspace
            result.tabs = Dictionary(tabs.map { ($0.workspace, $0.tab) }, uniquingKeysWith: { first, _ in first })
            for stack in stacks.filter(\.known) + stacks.filter({ !$0.known }) where result.stacks[stack.key] == nil {
                result.setPath(stack.entries.compactMap(\.value), for: stack.key)
                for turned in stack.turned.compactMap(\.value) { result.turn(turned.entry, to: turned.place, in: stack.key) }
            }
            result.columns = Dictionary(columns.map { ($0.tab, $0.step) }, uniquingKeysWith: { first, _ in first })
            return result
        }
    }

    private struct Lossy<Value: Codable>: Codable {
        let value: Value?

        init(value: Value) {
            self.value = value
        }

        init(from decoder: any Decoder) throws {
            value = try? Value(from: decoder)
        }

        func encode(to encoder: any Encoder) throws {
            try value.encode(to: encoder)
        }
    }
}
