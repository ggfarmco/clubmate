import Foundation

import ClubmateProtocol

public struct TerminalInstance: Codable, Equatable, Sendable, Identifiable {
    public let id: String
    public let title: String
    public let root: String
    public let session: String
    public let exited: Bool
    public let lastUsed: Int64
    public let byAgent: Bool?
    public let process: String?

    public init(id: String, title: String, root: String, session: String, exited: Bool = false, lastUsed: Int64 = 0, byAgent: Bool? = nil, process: String? = nil) {
        self.id = id
        self.title = title
        self.root = root
        self.session = session
        self.exited = exited
        self.lastUsed = lastUsed
        self.byAgent = byAgent
        self.process = process
    }
}

public enum TerminalInstances {
    private struct Event: Decodable {
        let instances: [TerminalInstance]
    }

    public static func list(_ value: JSONValue) -> [TerminalInstance]? {
        if let list = try? value.decode([TerminalInstance].self) { return list }
        return (try? value.decode(Event.self))?.instances
    }

    public static func of(_ root: String, in list: [TerminalInstance]) -> [TerminalInstance] {
        let clean = path(root)
        return list.filter { path($0.root) == clean }.sorted { $0.title.localizedStandardCompare($1.title) == .orderedAscending }
    }

    public static func target(root: String, shown: String?, in list: [TerminalInstance]) -> TerminalInstance? {
        let own = of(root, in: list)
        if let shown, let front = own.first(where: { $0.id == shown }) { return front }
        return own.max { (!$0.exited ? 1 : 0, $0.lastUsed) < (!$1.exited ? 1 : 0, $1.lastUsed) }
    }

    private static func path(_ root: String) -> String {
        URL(fileURLWithPath: root).standardized.path
    }
}
