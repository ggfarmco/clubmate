import Foundation

import ClubmateProtocol

public struct ToolCall: Sendable, Equatable {
    public struct FileDiff: Sendable, Equatable {
        public let path: String
        public let oldText: String?
        public let newText: String

        public var fileName: String {
            path.split(separator: "/").last.map(String.init) ?? path
        }

        public var lines: [DiffLine] {
            LineDiff.lines(old: oldText ?? "", new: newText)
        }
    }

    public let id: String
    public let title: String
    public let kind: ToolKind
    public let status: ToolStatus
    public let diffs: [FileDiff]
    public let output: String
    public let paths: [String]
    public let command: String?
    public let intent: String?
    public let stoppable: Bool
    public let at: Date?
    public let doc: String?
    public let hidden: Bool
    public let summary: ToolSummary?
    public let gate: CallBlock?
    public let held: [ToolCall]
    public let group: String?

    public init(id: String, fields: JSONValue, stoppable: Bool = false, at: Date? = nil, doc: String? = nil, hidden: Bool = false, summary: ToolSummary? = nil, gate: CallBlock? = nil, held: [ToolCall] = [], group: String? = nil) {
        self.id = id
        self.group = group
        self.gate = gate
        self.held = held
        self.stoppable = stoppable
        self.at = at
        self.doc = doc
        self.hidden = hidden
        self.summary = summary
        title = fields["title"]?.stringValue ?? ""
        kind = ToolKind(fields["kind"]?.stringValue)
        status = fields["status"]?.stringValue.flatMap { $0.isEmpty ? nil : ToolStatus($0) } ?? .pending
        let content = fields["content"]?.arrayValue ?? []
        diffs = content.compactMap { item in
            guard item["type"]?.stringValue == "diff", let path = item["path"]?.stringValue else { return nil }
            return FileDiff(path: path, oldText: item["oldText"]?.stringValue, newText: item["newText"]?.stringValue ?? "")
        }
        output = content.compactMap { $0["type"]?.stringValue == "content" ? $0["content"]?["text"]?.stringValue : nil }.joined(separator: "\n")
        paths = (fields["locations"]?.arrayValue ?? []).compactMap { $0["path"]?.stringValue }
        command = fields["rawInput"]?["command"]?.stringValue
        intent = fields["rawInput"]?["description"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
    }

    public var displayTitle: String {
        let plain = title.replacingOccurrences(of: "`", with: "")
        if kind.touchesFiles || kind == .read, let path = diffs.first?.path ?? summary?.diffs.first?.path ?? paths.first, plain.contains(path) {
            return plain.replacingOccurrences(of: path, with: path.split(separator: "/").last.map(String.init) ?? path)
        }
        return plain.isEmpty ? kind.rawValue.capitalized : plain
    }

    public func runningLine(now: Date) -> String {
        let state = SessionState.running.label
        guard let at else { return state }
        return state + " · " + ShortAge.since(at, now: now)
    }

    public var changes: (added: Int, removed: Int) {
        if let summary { return summary.diffs.reduce((0, 0)) { ($0.0 + $1.added, $0.1 + $1.removed) } }
        let lines = diffs.flatMap(\.lines)
        return (lines.filter { $0.kind == .added }.count, lines.filter { $0.kind == .removed }.count)
    }

    public var isSlim: Bool {
        summary != nil
    }

    public var hasDiffs: Bool {
        !diffs.isEmpty || summary?.diffs.isEmpty == false
    }

    public var hasDetails: Bool {
        hasDiffs || !output.isEmpty || command != nil || summary?.output == true
    }

    public var countsFailed: Bool {
        status == .failed && gate == nil
    }

    public var isHeldBlock: Bool {
        gate?.title?.isEmpty == false
    }
}

public struct CallBlock: Decodable, Sendable, Equatable {
    public struct Line: Decodable, Sendable, Equatable {
        public let text: String
        public let state: String?
        public let round: Int
        public let review: String?

        enum CodingKeys: String, CodingKey {
            case text, state, round, review
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            text = (try? c.decodeIfPresent(String.self, forKey: .text)) ?? ""
            state = try? c.decodeIfPresent(String.self, forKey: .state)
            round = (try? c.decodeIfPresent(Int.self, forKey: .round)) ?? 0
            review = try? c.decodeIfPresent(String.self, forKey: .review)
        }
    }

    public struct Held: Decodable, Sendable, Equatable {
        public let title: String
        public let rest: String?
        public let session: String?

        enum CodingKeys: String, CodingKey {
            case title, rest, session
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            title = (try? c.decodeIfPresent(String.self, forKey: .title)) ?? ""
            rest = try? c.decodeIfPresent(String.self, forKey: .rest)
            session = try? c.decodeIfPresent(String.self, forKey: .session)
        }

        public var text: String {
            (["Held by " + title] + [rest].compactMap { $0?.nilIfEmpty }).joined(separator: " · ")
        }
    }

    public let state: String
    public let word: String?
    public let tone: String?
    public let title: String?
    public let caption: String?
    public let tool: String?
    public let input: String?
    public let lines: [Line]
    public let note: String?
    public let icon: String?
    public let line: String?
    public let held: Held?
    public let wait: String?

    enum CodingKeys: String, CodingKey {
        case state, word, tone, title, caption, tool, input, lines, note, icon, line, held, wait
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        state = (try? c.decodeIfPresent(String.self, forKey: .state)) ?? ""
        word = try? c.decodeIfPresent(String.self, forKey: .word)
        tone = try? c.decodeIfPresent(String.self, forKey: .tone)
        title = try? c.decodeIfPresent(String.self, forKey: .title)
        caption = try? c.decodeIfPresent(String.self, forKey: .caption)
        tool = try? c.decodeIfPresent(String.self, forKey: .tool)
        input = try? c.decodeIfPresent(String.self, forKey: .input)
        lines = (try? c.decodeIfPresent([Line].self, forKey: .lines)) ?? []
        note = try? c.decodeIfPresent(String.self, forKey: .note)
        icon = try? c.decodeIfPresent(String.self, forKey: .icon)
        line = try? c.decodeIfPresent(String.self, forKey: .line)
        held = try? c.decodeIfPresent(Held.self, forKey: .held)
        wait = try? c.decodeIfPresent(String.self, forKey: .wait)
    }

    public var neutral: Bool {
        tone == "neutral"
    }
}

public struct GateMessage: Decodable, Sendable, Equatable {
    public struct Group: Decodable, Sendable, Equatable {
        public let title: String
        public let findings: [String]
        public let deferred: [String]

        enum CodingKeys: String, CodingKey {
            case title, head, findings, deferred
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            title = (try? c.decodeIfPresent(String.self, forKey: .title)).flatMap(\.nilIfEmpty) ?? (try? c.decodeIfPresent(String.self, forKey: .head)) ?? ""
            findings = (try? c.decodeIfPresent([String].self, forKey: .findings)) ?? []
            deferred = (try? c.decodeIfPresent([String].self, forKey: .deferred)) ?? []
        }
    }

    public let groups: [Group]
    public let tail: String
    public let call: String
    public let titleTone: String?

    enum CodingKeys: String, CodingKey {
        case groups, tail, call, titleTone
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        groups = (try? c.decodeIfPresent([Group].self, forKey: .groups)) ?? []
        tail = (try? c.decodeIfPresent(String.self, forKey: .tail)) ?? ""
        call = (try? c.decodeIfPresent(String.self, forKey: .call)) ?? ""
        titleTone = try? c.decodeIfPresent(String.self, forKey: .titleTone)
    }

    public var captionTitle: Bool {
        titleTone == "caption"
    }
}

public struct ToolSummary: Decodable, Sendable, Equatable {
    public struct Diff: Decodable, Sendable, Equatable {
        public let path: String
        public let added: Int
        public let removed: Int
    }

    public let diffs: [Diff]
    public let output: Bool

    enum CodingKeys: String, CodingKey {
        case diffs, output
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        diffs = (try? c.decodeIfPresent([Diff].self, forKey: .diffs)) ?? []
        output = (try? c.decodeIfPresent(Bool.self, forKey: .output)) ?? false
    }
}

public struct PlanItem: Sendable, Equatable {
    public let content: String
    public let status: PlanStatus
    public let priority: String

    public init(_ value: JSONValue) {
        content = value["content"]?.stringValue ?? ""
        status = PlanStatus(value["status"]?.stringValue)
        priority = value["priority"]?.stringValue ?? ""
    }
}

public struct Compaction: Sendable, Equatable {
    public let status: String
    public let summary: String
    public let error: String

    public var title: String {
        switch status {
        case "in_progress": "Compacting context…"
        case "failed": "Context compaction failed"
        case "cancelled": "Context compaction cancelled"
        default: "Context compacted"
        }
    }
}
