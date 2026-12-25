import Foundation

public struct NeedsRow: Equatable, Identifiable, Sendable {
    public let id: String
    public let title: String
    public let detail: String?
}

public enum StatusLine {
    public static let needsGroup = "wt:inbox:needs"

    public static func needs(sidebar: SDUINode?) -> [NeedsRow] {
        (group(sidebar)?.children ?? []).map { NeedsRow(id: $0.item.id, title: $0.item.label, detail: $0.help ?? $0.item.detail) }
    }

    public static func needsShown(sidebar: SDUINode?, count: Int, passed: Bool) -> Bool {
        count > 0 && (passed || group(sidebar) == nil || TreeCursor.openList(items(sidebar)) != nil)
    }

    private static func group(_ sidebar: SDUINode?) -> SDUITreeItem? {
        items(sidebar).first { $0.item.id == needsGroup }
    }

    private static func items(_ sidebar: SDUINode?) -> [SDUITreeItem] {
        AgentsSection.tree(sidebar)?.treeItems() ?? []
    }

    public static func needsLabel(_ count: Int) -> String {
        count == 1 ? "1 needs you" : "\(count) need you"
    }

    public static func newFolders(_ names: [String]) -> String? {
        switch names.count {
        case 0: nil
        case 1: "New folder \(names[0]) · added while you were away"
        default: "\(names.count) new folders · added while you were away"
        }
    }
}
