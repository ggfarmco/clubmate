import Foundation

import ClubmateProtocol

public struct Elicitation: Sendable, Equatable {
    public struct Labels: Decodable, Sendable, Equatable {
        public var other = "Other…"
        public var answer = "Your answer"
        public var send = "Send"
        public var skip = "Skip"
        public var next = "Next"
        public var back = "Back"
        public var skipped = "Skipped"
        public var cancelled = "Cancelled"
        public var answered = "Answered"

        enum CodingKeys: String, CodingKey {
            case other, answer, send, skip, next, back, skipped, cancelled, answered
        }

        public init() {}

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            let english = Labels()
            other = try c.decodeIfPresent(String.self, forKey: .other) ?? english.other
            answer = try c.decodeIfPresent(String.self, forKey: .answer) ?? english.answer
            send = try c.decodeIfPresent(String.self, forKey: .send) ?? english.send
            skip = try c.decodeIfPresent(String.self, forKey: .skip) ?? english.skip
            next = try c.decodeIfPresent(String.self, forKey: .next) ?? english.next
            back = try c.decodeIfPresent(String.self, forKey: .back) ?? english.back
            skipped = try c.decodeIfPresent(String.self, forKey: .skipped) ?? english.skipped
            cancelled = try c.decodeIfPresent(String.self, forKey: .cancelled) ?? english.cancelled
            answered = try c.decodeIfPresent(String.self, forKey: .answered) ?? english.answered
        }
    }

    public struct Request: Decodable, Sendable, Equatable {
        public var mode = ""
        public var message = ""
        public var url: String?
        public var fields: [Field] = []
        public var needsAnswer = false
        public var labels = Labels()
        public var askDoc: AskDocAction?

        enum CodingKeys: String, CodingKey {
            case mode, message, url, fields, needsAnswer, labels, askDoc
        }

        init() {}

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
            message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
            url = try c.decodeIfPresent(String.self, forKey: .url)
            fields = (try? c.decodeIfPresent([Field].self, forKey: .fields)) ?? []
            needsAnswer = try c.decodeIfPresent(Bool.self, forKey: .needsAnswer) ?? false
            labels = (try? c.decodeIfPresent(Labels.self, forKey: .labels)) ?? Labels()
            askDoc = (try? c.decodeIfPresent(AskDocAction.self, forKey: .askDoc)).flatMap { $0 }
        }
    }

    public struct AskDocAction: Decodable, Sendable, Equatable {
        public static let action = "askdoc"
        static let titleToken = "{title}"

        public let id: String
        public let label: String
        public let glyph: String
        public let key: String
        public let help: String
        public let helpAnswered: String
        public let helpAnsweredMany: String

        enum CodingKeys: String, CodingKey {
            case id, label, glyph, key, help, helpAnswered, helpAnsweredMany
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            id = try c.decodeIfPresent(String.self, forKey: .id) ?? Self.action
            label = try c.decode(String.self, forKey: .label)
            glyph = (try? c.decodeIfPresent(String.self, forKey: .glyph)).flatMap { $0 } ?? "doc.text"
            key = (try? c.decodeIfPresent(String.self, forKey: .key)).flatMap { $0 } ?? ""
            help = (try? c.decodeIfPresent(String.self, forKey: .help)).flatMap { $0 } ?? ""
            helpAnswered = (try? c.decodeIfPresent(String.self, forKey: .helpAnswered)).flatMap { $0 } ?? ""
            helpAnsweredMany = (try? c.decodeIfPresent(String.self, forKey: .helpAnsweredMany)).flatMap { $0 } ?? ""
        }

        public func answeredLine(_ titles: [String]) -> String? {
            let template = titles.count > 1 ? helpAnsweredMany : helpAnswered
            guard !titles.isEmpty, !template.isEmpty else { return nil }
            return template.replacingOccurrences(of: Self.titleToken, with: titles.joined(separator: ", "))
        }

        public func hint(_ titles: [String]) -> String {
            [help, answeredLine(titles)].compactMap { $0?.isEmpty == false ? $0 : nil }.joined(separator: "\n")
        }
    }

    public struct AskedDoc: Decodable, Sendable, Equatable {
        public enum State: String, Sendable {
            case writing
            case doc
            case nodoc
            case here
            case closed
        }

        public static let askAgainAction = "askagain"
        public static let answerHereAction = "answerhere"

        public let line: String
        public let state: State
        public let answered: Int
        public let waiting: String?
        public let since: Date?
        public let missing: String?
        public let askAgain: String?
        public let answerHere: String?

        enum CodingKeys: String, CodingKey {
            case line, state, answered, waiting, since, missing, askAgain, answerHere
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            line = try c.decode(String.self, forKey: .line)
            state = (try? c.decodeIfPresent(String.self, forKey: .state)).flatMap { $0 }.flatMap(State.init(rawValue:)) ?? .closed
            answered = (try? c.decodeIfPresent(Int.self, forKey: .answered)).flatMap { $0 } ?? 0
            waiting = (try? c.decodeIfPresent(String.self, forKey: .waiting)).flatMap { $0 }
            since = (try? c.decodeIfPresent(Double.self, forKey: .since)).flatMap { $0 }.map { Date(timeIntervalSince1970: $0 / 1000) }
            missing = (try? c.decodeIfPresent(String.self, forKey: .missing)).flatMap { $0 }
            askAgain = (try? c.decodeIfPresent(String.self, forKey: .askAgain)).flatMap { $0 }
            answerHere = (try? c.decodeIfPresent(String.self, forKey: .answerHere)).flatMap { $0 }
        }

        public var pending: String? {
            switch state {
            case .writing, .here: waiting
            case .nodoc: missing
            case .doc, .closed: nil
            }
        }

        public static func clock(_ elapsed: TimeInterval) -> String {
            let seconds = max(0, Int(elapsed))
            return seconds >= 3600 ? String(format: "%d:%02d:%02d", seconds / 3600, seconds / 60 % 60, seconds % 60) : String(format: "%d:%02d", seconds / 60, seconds % 60)
        }
    }

    public struct Field: Decodable, Sendable, Equatable, Identifiable {
        public let key: String
        public let type: String
        public let title: String
        public let description: String
        public let required: Bool
        public let options: [Option]

        public var id: String { key }
        public var label: String { title.isEmpty ? key : title }

        enum CodingKeys: String, CodingKey {
            case key, type, title, description, required, options
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            key = try c.decode(String.self, forKey: .key)
            type = try c.decodeIfPresent(String.self, forKey: .type) ?? "text"
            title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
            description = try c.decodeIfPresent(String.self, forKey: .description) ?? ""
            required = try c.decodeIfPresent(Bool.self, forKey: .required) ?? false
            options = try c.decodeIfPresent([Option].self, forKey: .options) ?? []
        }
    }

    public struct Option: Decodable, Sendable, Equatable, Identifiable {
        public let value: String
        public let label: String
        public let description: String?

        public var id: String { value }
    }

    public struct Question: Sendable, Equatable, Identifiable {
        public let field: Field
        public let other: Field?

        public var id: String { field.key }
    }

    public struct Response: Decodable, Sendable, Equatable {
        public let action: String
        public let content: [String: JSONValue]?
    }

    public struct Answer: Sendable, Equatable {
        public let key: String
        public let value: String

        public init(key: String, value: String) {
            self.key = key
            self.value = value
        }
    }

    public let id: String
    public let request: Request
    public let response: Response?
    public let completed: Bool
    public var docs: [DocCard] = []
    public var askedDoc: AskedDoc?

    public var isURL: Bool { request.mode == "url" }

    public var questions: [Question] { Self.questions(request.fields) }

    public var singleChoice: Field? {
        guard let only = questions.first, questions.count == 1, only.field.type == "choice" else { return nil }
        return only.field
    }

    public func askDocAnswers(_ draft: ElicitationDraft, composer: String) -> [Answer] {
        var answers = draft.answers(request.fields)
        let text = composer.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, questions.indices.contains(min(draft.page, questions.count - 1)) else { return answers }
        let current = questions[min(draft.page, questions.count - 1)]
        let key = current.other?.key ?? current.field.key + "_custom"
        answers.removeAll { $0.key == key }
        answers.append(Answer(key: key, value: text))
        return answers
    }

    public func answeredTitles(_ answers: [Answer]) -> [String] {
        let keys = Set(answers.map(\.key))
        return questions.filter { keys.contains($0.field.key) || $0.other.map { keys.contains($0.key) } == true }.map(\.field.label)
    }

    public func canSend(_ draft: ElicitationDraft) -> Bool {
        !request.needsAnswer || !draft.answers(request.fields).isEmpty
    }

    static func questions(_ fields: [Field]) -> [Question] {
        let questions = fields.map { field in
            let takesOther = field.type == "choice" || field.type == "multi"
            return Question(field: field, other: takesOther ? fields.first { $0.key == field.key + "_custom" && $0.type == "text" } : nil)
        }
        let others = Set(questions.compactMap(\.other?.key))
        return questions.filter { !others.contains($0.field.key) }
    }

    public var answer: String? {
        guard let response else { return nil }
        switch response.action {
        case "decline": return isURL ? "Declined" : request.labels.skipped
        case "accept" where isURL: return completed ? "Done" : "Opened in the browser"
        case "accept":
            let parts = request.fields.compactMap { field -> String? in
                guard let value = response.content?[field.key] else { return nil }
                return Self.text(field, value)
            }
            return parts.isEmpty ? request.labels.answered : parts.joined(separator: " · ")
        default: return request.labels.cancelled
        }
    }

    private static func text(_ field: Field, _ value: JSONValue) -> String? {
        let label: (String) -> String = { raw in field.options.first { $0.value == raw }?.label ?? raw }
        if let list = value.arrayValue {
            let labels = list.compactMap(\.stringValue).map(label)
            return labels.isEmpty ? nil : labels.joined(separator: ", ")
        }
        if let string = value.stringValue {
            return string.isEmpty ? nil : label(string)
        }
        if case .bool(let on) = value {
            return on ? field.label : nil
        }
        if case .number(let number) = value {
            return "\(field.label): \(number.formatted())"
        }
        return nil
    }
}

public struct ElicitationDraft: Sendable, Equatable {
    public var picks: [String: Set<String>] = [:]
    public var texts: [String: String] = [:]
    public var toggles: [String: Bool] = [:]
    public var opened: Set<String> = []
    public var page = 0

    public init() {}

    public var isEmpty: Bool {
        picks.isEmpty && texts.isEmpty && toggles.isEmpty && opened.isEmpty && page == 0
    }

    public mutating func toggle(_ field: Elicitation.Field, _ option: Elicitation.Option) {
        var set = picks[field.key, default: []]
        if set.contains(option.value) {
            set.remove(option.value)
        } else if field.type == "choice" {
            set = [option.value]
        } else {
            set.insert(option.value)
        }
        picks[field.key] = set.isEmpty ? nil : set
    }

    public mutating func toggleOther(_ other: Elicitation.Field) {
        opened.formSymmetricDifference([other.key])
    }

    public func answers(_ fields: [Elicitation.Field]) -> [Elicitation.Answer] {
        let others = Set(Elicitation.questions(fields).compactMap(\.other?.key))
        return fields.flatMap { field -> [Elicitation.Answer] in
            switch field.type {
            case "choice", "multi":
                return field.options.filter { picks[field.key, default: []].contains($0.value) }.map { Elicitation.Answer(key: field.key, value: $0.value) }
            case "boolean":
                return toggles[field.key].map { [Elicitation.Answer(key: field.key, value: $0 ? "true" : "false")] } ?? []
            default:
                let text = texts[field.key] ?? ""
                let closed = others.contains(field.key) && !opened.contains(field.key)
                return closed || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? [] : [Elicitation.Answer(key: field.key, value: text)]
            }
        }
    }

    public func answers(_ fields: [Elicitation.Field], picking option: Elicitation.Option, in field: Elicitation.Field) -> [Elicitation.Answer] {
        var draft = self
        draft.picks[field.key] = [option.value]
        return draft.answers(fields)
    }
}
