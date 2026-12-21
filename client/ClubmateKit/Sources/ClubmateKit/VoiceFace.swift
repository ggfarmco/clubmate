import Foundation

import ClubmateProtocol

public enum VoiceFace: String, CaseIterable, Sendable {
    case off, loading, asleep, listening, hearing, undo, sending, working, speaking, interrupted, paused, muted, onPhone, error

    public enum Tone: Sendable {
        case mine, voice, between, closed, broken
    }

    public init(_ conversation: VoiceConversation?, hearing: Bool = false, dictating: Bool = false, opening: Bool = false, failure: String? = nil, viewer: VoiceConversation.Owner = .mac) {
        guard let conversation, conversation.on else {
            self = .off
            return
        }
        if conversation.owner == .phone, viewer == .mac {
            self = .onPhone
        } else if !dictating, !(conversation.error ?? "").isEmpty || !(failure ?? "").isEmpty {
            self = .error
        } else if conversation.muted {
            self = .muted
        } else if conversation.paused {
            self = .paused
        } else {
            switch conversation.phase {
            case .off: self = .off
            case .loading: self = .loading
            case .asleep: self = .asleep
            case .speaking: self = conversation.hold ? .interrupted : .speaking
            case .sending: self = conversation.undoWindow ? .undo : .sending
            case .listening: self = hearing ? .hearing : (conversation.working ? .working : .listening)
            case .waiting: self = conversation.working ? .working : (hearing ? .hearing : .listening)
            }
            if opening, self == .listening || self == .hearing { self = .loading }
        }
    }

    public var tone: Tone {
        switch self {
        case .listening, .hearing, .undo: .mine
        case .speaking, .interrupted: .voice
        case .loading, .sending, .working: .between
        case .off, .asleep, .paused, .muted, .onPhone: .closed
        case .error: .broken
        }
    }

    public var word: String {
        switch self {
        case .off: "Off"
        case .loading: "Loading"
        case .asleep: "Asleep"
        case .listening: "Listening"
        case .hearing: "Hearing"
        case .undo: "Sending soon"
        case .sending: "Sending"
        case .working: "Working"
        case .speaking: "Speaking"
        case .interrupted: "Interrupted?"
        case .paused: "Paused"
        case .muted: "Muted"
        case .onPhone: "On the phone"
        case .error: "Error"
        }
    }

    public var micOpen: Bool {
        switch self {
        case .listening, .hearing, .undo, .sending, .working, .speaking, .interrupted: true
        case .off, .loading, .asleep, .paused, .muted, .onPhone, .error: false
        }
    }
}

public struct VoiceLogEntry: Equatable, Identifiable, Sendable {
    public enum Side: Sendable {
        case user, claude
    }

    public let id: Int
    public let side: Side
    public let text: String
}

public enum VoiceFirstRun {
    public static let words = "The microphone is open while voice is awake, but only speech leaves the Mac."
}
