import Foundation

import ClubmateProtocol

public enum VoiceFace: String, CaseIterable, Sendable {
    case off, loading, asleep, listening, hearing, undo, sending, working, speaking, interrupted, paused, error

    public enum Tone: Sendable {
        case mine, voice, between, closed, broken
    }

    public init(_ conversation: VoiceConversation?, hearing: Bool = false, failure: String? = nil) {
        guard let conversation, conversation.on else {
            self = .off
            return
        }
        if !(conversation.error ?? "").isEmpty || !(failure ?? "").isEmpty {
            self = .error
        } else if conversation.paused {
            self = .paused
        } else {
            switch conversation.phase {
            case .off: self = .off
            case .loading: self = .loading
            case .asleep: self = .asleep
            case .speaking: self = conversation.hold ? .interrupted : .speaking
            case .sending: self = conversation.undoWindow ? .undo : .sending
            case .listening: self = hearing ? .hearing : .listening
            case .waiting: self = conversation.working ? .working : (hearing ? .hearing : .listening)
            }
        }
    }

    public var tone: Tone {
        switch self {
        case .listening, .hearing, .undo: .mine
        case .speaking, .interrupted: .voice
        case .loading, .sending, .working: .between
        case .off, .asleep, .paused: .closed
        case .error: .broken
        }
    }

    public var word: String {
        switch self {
        case .off: "Выкл"
        case .loading: "Загрузка"
        case .asleep: "Сплю"
        case .listening: "Слушаю"
        case .hearing: "Слышу"
        case .undo: "Отправлю"
        case .sending: "Отправляю"
        case .working: "Работает"
        case .speaking: "Говорю"
        case .interrupted: "Перебили?"
        case .paused: "Пауза"
        case .error: "Ошибка"
        }
    }

    public var micOpen: Bool {
        switch self {
        case .listening, .hearing, .undo, .sending, .working, .speaking, .interrupted: true
        case .off, .loading, .asleep, .paused, .error: false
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
    public static let words = "Микрофон открыт, пока голос не спит, но с Mac уходит только речь."
}
