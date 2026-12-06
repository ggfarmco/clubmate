import Foundation

public enum ShellScreen: String, Codable, Sendable {
    case main
    case scratch
}

public enum ShellPane: String, Codable, Sendable, CaseIterable {
    case sidebar
    case main
    case split
    case scratchEditor
    case scratchColumn

    public init?(slot: String, screen: ShellScreen) {
        let base = slot.hasSuffix(".field") ? String(slot.dropLast(".field".count)) : slot
        if base.hasSuffix(".popup") { return nil }
        if base.hasSuffix(".sidebar") {
            self = .sidebar
        } else if base == SplitLayout.surfaceSlot {
            self = screen == .scratch ? .scratchColumn : .split
        } else if base == AgentsSection.splitSlot {
            self = .split
        } else if AgentsColumn(slot: base) == .aside || base.hasPrefix(AgentsSection.asideSlot + ".") || ChatColumn.section(ofSlot: base) != nil {
            self = screen == .scratch ? .scratchColumn : .split
        } else {
            self = screen == .scratch ? .scratchEditor : .main
        }
    }
}

public enum SplitContent: Codable, Hashable, Sendable {
    case session(String)
    case aside(parent: String)
    case tour(parent: String)
    case askPage(parent: String)
    case terminal(String)
    case nvim(root: String)
    case page(plugin: String)

    public var isBound: Bool {
        parent != nil
    }

    public var terminal: String? {
        if case .terminal(let id) = self { id } else { nil }
    }

    public var parent: String? {
        switch self {
        case .aside(let parent), .tour(let parent), .askPage(let parent): parent
        default: nil
        }
    }

    public var item: String {
        switch self {
        case .session(let id): ShellItem.session(id)
        case .aside(let parent): "aside:\(parent)"
        case .tour(let parent): "tour:\(parent)"
        case .askPage(let parent): "ask:\(parent)"
        case .terminal(let id): "terminal:\(id)"
        case .nvim(let root): "nvim:\(root)"
        case .page(let plugin): ShellItem.page(plugin)
        }
    }

    private enum CodingKeys: String, CodingKey {
        case kind
        case id
    }

    private var kind: String {
        switch self {
        case .session: "session"
        case .aside: "aside"
        case .tour: "tour"
        case .askPage: "askPage"
        case .terminal: "terminal"
        case .nvim: "nvim"
        case .page: "page"
        }
    }

    private var id: String {
        switch self {
        case .session(let id), .aside(let id), .tour(let id), .askPage(let id), .terminal(let id), .nvim(let id), .page(let id): id
        }
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        let id = try container.decode(String.self, forKey: .id)
        switch try container.decode(String.self, forKey: .kind) {
        case "session": self = .session(id)
        case "aside": self = .aside(parent: id)
        case "tour": self = .tour(parent: id)
        case "askPage": self = .askPage(parent: id)
        case "terminal": self = .terminal(id)
        case "nvim": self = .nvim(root: id)
        case "page": self = .page(plugin: id)
        case let kind: throw DecodingError.dataCorruptedError(forKey: .kind, in: container, debugDescription: "unknown split kind \(kind)")
        }
    }

    public func encode(to encoder: any Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(kind, forKey: .kind)
        try container.encode(id, forKey: .id)
    }
}

public enum ShellItem {
    public static func session(_ id: String) -> String { "session:\(id)" }
    public static func page(_ plugin: String) -> String { "page:\(plugin)" }
    public static func sidebar(_ plugin: String) -> String { "sidebar:\(plugin)" }
}

public enum ScratchColumn: String, Codable, Sendable {
    case chat
    case terminal
}

public struct ScratchState: Codable, Hashable, Sendable {
    public var column: ScratchColumn
    public var width: Double?
    public var chatHidden: Bool
    public var session: String?
    public var terminal: String?

    public var shownTerminal: String? {
        column == .terminal ? terminal : nil
    }

    public init(column: ScratchColumn = .chat, width: Double? = nil, chatHidden: Bool = false, session: String? = nil, terminal: String? = nil) {
        self.column = column
        self.width = width
        self.chatHidden = chatHidden
        self.session = session
        self.terminal = terminal
    }
}

public struct DockState: Codable, Hashable, Sendable {
    public var order: [String]
    public var more: Set<String>

    public init(order: [String] = [], more: Set<String> = []) {
        self.order = order
        self.more = more
    }

    public func resolved(_ plugins: [String]) -> DockState {
        let known = Set(plugins)
        let kept = order.filter(known.contains)
        return DockState(order: kept + plugins.filter { !kept.contains($0) }, more: more.intersection(known))
    }
}

public struct ShellState: Codable, Hashable, Sendable {
    public var screen: ShellScreen
    public var selected: String?
    public var keys: ShellPane
    public var split: SplitContent?
    public var splitWidth: Double?
    public var mainPlugin: String {
        didSet {
            guard split == .page(plugin: mainPlugin) || (mainPlugin == TerminalsSection.id && split?.terminal != nil) else { return }
            split = nil
            if keys == .split { keys = .main }
        }
    }
    public var pickedPlugin: String
    public var scratchRoot: String?

    public init(screen: ShellScreen = .main, selected: String? = nil, keys: ShellPane = .main, split: SplitContent? = nil, splitWidth: Double? = nil, mainPlugin: String = "", pickedPlugin: String = "", scratchRoot: String? = nil) {
        self.screen = screen
        self.selected = selected
        self.keys = keys
        self.split = split
        self.splitWidth = splitWidth
        self.mainPlugin = mainPlugin
        self.pickedPlugin = pickedPlugin
        self.scratchRoot = scratchRoot
    }

    public var mainSession: String? {
        mainPlugin == AgentsSection.id ? selected : nil
    }

    public var mainItem: String? {
        if let mainSession { return ShellItem.session(mainSession) }
        return mainPlugin.isEmpty || mainPlugin == AgentsSection.id ? nil : ShellItem.page(mainPlugin)
    }

    public var visibleSplit: SplitContent? {
        guard let split else { return nil }
        guard let parent = split.parent else { return split }
        return mainSession == parent ? split : nil
    }

    public func panes(columnShown: Bool) -> [ShellPane] {
        guard screen == .main else { return columnShown ? [.scratchEditor, .scratchColumn] : [.scratchEditor] }
        return visibleSplit == nil ? [.main] : [.main, .split]
    }

    public func front(narrow: Bool) -> ShellPane {
        guard screen == .main else { return keys == .scratchColumn ? .scratchColumn : .scratchEditor }
        return narrow && keys == .split && visibleSplit != nil ? .split : .main
    }
}

public enum ShellNote: Equatable, Sendable {
    case now(SplitContent)
    case noWorktree
    case worktreeRemoved

    public static let noWorktreeText = "No worktree for this page"
    public static let worktreeRemovedText = "Worktree removed · back to the main screen"

    public func text(title: (SplitContent) -> String) -> String {
        switch self {
        case .now(let content): "Now: \(title(content))"
        case .noWorktree: Self.noWorktreeText
        case .worktreeRemoved: Self.worktreeRemovedText
        }
    }
}

public struct ShellChange: Equatable, Sendable {
    public var state: ShellState
    public var note: ShellNote?
    public var select: String?

    public init(state: ShellState, note: ShellNote? = nil, select: String? = nil) {
        self.state = state
        self.note = note
        self.select = select
    }
}

public enum ShellNew: Equatable, Sendable {
    case session
    case plugin(String)
}
