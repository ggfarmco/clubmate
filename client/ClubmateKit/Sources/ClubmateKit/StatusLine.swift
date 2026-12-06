import Foundation

public struct NeedsRow: Equatable, Identifiable, Sendable {
    public let id: String
    public let title: String
    public let detail: String?
}

public enum StatusLine {
    public static let needsGroup = "wt:inbox:needs"

    public static func needs(sidebar: SDUINode?) -> [NeedsRow] {
        let tree = AgentsSection.trees.lazy.compactMap { sidebar?.node(type: "tree", id: $0) }.first
        let group = tree?.treeItems().first { $0.item.id == needsGroup }
        return (group?.children ?? []).map { NeedsRow(id: $0.item.id, title: $0.item.label, detail: $0.help ?? $0.item.detail) }
    }

    public static func needsShown(sidebarOnScreen: Bool, count: Int) -> Bool {
        !sidebarOnScreen && count > 0
    }

    public static func newFolders(_ names: [String]) -> String? {
        switch names.count {
        case 0: nil
        case 1: "New folder \(names[0]) · added while you were away"
        default: "\(names.count) new folders · added while you were away"
        }
    }

    public static func keysPlugin(_ shell: ShellState) -> String {
        switch shell.keys {
        case .sidebar: shell.pickedPlugin
        case .scratchEditor, .scratchColumn: CodeSection.id
        default: shell.mainPlugin.isEmpty ? shell.pickedPlugin : shell.mainPlugin
        }
    }
}
