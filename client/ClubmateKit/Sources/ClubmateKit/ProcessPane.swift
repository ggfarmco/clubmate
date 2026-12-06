import Foundation

import ClubmateProtocol

public struct ProcessPane: Equatable, Sendable {
    public static let nodeID = "process"
    public static let restart = "restart"

    public let text: String
    public let action: String?

    public init?(_ tree: SDUINode?) {
        guard let tree, tree.type == "empty", tree.id == Self.nodeID, let text = tree.string("text") else { return nil }
        self.text = text
        action = tree.children.first { $0.id == Self.restart }?.string("label")
    }
}
