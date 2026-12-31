import ClubmateClient
import ClubmateProtocol

struct TestLine: CoreChannel {
    let reply: @Sendable (String, JSONValue) async throws -> JSONValue
    var notifications: AsyncStream<ChannelNotification> { AsyncStream { $0.finish() } }
    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        try await reply(method, params)
    }
    func close() async {}
}
