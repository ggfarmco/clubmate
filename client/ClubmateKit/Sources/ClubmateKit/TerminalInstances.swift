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
    public let editor: Bool?
    public let nvim: Bool?
    public let workRoot: String?

    public init(id: String, title: String, root: String, session: String, exited: Bool = false, lastUsed: Int64 = 0, byAgent: Bool? = nil, process: String? = nil, editor: Bool? = nil, nvim: Bool? = nil, workRoot: String? = nil) {
        self.id = id
        self.title = title
        self.root = root
        self.session = session
        self.exited = exited
        self.lastUsed = lastUsed
        self.byAgent = byAgent
        self.process = process
        self.editor = editor
        self.nvim = nvim
        self.workRoot = workRoot
    }

    public var isEditor: Bool { editor == true }

    public var runsNvim: Bool { nvim == true && !exited }

    public var works: String {
        workRoot.flatMap { $0.isEmpty ? nil : $0 } ?? root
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

    public static func target(root: String, editor: Bool, shown: String? = nil, in list: [TerminalInstance]) -> TerminalInstance? {
        let clean = path(root)
        let own = list.filter { path($0.works) == clean && $0.isEditor == editor }
        if let shown, let front = own.first(where: { $0.id == shown }) { return front }
        return own.max { (!$0.exited ? 1 : 0, $0.lastUsed) < (!$1.exited ? 1 : 0, $1.lastUsed) }
    }

    public static func lastNvim(in list: [TerminalInstance]) -> TerminalInstance? {
        list.filter(\.runsNvim).max { $0.lastUsed < $1.lastUsed }
    }

    public static func path(_ root: String) -> String {
        URL(fileURLWithPath: root).resolvingSymlinksInPath().path
    }
}
