import Foundation

/// One message that waits above the composer. The plugin decides whose it is and what its buttons do; a client only lays it out.
public struct SDUIWaitingRow: Identifiable, Sendable, Equatable {
    public let id: String
    public let from: String?
    public let by: String?
    public let reason: String?
    public let note: String?
    public let timing: String?
    /// How the text begins, on one line.
    public let start: String
    public let text: String
    public let more: Bool
    public let count: String?
    public let buttons: [SDUINode]

    public init?(_ node: SDUINode) {
        guard node.type == "waitingRow", let id = node.id else { return nil }
        self.id = id
        from = node.string("from")
        by = node.string("by")
        reason = node.string("reason")
        note = node.string("note")
        timing = node.string("timing")
        let mark = node.bool("voice") == true ? "🎙 " : ""
        start = node.string("start").map { mark + $0 } ?? ""
        text = node.string("text").map { mark + $0 } ?? ""
        more = node.bool("more") == true
        count = node.string("count")
        buttons = node.children
    }

    /// Not a person's message: its buttons stand in the open row only, under the text they are about.
    public var foreign: Bool { from != nil || by != nil }

    /// The head of the open row.
    public var title: String {
        if let from { return "\(SDUIWaiting.from) \(from) \(SDUIWaiting.toAgent)" }
        return by ?? "Message"
    }

    public func meta(timing shown: Bool = true) -> String? {
        let words = [count, shown ? timing : nil].compactMap { $0 }
        return words.isEmpty ? nil : words.joined(separator: " · ")
    }
}

public enum SDUIWaiting {
    public static let from = "from"
    public static let toAgent = "→ agent"

    /// The most of the chat's height that stands between the transcript and the composer.
    public static let share = 0.45
    /// The open text shows this many lines, then it scrolls.
    public static let lines = 7
    /// Widths of the row, in points at the default text size.
    public static let toAgentFrom = 420.0
    public static let timingFrom = 330.0
    public static let besideFrom = 578.0

    /// The name takes a part of the row, so that the start of the text stays in view.
    public static func nameWidth(_ row: Double, timing: Bool) -> Double {
        row * (timing ? 0.44 : 0.6)
    }

    /// The open text gives way first when the chat is low; two lines stay.
    public static func textHeight(line: Double, limit: Double?, around: Double) -> Double {
        let whole = line * Double(lines)
        guard let limit else { return whole }
        return max(line * 2, min(whole, limit - around))
    }
}
