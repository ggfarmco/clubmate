import Foundation

import ClubmateProtocol

public struct AgentTally: Sendable, Equatable {
    public let active: Int
    public let needYou: Int
    public let needYouOwn: Int
    public let open: Int

    public init(_ sessions: [AgentSession]) {
        active = sessions.count(where: \.active)
        needYou = sessions.needsYouCount
        needYouOwn = sessions.needsYouCountOwn
        open = sessions.listedOpen
    }
}
