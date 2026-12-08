import Foundation

import ClubmateProtocol

public struct NvimInstance: Codable, Equatable, Sendable {
    public let root: String
    public let session: String
    public let state: String
}

public enum NvimInstances {
    public static let command = "editor-nvim.instances"
    public static let topic = "editor-nvim.instances"
    public static let closedTopic = "editor-nvim.closed"

    private struct Event: Decodable {
        let instances: [NvimInstance]
    }

    public static func list(_ value: JSONValue) -> [NvimInstance] {
        if let list = try? value.decode([NvimInstance].self) { return list }
        return (try? value.decode(Event.self))?.instances ?? []
    }

    public static func find(_ root: String, in list: [NvimInstance]) -> NvimInstance? {
        let clean = URL(fileURLWithPath: root).standardized.path
        return list.first { URL(fileURLWithPath: $0.root).standardized.path == clean }
    }
}
