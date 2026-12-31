import Foundation

public enum ShellRules {
    public static func pickPlugin(index: Int, dock: DockState) -> String? {
        dock.order.indices.contains(index - 1) ? dock.order[index - 1] : nil
    }

    public static func newTarget(place: Place, picked: String) -> ShellNew {
        guard !picked.isEmpty, picked != AgentsSection.id, picked != FactorySection.id else { return .session }
        return place == .sidebar || place == .main && ownNew.contains(picked) ? .plugin(picked) : .session
    }

    private static let ownNew: Set<String> = ["wiki", "backlog"]
}

extension WorkspaceUIStore {
    public var newTarget: ShellNew {
        ShellRules.newTarget(place: place, picked: place == .sidebar ? screens.tree : front)
    }
}
