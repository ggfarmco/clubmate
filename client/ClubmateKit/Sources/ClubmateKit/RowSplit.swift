import Foundation

public enum RowSplit {
    public static let mirrorPrefix = "mirror:"
    public static let worktreePrefix = "wt:"
    public static let nvimMark = "nvim"
    public static let nvimStartCommand = "editor-nvim.start"
    public static let terminalsMark = "terminals"

    public static func session(_ target: String) -> String? {
        let id = target.hasPrefix(mirrorPrefix) ? String(target.dropFirst(mirrorPrefix.count)) : target
        return AgentsSection.isSession(id) ? id : nil
    }

    public static func mark(_ mark: String, row: String, terminals: [TerminalInstance] = []) -> SplitContent? {
        guard let root = worktree(row) else { return nil }
        switch mark {
        case nvimMark: return .nvim(root: root)
        case terminalsMark: return TerminalInstances.target(root: root, shown: nil, in: terminals).map { .terminal($0.id) }
        default: return nil
        }
    }

    public static func worktree(_ row: String) -> String? {
        let id = row.hasPrefix(mirrorPrefix) ? String(row.dropFirst(mirrorPrefix.count)) : row
        guard id.hasPrefix(worktreePrefix) else { return nil }
        let root = String(id.dropFirst(worktreePrefix.count))
        return root.isEmpty ? nil : root
    }
}
