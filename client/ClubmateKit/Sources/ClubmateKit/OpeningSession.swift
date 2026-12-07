import Foundation

import ClubmateProtocol

public struct OpeningSession: Sendable {
    public let session: String
    public let done: @MainActor @Sendable (Bool) -> Void
}

extension AgentSessionID {
    public static func make() -> String {
        var generator = SystemRandomNumberGenerator()
        return prefix + String(UInt64.random(in: .min ... .max, using: &generator), radix: 16).leftPadded(to: 16)
    }
}

private extension String {
    func leftPadded(to length: Int) -> String {
        String(repeating: "0", count: max(0, length - count)) + self
    }
}
