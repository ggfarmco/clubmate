import CoreGraphics
import Foundation

public enum ShellKeys {
    public static let screen = "screen"
    public static let split = "split"
    public static let splitWidth = "splitWidth"
    public static let mainPlugin = "mainPlugin"
    public static let scratchRoot = "scratchRoot"
    public static let dock = "dock"
    public static let scratchPrefix = "scratch/"

    public static func scratch(_ root: String) -> String {
        scratchPrefix + root
    }
}

public struct ShellScreenReport: Encodable, Equatable, Sendable {
    public let workspaceId: String
    public var onScreen: [String] = []
    public var behind: [String] = []
    public var keys: String?
    public var split: String?
    public var scratchRoot: String?
    public var scratchSession: String?
    public var typing = false
    public var views: [String] = []
    public var viewsBehind: [String] = []
    public var viewsKeys: String?
    public var launch: String?

    public init(workspaceId: String) {
        self.workspaceId = workspaceId
    }

    private enum CodingKeys: String, CodingKey {
        case workspaceId
        case onScreen
        case behind
        case keys
        case split
        case scratchRoot
        case scratchSession
        case typing
        case views
        case viewsBehind
        case viewsKeys
        case launch
    }

    public func encode(to encoder: any Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(workspaceId, forKey: .workspaceId)
        try container.encode(onScreen, forKey: .onScreen)
        try container.encode(behind, forKey: .behind)
        try container.encodeIfPresent(keys, forKey: .keys)
        try container.encodeIfPresent(split, forKey: .split)
        try container.encodeIfPresent(scratchRoot, forKey: .scratchRoot)
        try container.encodeIfPresent(scratchSession, forKey: .scratchSession)
        try container.encode(typing, forKey: .typing)
        if !views.isEmpty { try container.encode(views, forKey: .views) }
        if !viewsBehind.isEmpty { try container.encode(viewsBehind, forKey: .viewsBehind) }
        if let viewsKeys { try container.encode(viewsKeys, forKey: .viewsKeys) }
        try container.encodeIfPresent(launch, forKey: .launch)
    }
}

public struct FocusRequest: Equatable, Sendable {
    public let slot: String
    public let serial: Int
    public let field: Bool
    public let node: String?

    public init(slot: String, serial: Int, field: Bool = false, node: String? = nil) {
        self.slot = slot
        self.serial = serial
        self.field = field
        self.node = node
    }

    public static func matches(_ node: String?, target: String?) -> Bool {
        guard let target else { return true }
        guard let node else { return false }
        return node == target || node.hasPrefix(target + "/")
    }
}
