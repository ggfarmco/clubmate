import ClubmateProtocol

public struct ChannelNotification: Sendable, Equatable {
    public var method: String
    public var params: JSONValue

    public init(method: String, params: JSONValue) {
        self.method = method
        self.params = params
    }
}

public protocol CoreChannel: Sendable {
    var notifications: AsyncStream<ChannelNotification> { get }

    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue
    func close() async
}

extension CoreChannel {
    public func command(_ id: String, workspace: String?, args: JSONValue?, requestId: String? = nil) async throws -> JSONValue {
        var params: [String: JSONValue] = ["id": .string(id), "args": args ?? .object([:])]
        params["workspaceId"] = workspace.map(JSONValue.string)
        params["requestId"] = requestId.map(JSONValue.string)
        return try await call("command.run", .object(params))
    }
}

public enum ChannelError: Error, Sendable, Equatable {
    case notSent
    case lost
    case revoked
    case refused(code: Int, reason: String?, message: String)
}
