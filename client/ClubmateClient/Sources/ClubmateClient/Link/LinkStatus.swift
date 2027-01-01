import Foundation

public enum LinkDevice: Sendable, Equatable {
    case mac
    case phone
    case pad

    public var name: String {
        switch self {
        case .mac: "Mac"
        case .phone: "phone"
        case .pad: "iPad"
        }
    }

    public var product: String {
        self == .phone ? "iPhone" : name
    }
}

public struct LinkStatus: Sendable, Equatable {
    public enum State: Sendable, Equatable {
        case offline(String?)
        case connecting
        case online
        case revoked(relay: Bool)
        /// This device cannot prove the pairing, and the computer said nothing about its access.
        case unpaired

        public var isClosed: Bool {
            switch self {
            case .revoked, .unpaired: true
            case .offline, .connecting, .online: false
            }
        }
    }

    public var computer: String
    public var local: Bool
    public var state: State
    public var lastSeen: Date?

    public init(computer: String, local: Bool = false, state: State = .offline(nil), lastSeen: Date? = nil) {
        self.computer = computer
        self.local = local
        self.state = state
        self.lastSeen = lastSeen
    }

    public var line: String {
        computer + " · " + presence
    }

    public var presence: String {
        switch state {
        case .online: "online"
        case .connecting: "connecting"
        case .revoked(let relay): relay ? "relay access revoked" : "access revoked"
        case .unpaired: "pairing lost"
        case .offline: lastSeen.map { "offline since " + Self.clock($0) } ?? "offline"
        }
    }

    public var shortPresence: String {
        if case .offline = state { return "offline" }
        return presence
    }

    public var offlineDetail: String? {
        guard case .offline(let reason) = state else { return nil }
        let parts = [reason, asOf].compactMap { $0 }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    public func blocked(_ verb: String) -> String? {
        switch state {
        case .online: nil
        case .revoked: "Can't \(verb) — access revoked"
        case .unpaired: "Can't \(verb) — pairing lost"
        case .offline, .connecting: offline(verb)
        }
    }

    public func blockedSince(_ verb: String) -> String? {
        switch state {
        case .online, .revoked, .unpaired: blocked(verb)
        case .offline, .connecting: offlineSince(verb)
        }
    }

    public func offlineSince(_ verb: String) -> String {
        [offline(verb), asOf].compactMap { $0 }.joined(separator: " · ")
    }

    public func elsewhere(needs: [String], open place: String, to act: String) -> String? {
        !local && needs.contains("local") ? "Open \(place) on \(computer) to \(act)." : nil
    }

    private func offline(_ verb: String) -> String {
        "Can't \(verb) — \(computer) is offline"
    }

    private var asOf: String? {
        lastSeen.map { "as of " + Self.clock($0) }
    }

    public static func clock(_ date: Date) -> String {
        date.formatted(date: Calendar.current.isDateInToday(date) ? .omitted : .abbreviated, time: .shortened)
    }
}
