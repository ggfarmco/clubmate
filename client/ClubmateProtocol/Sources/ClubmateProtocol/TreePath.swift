public enum TreePath {
    /// The ids of the rows over the given one, the top one first. Nil when the tree does not have it: then it can still come. A pinned copy under a folded row is seen as it is, so it does not count.
    public static func above(_ id: String, _ items: [SDUITreeItem]) -> [String]? {
        for item in items {
            if item.id == id, !item.pinned { return [] }
            if let path = above(id, item.children) { return [item.id] + path }
        }
        return nil
    }
}
