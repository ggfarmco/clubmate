import Foundation

public enum RemoteError: Error, Equatable, Sendable {
    case unauthorized
    case pairingFailed(String)
    case server(code: String, message: String)
    case http(Int)
    case unreachable(String)
    case notSent(String)
    case badResponse
    case hostNotAllowed
    case relayRevoked

    public init(_ error: ChannelError) {
        self = switch error {
        case .notSent: .notSent(Self.lineLost)
        case .lost: .unreachable(Self.lineLost)
        case .revoked: .unauthorized
        case .refused(let code, let reason, let message): .server(code: reason ?? String(code), message: message)
        }
    }

    private static let lineLost = "The connection to the computer was lost."
    public static let unanswered = "The computer did not answer. Tap again: it counts once."

    public static func sendFailure(_ error: any Error) -> String {
        switch error as? RemoteError {
        case .server(_, let message)? where !message.isEmpty: message
        case .unauthorized?, .relayRevoked?, .hostNotAllowed?: (error as? RemoteError)?.message ?? unanswered
        default: unanswered
        }
    }

    public static let relayRevokedMessage = "This phone's relay access was revoked: pair again."

    public var message: String {
        switch self {
        case .unauthorized: "Access revoked — pair again."
        case .pairingFailed(let message): message.isEmpty ? "Pairing failed. Ask Clubmate for a new code." : message
        case .server(_, let message): message
        case .http(let status): "The computer answered with HTTP \(status)."
        case .unreachable(let message), .notSent(let message): message
        case .badResponse: "The computer sent a response this app doesn't understand."
        case .hostNotAllowed: "None of the computer's addresses is on your Tailscale network."
        case .relayRevoked: RemoteError.relayRevokedMessage
        }
    }
}

public struct ComputerInfo: Codable, Sendable, Equatable {
    public let id: String
    public let name: String
    public let colour: String?
    public let model: String?

    public init(id: String, name: String, colour: String? = nil, model: String? = nil) {
        self.id = id
        self.name = name
        self.colour = colour
        self.model = model
    }
}
