import Foundation

public enum DictationTarget: Hashable, Sendable {
    case assistant
    case conversation
    case quickField
    case composer(String)
    case askField(document: String, key: String)
    case text
    case password

    public enum Field: Hashable, Sendable {
        case none
        case readOnly
        case text
        case password
        case ask(document: String, key: String)
    }

    public enum Press: Equatable, Sendable {
        case pass
        case swallow(String?)
        case talk
    }

    public static let passwordNote = "Passwords are not dictated"
    public static let workspaceNote = "Open a workspace to dictate"
    public static let fieldNote = "Click a text field, then click the mic"

    public static func pick(_ field: Field, quick: Bool, composer: String?, conversing: Bool) -> DictationTarget {
        switch field {
        case .password: .password
        case .ask(let document, let key): .askField(document: document, key: key)
        case .text where quick: .quickField
        case .text: composer.map(DictationTarget.composer) ?? .text
        case .none, .readOnly: conversing ? .conversation : .assistant
        }
    }

    public var isField: Bool {
        self != .assistant && self != .conversation
    }

    public func press(voiceOn: Bool, workspace: Bool) -> Press {
        guard isField else { return voiceOn && workspace ? .talk : .pass }
        guard voiceOn else { return .swallow(nil) }
        if self == .password { return .swallow(Self.passwordNote) }
        return workspace ? .talk : .swallow(Self.workspaceNote)
    }
}

@MainActor
public protocol DictationFields: AnyObject {
    var focused: DictationTarget { get }
    var held: Bool { get }
    var replaces: Bool { get }
    func hold(_ target: DictationTarget)
    func insert(_ text: String, send: Bool) async -> Bool
}
