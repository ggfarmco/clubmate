import Foundation

public enum RowSplit {
    public static let mirrorPrefix = "mirror:"
    public static let worktreePrefix = "wt:"
    public static let nvimMark = "nvim"
    public static let nvimStartCommand = "editor-nvim.start"
    public static let terminalsMark = "terminals"

    public static func session(_ row: String) -> String? {
        let id = row.hasPrefix(mirrorPrefix) ? String(row.dropFirst(mirrorPrefix.count)) : row
        return AgentsSection.isSession(id) ? id : nil
    }

    public static func worktree(_ row: String) -> String? {
        let id = row.hasPrefix(mirrorPrefix) ? String(row.dropFirst(mirrorPrefix.count)) : row
        guard id.hasPrefix(worktreePrefix) else { return nil }
        let root = String(id.dropFirst(worktreePrefix.count))
        return root.isEmpty ? nil : root
    }
}
