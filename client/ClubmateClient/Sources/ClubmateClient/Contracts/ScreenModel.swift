import Foundation
import Observation

import ClubmateProtocol

public struct PluginStop: Sendable, Equatable {
    public var plugin: String
    public var state: String
    public var lastError: String

    public init(plugin: String, state: String, lastError: String) {
        self.plugin = plugin
        self.state = state
        self.lastError = lastError
    }
}

public enum ScreenStatus: Sendable, Equatable {
    case loading
    case live
    case copy(since: Date)
    case missing
    case stopped(PluginStop)
    case gone
}

public struct ScreenPress: Sendable, Equatable {
    public static let appear = "appear"

    public var node: String
    public var action: String
    public var item: String?
    public var value: JSONValue?

    public init(node: String, action: String, item: String? = nil, value: JSONValue? = nil) {
        self.node = node
        self.action = action
        self.item = item
        self.value = value
    }
}

/// What a client shows of a page: a change of it is the time for `ClientWorkspace.appear`.
public struct ScreenSight: Sendable, Equatable {
    public var ref: ScreenRef
    public var revision: Int64
    public var status: ScreenStatus
}

@MainActor
@Observable
public final class ScreenModel {
    public let ref: ScreenRef
    public internal(set) var tree: SDUINode?
    public internal(set) var revision: Int64 = 0
    public internal(set) var status = ScreenStatus.loading
    public internal(set) var refusal: String?
    /// What the plugin says about a page that is gone.
    public internal(set) var goneReason: String?
    /// The page went away while a press of its own had no answer: the answer tells the result.
    public internal(set) var goneOnPress = false
    /// The node whose press on this page waits for its answer.
    public internal(set) var acting: String?
    public internal(set) var title: String?
    public internal(set) var defaultParam: String?
    public internal(set) var behaves: ScreenBehaviour

    /// Grows when the user throws the draft away. An upload that started before then writes nothing in the next draft.
    @ObservationIgnored public internal(set) var draftGeneration = 0

    @ObservationIgnored public var readingRows: [String: String] = [:]

    nonisolated public static func composerStart(_ id: String) -> String { id + "/draftStart" }
    nonisolated public static func composerFiles(_ id: String) -> String { id + "/draftFiles" }

    @ObservationIgnored let onSet: (String, JSONValue) -> Void
    @ObservationIgnored let onSend: (ScreenPress) -> Void

    init(ref: ScreenRef, behaves: ScreenBehaviour, onSet: @escaping (String, JSONValue) -> Void, onSend: @escaping (ScreenPress) -> Void) {
        self.ref = ref
        self.behaves = behaves
        self.onSet = onSet
        self.onSend = onSend
    }

    public var sight: ScreenSight? {
        tree == nil ? nil : ScreenSight(ref: ref, revision: revision, status: status)
    }

    public func set(_ key: String, _ value: JSONValue) {
        onSet(key, value)
    }

    public func send(node: String, action: String, item: String? = nil, value: JSONValue? = nil) {
        onSend(ScreenPress(node: node, action: action, item: item, value: value))
    }

    /// A press that carries what was typed in a field outside a form: a text field is empty again after it.
    public func enter(node: String, action: String, value: JSONValue?) {
        // The queue button sits outside the individual session forms.
        if let answers = behaves.answers, node == answers + "/send", let tree {
            send(node: node, action: "openSendAll", value: OpenAnswers(tree).batch)
            return
        }
        let field = tree?.freeField(node)
        if field != nil, let value { set(node, value) }
        send(node: node, action: action, value: value)
        if let field, field.type == "textField" { set(node, .string(field.string("value") ?? "")) }
    }
}
