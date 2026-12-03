import Foundation

import ClubmateProtocol

public enum MacColour: String, Sendable, CaseIterable, Identifiable {
    case sky
    case blue
    case indigo
    case purple
    case magenta
    case graphite

    public init(token: String?) {
        self = token.flatMap(MacColour.init(rawValue:)) ?? .graphite
    }

    public var id: String { rawValue }

    public var label: String {
        rawValue.prefix(1).uppercased() + rawValue.dropFirst()
    }

    public var dark: UInt32 { Roles.identity(rawValue).dark }

    public var light: UInt32 { Roles.identity(rawValue).light }
}

public struct MacTag: Codable, Sendable, Equatable, Hashable {
    public let name: String
    public let colour: String?

    public init(name: String, colour: String?) {
        self.name = name
        self.colour = colour
    }

    public var macColour: MacColour { MacColour(token: colour) }
}

extension Computer {
    public var tag: MacTag { MacTag(name: name, colour: colour?.isEmpty == false ? colour : nil) }
}
