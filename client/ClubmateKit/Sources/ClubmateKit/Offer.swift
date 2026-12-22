import Foundation

import ClubmateProtocol

public struct OfferMove: Decodable, Sendable, Equatable {
    public enum Kind: String, Decodable, Sendable {
        case scratch
        case terminal
        case place
        case browser
        case settings
    }

    public let kind: Kind
    public let root: String?
    public let session: String?
    public let terminal: String?
    public let section: String?
    public let slot: String?
    public let node: String?
    public let plugin: String?

    public init(kind: Kind, root: String? = nil, session: String? = nil, terminal: String? = nil, section: String? = nil, slot: String? = nil, node: String? = nil, plugin: String? = nil) {
        self.kind = kind
        self.root = root
        self.session = session
        self.terminal = terminal
        self.section = section
        self.slot = slot
        self.node = node
        self.plugin = plugin
    }
}

public struct OfferTaken: Decodable, Sendable, Equatable {
    public static let browserBusyNote = "The browser is busy with another handoff"

    public let move: OfferMove?
    public let note: String?
}
