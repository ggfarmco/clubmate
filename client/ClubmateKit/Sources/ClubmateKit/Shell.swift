import Foundation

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

public enum ShellNote {
    public static let noWorktreeText = "No worktree for this page"
}

public enum ShellNew: Equatable, Sendable {
    case session
    case plugin(String)
}
