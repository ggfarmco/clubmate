import Foundation

public struct VoicePointer: Encodable, Sendable, Equatable {
    public struct Selection: Encodable, Sendable, Equatable {
        public let session: String?
        public let task: Int?
        public let file: String?
        public let line: Int?

        public init(session: String? = nil, task: Int? = nil, file: String? = nil, line: Int? = nil) {
            self.session = session
            self.task = task
            self.file = file
            self.line = line
        }
    }

    /// The page that is open on the device that speaks.
    public struct Page: Encodable, Sendable, Equatable {
        public let route: String
        public let params: [String: String]

        public init(route: String, params: [String: String] = [:]) {
            self.route = route
            self.params = params
        }
    }

    public let device: String
    public let section: String
    public let page: Page?
    public let selection: Selection?

    public init(device: String = "mac", section: String, page: Page? = nil, selection: Selection? = nil) {
        self.device = device
        self.section = section
        self.page = page
        self.selection = selection
    }
}

public enum Dictation {
    public static let mode = "dictation"

    public static func piece(_ dictated: String, after left: Character?, before right: Character?) -> String {
        let lead = left.map { !$0.isWhitespace } == true ? " " : ""
        let tail = right.map { !$0.isWhitespace } == true ? " " : ""
        return lead + dictated + tail
    }

    public static func insert(_ dictated: String, into text: String, at caret: Int?) -> (text: String, caret: Int) {
        var text = text
        let at = caret.map { text.index(text.startIndex, offsetBy: min(max($0, 0), text.count)) } ?? text.endIndex
        let piece = piece(dictated, after: text[..<at].last, before: text[at...].first)
        let offset = text.distance(from: text.startIndex, to: at)
        text.insert(contentsOf: piece, at: at)
        return (text, offset + piece.count)
    }
}

public struct VoiceState: Decodable, Sendable, Equatable {
    public enum Phase: String, FallbackEnum {
        case loading, listening, sending, thinking, confirm, done, error, cancelled, other

        public static let fallback = Self.other

        public var capturing: Bool { self == .loading || self == .listening }
        public var finished: Bool { self == .done || self == .error || self == .cancelled }
    }

    public struct Confirm: Decodable, Sendable, Equatable {
        public let id: Int?
        public let title: String
        public let command: String
        public let args: JSONValue?

        public var line: String {
            guard case .object(let fields)? = args, !fields.isEmpty else { return command }
            return ([command] + fields.keys.sorted().map { "\(Self.key($0))=\(Self.text(fields[$0] ?? .null))" }).joined(separator: " ")
        }

        private static func key(_ name: String) -> String {
            let plain = !name.isEmpty && name.unicodeScalars.allSatisfy { $0.isASCII && (CharacterSet.alphanumerics.contains($0) || "_.-".unicodeScalars.contains($0)) }
            return plain ? name : text(.string(name))
        }

        private static func text(_ value: JSONValue) -> String {
            switch value {
            case .bool(let flag): String(flag)
            case .number(let number): Int(exactly: number).map(String.init) ?? String(number)
            default: (try? encoder.encode(value)).map { String(decoding: $0, as: UTF8.self) } ?? ""
            }
        }

        private static var encoder: JSONEncoder {
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
            return encoder
        }
    }

    public let utterance: String
    public let mode: String?
    public let phase: Phase
    public let partial: String?
    public let heard: String?
    public let text: String?
    public let sendAt: String?
    public let plan: String?
    public let result: String?
    public let error: String?
    public let confirm: Confirm?
    public let session: String?
    public let send: Bool?
    public let rev: Int

    public var dictation: Bool { mode == Dictation.mode }
    public var sendsDictation: Bool { dictation && send == true }

    public var sendDate: Date? {
        guard let sendAt else { return nil }
        return (try? Date(sendAt, strategy: Date.ISO8601FormatStyle(includingFractionalSeconds: true)))
            ?? (try? Date(sendAt, strategy: .iso8601))
    }
}

public enum VoiceAudio {
    public static let chunkBytes = 10_240
    public static let maxCallBytes = 65_536
    public static let sampleRate = 16_000
    public static let pcmFormat = "pcm"
    public static let opusFormat = "opus"
    public static let clientGate = "client"
    public static let opusBitRate = 24_000
    public static let opusFrameSamples = 320

    public static func level(_ pcm: Data) -> Double {
        let samples = pcm.count / 2
        guard samples > 0 else { return 0 }
        let sum = pcm.withUnsafeBytes { raw in
            raw.bindMemory(to: Int16.self).reduce(0.0) { total, sample in
                let value = Double(Int16(littleEndian: sample)) / Double(Int16.max)
                return total + value * value
            }
        }
        let rms = (sum / Double(samples)).squareRoot()
        guard rms > 0 else { return 0 }
        return min(1, max(0, (20 * log10(rms) + 50) / 50))
    }
}

public struct VoiceConversation: Decodable, Sendable, Equatable {
    public static let mode = "conversation"

    public enum Phase: String, FallbackEnum {
        case off, loading, waiting, speaking, listening, sending, asleep

        public static let fallback = Self.waiting
    }

    public enum End: String, FallbackEnum {
        case key, auto, limit, other

        public static let fallback = Self.other
    }

    public enum Owner: String, FallbackEnum {
        case mac, phone

        public static let fallback = Self.mac
    }

    public struct Speech: Decodable, Sendable, Equatable {
        public let id: String
        public let text: String
    }

    public let session: String?
    public let workspace: String?
    public let title: String?
    public let phase: Phase
    public let speech: Speech?
    public let utterance: String?
    public let error: String?
    public let chime: Int
    public let rev: Int
    public let paused: Bool
    public let sendAt: String?
    public let turn: Int
    public let end: End?
    public let mic: Bool?
    public let hold: Bool
    public let working: Bool
    public let barge: Bool
    public let sent: Int
    public let said: String?
    public let asleepWhy: String?
    public let confirm: String?
    public let input: String
    public let microphone: String
    public let route: String?
    public let firstRun: Bool
    public let owner: Owner
    public let ownerDevice: String?
    public let muted: Bool
    public let quiet: Bool
    public let callQuiet: Bool
    public let undoMs: Int?
    public let cancelEcho: Bool
    public let speakerBarge: Bool
    public let loading: Loading?

    public struct Loading: Codable, Equatable, Sendable {
        public let got: Int64
        public let total: Int64
        public let left: Int?

        public var fraction: Double { total > 0 ? min(1, Double(got) / Double(total)) : 0 }

        public var line: String {
            let size = String(format: "%.1f of %.1f GB", Double(got) / 1e9, Double(total) / 1e9)
            guard let left, left > 0 else { return size }
            return left < 60 ? "\(size) · under a minute left" : "\(size) · about \((left + 59) / 60) min left"
        }
    }

    public var on: Bool { phase != .off }

    public var speakerBargeOff: Bool { owner == .mac && route == "speaker" && input == "mac" && !speakerBarge }

    public var onPhone: Bool { on && owner == .phone }

    public var listens: Bool { mic ?? (phase == .listening) }

    public var keepsMic: Bool { mic ?? (phase == .listening || undoWindow) }

    public var confirmsCancel: Bool { confirm == "cancel" }

    public static let cancelQuestion = "Stop the agent? Say “yes”"

    public var undoWindow: Bool { phase == .sending && sendAt != nil }

    public var undoSeconds: Double {
        undoMs.flatMap { $0 > 0 ? Double($0) / 1000 : nil } ?? 1.5
    }

    public var sendDate: Date? {
        guard let sendAt else { return nil }
        return (try? Date(sendAt, strategy: Date.ISO8601FormatStyle(includingFractionalSeconds: true)))
            ?? (try? Date(sendAt, strategy: .iso8601))
    }

    enum CodingKeys: String, CodingKey {
        case session, workspace, title, phase, speech, utterance, error, chime, rev, paused, sendAt, turn, end
        case mic, hold, working, barge, sent, said, asleepWhy, confirm, input, microphone, route, firstRun, owner, ownerDevice, muted, quiet, callQuiet, undoMs, cancelEcho, speakerBarge, loading
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        session = try container.decodeIfPresent(String.self, forKey: .session)
        workspace = try container.decodeIfPresent(String.self, forKey: .workspace)
        title = try container.decodeIfPresent(String.self, forKey: .title)
        phase = try container.decodeIfPresent(Phase.self, forKey: .phase) ?? .off
        speech = try container.decodeIfPresent(Speech.self, forKey: .speech)
        utterance = try container.decodeIfPresent(String.self, forKey: .utterance)
        error = try container.decodeIfPresent(String.self, forKey: .error)
        chime = try container.decodeIfPresent(Int.self, forKey: .chime) ?? 0
        rev = try container.decodeIfPresent(Int.self, forKey: .rev) ?? 0
        paused = try container.decodeIfPresent(Bool.self, forKey: .paused) ?? false
        sendAt = try container.decodeIfPresent(String.self, forKey: .sendAt)
        turn = try container.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        end = try container.decodeIfPresent(End.self, forKey: .end)
        mic = try container.decodeIfPresent(Bool.self, forKey: .mic)
        hold = try container.decodeIfPresent(Bool.self, forKey: .hold) ?? false
        working = try container.decodeIfPresent(Bool.self, forKey: .working) ?? false
        barge = try container.decodeIfPresent(Bool.self, forKey: .barge) ?? false
        sent = try container.decodeIfPresent(Int.self, forKey: .sent) ?? 0
        said = try container.decodeIfPresent(String.self, forKey: .said)
        asleepWhy = try container.decodeIfPresent(String.self, forKey: .asleepWhy)
        confirm = try container.decodeIfPresent(String.self, forKey: .confirm)
        input = try container.decodeIfPresent(String.self, forKey: .input).flatMap { $0.isEmpty ? nil : $0 } ?? "mac"
        microphone = try container.decodeIfPresent(String.self, forKey: .microphone) ?? ""
        route = try container.decodeIfPresent(String.self, forKey: .route)
        firstRun = try container.decodeIfPresent(Bool.self, forKey: .firstRun) ?? false
        owner = try container.decodeIfPresent(Owner.self, forKey: .owner) ?? .mac
        ownerDevice = try container.decodeIfPresent(String.self, forKey: .ownerDevice)
        muted = try container.decodeIfPresent(Bool.self, forKey: .muted) ?? false
        quiet = try container.decodeIfPresent(Bool.self, forKey: .quiet) ?? false
        callQuiet = try container.decodeIfPresent(Bool.self, forKey: .callQuiet) ?? false
        undoMs = try container.decodeIfPresent(Int.self, forKey: .undoMs)
        cancelEcho = try container.decodeIfPresent(Bool.self, forKey: .cancelEcho) ?? false
        speakerBarge = try container.decodeIfPresent(Bool.self, forKey: .speakerBarge) ?? false
        loading = try container.decodeIfPresent(Loading.self, forKey: .loading)
    }
}

public enum VoiceSpeechAudio {
    public static let sampleRate = 24_000
}

public enum VoiceSound: Sendable, Equatable {
    case sent, replyReady, asleep, error

    public var file: String {
        switch self {
        case .sent: "voice-sent"
        case .replyReady: "voice-ready"
        case .asleep: "voice-asleep"
        case .error: "voice-error"
        }
    }
}

@MainActor
public protocol VoiceStatus: AnyObject {
    var state: VoiceState? { get }
    var partial: String { get }
    var active: Bool { get }
    var failure: String? { get }
    var levels: [Double] { get }
    var dictating: Bool { get }
}

public extension VoiceStatus {
    var title: String {
        dictating ? "Dictation" : "Voice"
    }

    var phase: VoiceState.Phase? {
        if failure != nil { return .error }
        if let state { return state.phase }
        return active ? .listening : nil
    }

    var error: String? {
        failure ?? state?.error
    }

    var heard: String {
        state?.heard ?? partial
    }

    var level: Double {
        levels.last ?? 0
    }
}
