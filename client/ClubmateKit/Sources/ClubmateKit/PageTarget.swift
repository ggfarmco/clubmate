import ClubmateProtocol

public struct PageTarget: Equatable, Sendable {
    public let workspace: String
    public let open: NotifyOpen

    public init?(_ prop: JSONValue?) {
        guard let workspace = prop?["workspace"]?.stringValue, !workspace.isEmpty, let open = NotifyOpen(prop) else { return nil }
        self.workspace = workspace
        self.open = open
    }
}
