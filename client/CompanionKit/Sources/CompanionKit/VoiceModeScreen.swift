import Foundation

import ClubmateProtocol

public struct VoiceModeScreen: Equatable, Sendable {
    public enum Face: String, CaseIterable, Sendable {
        case loading, listening, hearing, undo, sending, working, speaking, interrupted, muted, asleep, call, lost, error
    }

    public enum Tone: Sendable {
        case mine, voice, between, closed, broken
    }

    public enum Action: Equatable, Sendable {
        case wake, unmute
    }

    public let face: Face
    public let word: String
    public let tone: Tone
    public let line: String
    public let action: Action?
    public let micOpen: Bool
    public let firstRunCard: Bool

    public init(status: VoiceMode.Status, conversation: VoiceConversation?, muted: Bool, partial: String = "", failure: String? = nil, firstRunSeen: Bool = false) {
        let conversation = conversation
        let failureText = [conversation?.error, failure].compactMap { $0 }.first { !$0.isEmpty }
        let face: Face
        if status == .linkLost {
            face = .lost
        } else if failureText != nil {
            face = .error
        } else if muted || conversation?.muted == true {
            face = .muted
        } else if let conversation {
            switch conversation.phase {
            case .asleep: face = conversation.asleepWhy == "call" ? .call : .asleep
            case .loading, .off: face = .loading
            case .speaking: face = conversation.hold ? .interrupted : .speaking
            case .sending: face = conversation.undoWindow ? .undo : .sending
            case .listening: face = partial.isEmpty ? (conversation.working ? .working : .listening) : .hearing
            case .waiting: face = conversation.working ? .working : (partial.isEmpty ? .listening : .hearing)
            }
        } else {
            face = .loading
        }
        self.face = face
        word = Self.word(face)
        tone = Self.tone(face)
        action = switch face {
        case .muted: .unmute
        case .asleep, .call: .wake
        default: nil
        }
        micOpen = switch face {
        case .listening, .hearing, .undo, .sending, .working, .speaking, .interrupted: true
        default: false
        }
        firstRunCard = conversation?.firstRun == true && !firstRunSeen && status == .on
        line = Self.line(face, conversation: conversation, partial: partial, failure: failureText)
    }

    public static let firstRunWords = "The microphone is open while voice is awake, but only speech leaves the phone."

    public static func wordFor(_ face: Face) -> String { word(face) }

    public static func toneFor(_ face: Face) -> Tone { tone(face) }

    static func word(_ face: Face) -> String {
        switch face {
        case .loading: "Loading"
        case .listening: "Listening"
        case .hearing: "Hearing"
        case .undo: "Sending soon"
        case .sending: "Sending"
        case .working: "Working"
        case .speaking: "Speaking"
        case .interrupted: "Interrupted?"
        case .muted: "Muted"
        case .asleep: "Asleep"
        case .call: "Paused"
        case .lost: "Connection lost"
        case .error: "Error"
        }
    }

    static func tone(_ face: Face) -> Tone {
        switch face {
        case .listening, .hearing, .undo: .mine
        case .speaking, .interrupted: .voice
        case .loading, .sending, .working: .between
        case .muted, .asleep, .call, .lost: .closed
        case .error: .broken
        }
    }

    static func line(_ face: Face, conversation: VoiceConversation?, partial: String, failure: String?) -> String {
        if conversation?.confirmsCancel == true { return VoiceConversation.cancelQuestion }
        switch face {
        case .loading: return conversation?.loading.map { "Downloading the voice, once · \($0.line)" } ?? "Starting the speech models"
        case .listening: return conversation?.quiet == true ? "Speak · answers stay in the chat" : "Speak"
        case .hearing: return partial
        case .undo: return "Say more to add, or wait to send"
        case .sending: return "Sending to the session"
        case .working: return "The agent is working"
        case .speaking: return "Interrupt by voice"
        case .interrupted: return "Speech paused · deciding"
        case .muted: return conversation?.quiet == true ? "Microphone closed · answers stay in the chat" : "Microphone closed"
        case .asleep: return "2 min without speech · microphone closed"
        case .call: return "Another app has the audio · microphone closed"
        case .lost: return "Tap to continue"
        case .error: return failure ?? "Something went wrong"
        }
    }
}
