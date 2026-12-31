import Foundation

import ClubmateProtocol

/// The open wiki page as the chat beside it shows and sends it.
public struct ChatPage: Equatable, Sendable {
    public static let chip = "ctx/page"

    public let id: String
    public let title: String

    public init(id: String, title: String) {
        self.id = id
        self.title = title
    }

    public func added(to tree: SDUINode) -> SDUINode {
        tree.replacingFirst("composer") { composer in
            var composer = composer
            let chip = JSONValue.object(["id": .string(Self.chip), "kind": .string("page"), "path": .string("\(title) page"), "context": .bool(true), "removable": .bool(true)])
            composer.props["attachments"] = .array((composer.props["attachments"]?.arrayValue ?? []) + [chip])
            return composer
        }
    }

    public func added(to message: [String: JSONValue]) -> [String: JSONValue] {
        message.merging(["page": .object(["page": .string(id), "title": .string(title)])]) { $1 }
    }
}
