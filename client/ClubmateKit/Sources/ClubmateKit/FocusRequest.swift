import Foundation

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
