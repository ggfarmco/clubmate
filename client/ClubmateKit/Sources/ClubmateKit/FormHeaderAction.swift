import Foundation

public struct FormHeaderAction: Equatable, Sendable {
    public let id: String
    public let label: String
    public let glyph: String
    public let key: String
    public let help: String
    public let helpAnswered: String
    public let helpAnsweredMany: String
    public let action: String

    public init?(form: SDUINode) {
        guard let object = form.props["headerAction"]?.objectValue,
              let id = object["id"]?.stringValue, let label = object["label"]?.stringValue, let action = object["action"]?.stringValue
        else { return nil }
        self.id = id
        self.label = label
        self.action = action
        glyph = object["glyph"]?.stringValue ?? ""
        key = object["key"]?.stringValue ?? ""
        help = object["help"]?.stringValue ?? ""
        helpAnswered = object["helpAnswered"]?.stringValue ?? ""
        helpAnsweredMany = object["helpAnsweredMany"]?.stringValue ?? ""
    }

    public var combo: KeyCombo? { KeyCombo(key) }

    public func tooltip(answered titles: [String]) -> String {
        var lines = [help]
        if !titles.isEmpty {
            lines.append((titles.count == 1 ? helpAnswered : helpAnsweredMany).replacingOccurrences(of: "{title}", with: titles.joined(separator: ", ")))
        }
        if let hint = combo?.label {
            lines[lines.count - 1] += " · " + hint
        }
        return lines.filter { !$0.isEmpty }.joined(separator: "\n")
    }

    public static func answered(in form: SDUINode, values: [String: JSONValue]) -> [String] {
        var titles: [String] = []
        func visit(_ children: [SDUINode]) {
            for child in children where child.type != "form" {
                if child.type == "choice", child.string("text") != nil, let id = child.id, let title = child.string("title") ?? child.string("text"), FormState.holds(values[id]) || child.choiceOther().map({ FormState.holds(values[$0.id]) }) == true {
                    titles.append(title)
                }
                visit(child.children)
            }
        }
        visit(form.children)
        return titles
    }
}

public enum ElapsedClock {
    public static func text(since milliseconds: Double, now: Date) -> String {
        let seconds = max(0, Int(now.timeIntervalSince1970 - milliseconds / 1000))
        return "\(seconds / 60):" + String(format: "%02d", seconds % 60)
    }
}
