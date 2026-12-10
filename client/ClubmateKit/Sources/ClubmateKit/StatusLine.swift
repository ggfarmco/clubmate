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

    public static func needsShown(front: String, sidebarOnScreen: Bool, count: Int) -> Bool {
        count > 0 && (front != AgentsSection.id || !sidebarOnScreen)
    }

    public static func newFolders(_ names: [String]) -> String? {
        switch names.count {
        case 0: nil
        case 1: "New folder \(names[0]) · added while you were away"
        default: "\(names.count) new folders · added while you were away"
        }
    }
}
