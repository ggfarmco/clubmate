/// The last row of a list that is not all here. It stands for the rows of a part, see `SDUITreeItem.part`, or of a group that the client cuts.
public enum SDUITreeMore {
    private static let prefix = "more:"
    /// The core sends the rows of a part by hundreds, up to the most.
    public static let step = 100
    public static let most = 1000

    public static func id(_ key: String) -> String { prefix + key }

    /// The part or the group whose next rows this row asks for. Nil for each other row.
    public static func key(_ id: String) -> String? {
        id.hasPrefix(prefix) ? String(id.dropFirst(prefix.count)) : nil
    }

    public static func label(left: Int) -> String {
        left > step ? "Show \(step) more · \(left) left" : "Show \(left) more"
    }

    public static func searchLabel(left: Int) -> String { "\(left) more. Search to find them." }
}
