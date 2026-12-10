import Foundation

import ClubmateProtocol

public struct FolderList: Equatable, Sendable {
    public enum Mark: Equatable, Sendable {
        case new
        case missing
    }

    public struct Row: Equatable, Identifiable, Sendable {
        public let item: SDUITreeItem
        public let depth: Int

        public var id: String { item.id }
    }

    public enum Choice: Equatable, Sendable {
        case show(String)
        case run(SDUIMenuEntry)
        case menu
    }

    public static let checkAction = "foldersCheck"

    public let title: String
    public let mark: Mark?
    public let tree: SDUINode
    public let rows: [Row]

    public init?(_ slot: SDUINode?) {
        guard let slot, let title = slot.node(type: "text", id: "foldersTitle"), let tree = slot.node(type: "tree", id: "folders") else { return nil }
        self.title = title.string("text") ?? ""
        self.tree = tree
        mark = switch title.string("tone") {
        case "warning": .missing
        case nil: nil
        default: .new
        }
        func visit(_ items: [SDUITreeItem], _ depth: Int) -> [Row] {
            items.flatMap { [Row(item: $0, depth: depth)] + visit($0.shownChildren, depth + 1) }
        }
        rows = visit(tree.treeItems(), 0)
    }

    public static func choice(_ row: Row) -> Choice {
        if let target = row.item.mirrorOf { return .show(target) }
        if row.item.action, let entry = row.item.item.menu.first { return .run(entry) }
        return .menu
    }
}
