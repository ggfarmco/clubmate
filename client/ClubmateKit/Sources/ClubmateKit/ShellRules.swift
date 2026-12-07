import Foundation

public enum ShellRules {
    public static func pickPlugin(index: Int, dock: DockState) -> String? {
        dock.order.indices.contains(index - 1) ? dock.order[index - 1] : nil
    }

    public static func newTarget(place: Place, picked: String) -> ShellNew {
        guard place == .sidebar, !picked.isEmpty, picked != AgentsSection.id else { return .session }
        return .plugin(picked)
    }
}
