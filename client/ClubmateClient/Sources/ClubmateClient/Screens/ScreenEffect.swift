import Foundation

import ClubmateProtocol

public enum ScreenEffect: Sendable {
    case push(ScreenRef, title: String?)
    case replace(ScreenRef, title: String?)
    case present(ScreenRef, title: String?)
    case pop
    case dismiss
    case copy(String)
    case openURL(String)
    case share(String)
    case focus(String)
    case scrollTo(String)
    case native(NativeCall)
    case confirm(ScreenQuestion)
    case acted(ScreenPress, ScreenActed)
    case refused(ScreenPress, ScreenRefusal)
    case inlineRefused(ScreenPress)
    /// The queue has the first message of a new session, and the form is empty. The computer did not answer yet.
    case starting(QueuedAction)
}

public struct NativeCall: Sendable, Equatable {
    public let kind: String
    public let press: ScreenPress
    let then: JSONValue?
}

public struct ScreenQuestion: Sendable {
    public let text: String
    public let action: String
    public let press: ScreenPress
    public let yes: @MainActor @Sendable () -> Void
    public internal(set) var destructive = true
}

public enum ScreenRefusal: Sendable, Equatable {
    /// `cant` is the phrase of the plugin that reads after "Can't". Without it the words come from the label of the button.
    case offline(action: String, cant: String? = nil)
    case revoked
    case mayHaveRun(action: String, cant: String? = nil)
    case said(code: String?, message: String)
    case notStored

    public init(_ error: any Error, action: String, cant: String? = nil) {
        self = switch error as? ChannelError {
        case .notSent?: .offline(action: action, cant: cant)
        case .lost?, nil: .mayHaveRun(action: action, cant: cant)
        case .revoked?: .revoked
        case .refused(_, let reason, let message)?: .said(code: reason, message: AccessWords.refused("this action", message))
        }
    }
}

public enum PageEdge: Sendable {
    case older, newer
}

enum ActionPlan {
    static let dismiss = "dismiss"
    private static let order = ["tap", "select", "submit", "change", "expand", "collapse", "sort", "drop", "menu", "appear"]

    static func event(in action: JSONValue) -> JSONValue? {
        if action["do"]?.stringValue == "event" { return action }
        for step in action["steps"]?.arrayValue ?? [] {
            if let event = event(in: step) { return event }
        }
        return action["then"].flatMap(event(in:))
    }

    static func place(_ value: JSONValue, _ eval: (JSONValue) -> JSONValue) -> JSONValue {
        value["$x"].map(eval) ?? value
    }

    static func places(_ values: JSONValue?, _ eval: (JSONValue) -> JSONValue) -> [String: JSONValue] {
        (values?.objectValue ?? [:]).mapValues { place($0, eval) }
    }

    static func action(for press: String, on node: ScreenNode) -> JSONValue? {
        guard let on = node.fields["on"]?.objectValue else { return nil }
        if let exact = on[press] { return exact }
        for key in order {
            if let action = on[key], event(in: action)?["action"]?.stringValue == press { return action }
        }
        if press == "toggle" { return on["change"] }
        if press == dismiss, on["tap"]?["do"]?.stringValue == dismiss { return on["tap"] }
        return press == node.id ? on["tap"] : nil
    }

    static func event(_ name: String, on node: ScreenNode) -> JSONValue? {
        for action in node.fields["on"]?.objectValue?.values.map({ $0 }) ?? [] {
            if let event = event(in: action), event["action"]?.stringValue == name { return event }
        }
        return nil
    }

    static func seen(in group: ScreenNode, _ eval: (JSONValue) -> JSONValue) -> [String: String] {
        var out: [String: String] = [:]
        group.forEach { node in
            guard node === group || node.form === group else { return }
            for (key, action) in node.fields["on"]?.objectValue ?? [:] {
                guard let event = event(in: action), let seen = event["value"]?["seen"].map({ place($0, eval) })?.stringValue else { continue }
                out["\(node.id)/\(event["action"]?.stringValue ?? key)"] = seen
            }
        }
        return out
    }

    static func value(_ event: JSONValue, given: JSONValue?, _ eval: (JSONValue) -> JSONValue) -> JSONValue? {
        guard event["value"] != nil else { return given }
        let own = places(event["value"], eval)
        guard case .object(let given)? = given else { return .object(own) }
        return .object(given.merging(own) { $1 })
    }

    static func overlay(_ event: JSONValue, _ eval: (JSONValue) -> JSONValue) -> [String: [JSONValue]] {
        var out: [String: [JSONValue]] = [:]
        for op in event["optimistic"]?.arrayValue ?? [] {
            guard case .object(var fields) = op, let id = fields["id"]?.stringValue else { continue }
            if fields["props"] != nil { fields["props"] = .object(places(fields["props"], eval)) }
            if let rows = fields["rows"]?.arrayValue {
                fields["rows"] = .array(rows.map { row in
                    guard case .object(var change) = row else { return row }
                    if let id = change["id"] { change["id"] = place(id, eval) }
                    for part in ["props", "row"] where change[part] != nil { change[part] = .object(places(change[part], eval)) }
                    return .object(change)
                })
            }
            out[id, default: []].append(.object(fields))
        }
        return out
    }

    static func row(_ id: String, in node: ScreenNode) -> JSONValue? {
        func find(_ rows: [JSONValue]) -> JSONValue? {
            for row in rows {
                if row["id"]?.stringValue == id { return row }
                if let inner = row["children"]?.arrayValue, let found = find(inner) { return found }
            }
            return nil
        }
        return node.rowProp.flatMap { node.props[$0]?.arrayValue }.flatMap(find)
    }
}
