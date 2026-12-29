/// The address of a workspace in the windows of this Mac. Two computers can have
/// a workspace with the same id, so a workspace of another computer carries both.
/// A workspace of this Mac stays a bare id, as each kept layout already has it.
public struct WorkspaceKey: Hashable, Sendable {
    /// The id of a computer never contains it: the store of the pairings refuses such an id.
    private static let separator: Character = "#"

    /// Nil on this Mac.
    public let computer: String?
    /// The id that the computer itself knows.
    public let workspace: String

    public init(computer: String?, workspace: String) {
        self.computer = computer
        self.workspace = workspace
    }

    public init(_ text: String) {
        guard let cut = text.firstIndex(of: Self.separator), cut != text.startIndex else {
            self.init(computer: nil, workspace: text)
            return
        }
        self.init(computer: String(text[..<cut]), workspace: String(text[text.index(after: cut)...]))
    }

    public var text: String { Self.mark(workspace, of: computer) }
    public var isLocal: Bool { computer == nil }

    /// Any id of an object of another computer, made unique among all of them.
    public static func mark(_ id: String, of computer: String?) -> String {
        computer.map { $0 + String(separator) + id } ?? id
    }
}
