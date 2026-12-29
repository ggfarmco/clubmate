import Foundation

public enum ShellItem {
    public static func session(_ id: String) -> String { "session:\(id)" }
    public static func page(_ plugin: String) -> String { "page:\(plugin)" }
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

public enum ShellNew: Equatable, Sendable {
    case session
    case plugin(String)
}
