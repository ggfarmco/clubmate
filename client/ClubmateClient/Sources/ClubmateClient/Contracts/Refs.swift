public struct WorkspaceRef: Codable, Sendable, Hashable {
    public var computer: String
    public var workspace: String

    public init(computer: String, workspace: String) {
        self.computer = computer
        self.workspace = workspace
    }
}

public struct ScreenRef: Codable, Sendable, Hashable {
    public var workspace: WorkspaceRef
    public var route: String
    public var params: [String: String]

    public init(workspace: WorkspaceRef, route: String, params: [String: String] = [:]) {
        self.workspace = workspace
        self.route = route
        self.params = params
    }
}
