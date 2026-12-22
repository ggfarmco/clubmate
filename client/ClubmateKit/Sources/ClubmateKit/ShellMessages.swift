import CoreGraphics
import Foundation

enum UIMessage: Sendable {
    case view(UINotification, closed: Bool)
    case focus(UIFocusNotification)
    case ignored

    static func carries(_ method: String) -> Bool {
        ["ui.focus", "ui.updated", "ui.closed"].contains(method)
    }

    @concurrent static func decode(_ notification: RPCNotification) async -> UIMessage {
        let state = TranscriptSignposts.signposter.beginInterval("slot.decode")
        defer { TranscriptSignposts.signposter.endInterval("slot.decode", state) }
        switch notification.method {
        case "ui.focus":
            return (try? notification.decodeParams(UIFocusNotification.self)).map { .focus($0) } ?? .ignored
        case "ui.updated", "ui.closed":
            return (try? notification.decodeParams(UINotification.self)).map { .view($0, closed: notification.method == "ui.closed") } ?? .ignored
        default:
            return .ignored
        }
    }
}

struct UIFocusNotification: Decodable, Sendable {
    let subscription: String
    let section: String
    let slot: String
    let field: Bool?
    let node: String?
    let root: String?
    let direct: Bool?
}

struct UINotification: Decodable, Sendable {
    let subscription: String
    let view: SlotUpdate?
}
