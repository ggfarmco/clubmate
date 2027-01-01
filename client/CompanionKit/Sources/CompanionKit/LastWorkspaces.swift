import Foundation

public struct LastWorkspaces: Equatable, Sendable {
    public static let defaultsKey = "lastWorkspaces"

    private var ids: [String: String]

    public init(_ ids: [String: String] = [:]) {
        self.ids = ids
    }

    public subscript(computer: String) -> String? {
        get { ids[computer] }
        set { ids[computer] = newValue }
    }

    /// Work in the workspaces never changes the answer: `settle` picks by it, once.
    public func workspace(for computer: String, in list: [Workspace]) -> Workspace? {
        list.first { $0.id == ids[computer] } ?? Workspace.homeFirst(list).first
    }

    /// Picks a workspace when none is kept or the kept one is gone. `open` is the workspace whose page the person reads.
    public mutating func settle(_ computer: String, in list: [Workspace], open: String?) {
        guard !list.isEmpty, !list.contains(where: { $0.id == ids[computer] }) else { return }
        ids[computer] = (list.first { $0.id == open } ?? Self.first(in: list))?.id
    }

    /// The one where something waits, then the last active one, then Home.
    private static func first(in list: [Workspace]) -> Workspace? {
        func active(_ list: [Workspace]) -> Workspace? {
            list.filter { $0.activity?.lastActiveAt != nil }.max { ($0.activity?.lastActiveAt ?? .distantPast) < ($1.activity?.lastActiveAt ?? .distantPast) }
        }
        let waiting = Workspace.homeFirst(list).filter { ($0.activity?.needsYou ?? 0) > 0 }
        return active(waiting) ?? waiting.first ?? active(list) ?? Workspace.homeFirst(list).first
    }

    public mutating func forget(computer: String) {
        ids[computer] = nil
    }

    public func save(to defaults: UserDefaults, key: String = defaultsKey) {
        defaults.set(ids, forKey: key)
    }

    public static func restore(from defaults: UserDefaults, key: String = defaultsKey) -> LastWorkspaces {
        LastWorkspaces(defaults.dictionary(forKey: key) as? [String: String] ?? [:])
    }
}
