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

public enum ChannelError: Error, Sendable, Equatable {
    case notSent
    case lost
    case revoked
    case refused(code: Int, reason: String?, message: String)
}
