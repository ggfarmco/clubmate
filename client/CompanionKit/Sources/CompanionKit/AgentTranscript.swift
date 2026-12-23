import Foundation

import ClubmateProtocol

public struct AgentTranscript: Codable, Sendable, Equatable {
    public let session: AgentSession
    public let modes: [AgentMode]
    public let configOptions: [AgentConfigOption]
    public let advisor: String
    public let usage: AgentUsage?
    public let turns: [AgentTurn]
    public let entries: [TranscriptEntry]
    public let cursor: String?
    public let delta: Bool
    public let request: RequestCard?
    public let repos: ReposCard?
    public let prefills: [AsidePrefill]
    public let optionAsides: [OptionAside]
    public let pinned: PinnedQuestion?
    public let asidePanel: AsidePanel?
    let header: [String: JSONValue]

    enum CodingKeys: String, CodingKey {
        case session, modes, configOptions, advisor, usage, turns, entries, cursor, delta, request, repos, prefills, optionAsides, pinned, asidePanel
    }

    static let headerRevKey = "headerRev"
    private static let keptKey = "kept"

    private struct Key: CodingKey {
        let stringValue: String
        var intValue: Int? { nil }

        init(stringValue: String) {
            self.stringValue = stringValue
        }

        init?(intValue: Int) {
            nil
        }
    }

    init(
        session: AgentSession, modes: [AgentMode], configOptions: [AgentConfigOption], advisor: String, usage: AgentUsage?, turns: [AgentTurn], entries: [TranscriptEntry], cursor: String? = nil, request: RequestCard? = nil, repos: ReposCard? = nil,
        prefills: [AsidePrefill] = [], optionAsides: [OptionAside] = [], pinned: PinnedQuestion? = nil, asidePanel: AsidePanel? = nil, header: [String: JSONValue] = [:]
    ) {
        self.session = session
        self.modes = modes
        self.configOptions = configOptions
        self.advisor = advisor
        self.usage = usage
        self.turns = turns
        self.entries = entries
        self.cursor = cursor
        delta = false
        self.request = request
        self.repos = repos
        self.prefills = prefills
        self.optionAsides = optionAsides
        self.pinned = pinned
        self.asidePanel = asidePanel
        self.header = header
    }

    public var lastTurn: Int {
        entries.map(\.turn).max() ?? 0
    }

    public func merging(_ newer: AgentTranscript, fromTurn: Int) -> AgentTranscript {
        AgentTranscript(
            session: newer.session, modes: newer.modes, configOptions: newer.configOptions, advisor: newer.advisor, usage: newer.usage, turns: newer.turns,
            entries: entries.filter { $0.turn < fromTurn } + newer.entries, cursor: newer.cursor, request: newer.request, repos: newer.repos,
            prefills: newer.prefills, optionAsides: newer.optionAsides, pinned: newer.pinned, asidePanel: newer.asidePanel, header: newer.header
        )
    }

    var headerRev: String? {
        header[Self.headerRevKey]?.stringValue
    }

    public var chip: [ComposerChipPart] {
        header["chip"]?.arrayValue?.compactMap(ComposerChipPart.init) ?? []
    }

    public var pickers: [SDUIPicker] {
        header["pickers"]?.arrayValue?.compactMap(SDUIPicker.init) ?? []
    }

    public var askBar: AskBar? {
        header["askBar"].flatMap { try? $0.decode(AskBar.self) }
    }

    public var askDock: AskDock? {
        header["askDock"].flatMap { try? $0.decode(AskDock.self) }
    }

    public var askComposer: AskComposer? {
        header["askComposer"].flatMap { try? $0.decode(AskComposer.self) }
    }

    public var askDraft: AskDraft? {
        header["askDraft"].flatMap { try? $0.decode(AskDraft.self) }.flatMap { $0.id.isEmpty || $0.text.isEmpty ? nil : $0 }
    }

    public var askNotice: AskNotice? {
        header["askNotice"].flatMap { try? $0.decode(AskNotice.self) }.flatMap { $0.id.isEmpty || $0.text.isEmpty ? nil : $0 }
    }

    public var result: SessionResult? {
        header["result"].flatMap { try? $0.decode(SessionResult.self) }
    }

    public func merging(delta newer: AgentTranscript) -> AgentTranscript {
        let changed = Dictionary(newer.entries.map { ($0.id, $0) }, uniquingKeysWith: { $1 })
        let known = Set(entries.map(\.id))
        let kept = Set((newer.header[Self.keptKey]?.arrayValue ?? []).compactMap(\.stringValue))
        var header = newer.header
        header[Self.keptKey] = nil
        for key in kept {
            header[key] = self.header[key]
        }
        return AgentTranscript(
            session: newer.session, modes: kept.contains(CodingKeys.modes.rawValue) ? modes : newer.modes,
            configOptions: kept.contains(CodingKeys.configOptions.rawValue) ? configOptions : newer.configOptions, advisor: newer.advisor, usage: newer.usage,
            turns: kept.contains(CodingKeys.turns.rawValue) ? turns : newer.turns,
            entries: newer.entries.isEmpty ? entries : entries.map { changed[$0.id] ?? $0 } + newer.entries.filter { !known.contains($0.id) }, cursor: newer.cursor, request: newer.request, repos: newer.repos,
            prefills: newer.prefills, optionAsides: newer.optionAsides, pinned: newer.pinned, asidePanel: newer.asidePanel, header: header
        )
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decode(AgentSession.self, forKey: .session)
        modes = (try? c.decodeIfPresent([AgentMode].self, forKey: .modes)) ?? []
        configOptions = (try? c.decodeIfPresent([AgentConfigOption].self, forKey: .configOptions)) ?? []
        advisor = (try? c.decodeIfPresent(String.self, forKey: .advisor)) ?? ""
        usage = try? c.decodeIfPresent(AgentUsage.self, forKey: .usage)
        turns = (try? c.decodeIfPresent([AgentTurn].self, forKey: .turns)) ?? []
        entries = (try c.decodeIfPresent([TranscriptEntry].self, forKey: .entries)) ?? []
        cursor = try? c.decodeIfPresent(String.self, forKey: .cursor)
        delta = (try? c.decodeIfPresent(Bool.self, forKey: .delta)) ?? false
        request = (try? c.decodeIfPresent(JSONValue.self, forKey: .request)).flatMap { $0 }.flatMap(RequestCard.init(node:))
        repos = (try? c.decodeIfPresent(JSONValue.self, forKey: .repos)).flatMap { $0 }.flatMap(ReposCard.init(node:))
        prefills = (try? c.decodeIfPresent([AsidePrefill].self, forKey: .prefills)) ?? []
        optionAsides = (try? c.decodeIfPresent([OptionAside].self, forKey: .optionAsides)) ?? []
        pinned = (try? c.decodeIfPresent(JSONValue.self, forKey: .pinned)).flatMap { $0 }.flatMap(PinnedQuestion.init(node:))
        asidePanel = try? c.decodeIfPresent(AsidePanel.self, forKey: .asidePanel)
        let all = try decoder.container(keyedBy: Key.self)
        var header: [String: JSONValue] = [:]
        for key in all.allKeys where key.stringValue != CodingKeys.entries.rawValue && key.stringValue != CodingKeys.delta.rawValue {
            header[key.stringValue] = try? all.decode(JSONValue.self, forKey: key)
        }
        self.header = header
    }

    public static func == (lhs: AgentTranscript, rhs: AgentTranscript) -> Bool {
        lhs.session == rhs.session && lhs.modes == rhs.modes && lhs.configOptions == rhs.configOptions && lhs.advisor == rhs.advisor && lhs.usage == rhs.usage && lhs.turns == rhs.turns && lhs.cursor == rhs.cursor && lhs.delta == rhs.delta && lhs.request == rhs.request && lhs.repos == rhs.repos && lhs.prefills == rhs.prefills && lhs.optionAsides == rhs.optionAsides && lhs.pinned == rhs.pinned && lhs.asidePanel == rhs.asidePanel && lhs.headerRev == rhs.headerRev && lhs.chip == rhs.chip && lhs.pickers == rhs.pickers && lhs.header["result"] == rhs.header["result"] && lhs.entries == rhs.entries
    }

    public func encode(to encoder: any Encoder) throws {
        var object = header
        object[CodingKeys.entries.rawValue] = .array(entries.map(\.raw))
        try JSONValue.object(object).encode(to: encoder)
    }
}

public struct TranscriptEntry: Decodable, Sendable, Equatable, Identifiable {
    public enum Content: Sendable, Equatable {
        case user(text: String, fromAgent: Bool, images: [Data], files: [String] = [])
        case voice(VoicePrompt)
        case gateMessage(GateMessage)
        case agent(String)
        case thought(String)
        case tool(ToolCall)
        case plan([PlanItem])
        case permission(PermissionRequest)
        case elicitation(Elicitation)
        case notice(Notice)
        case compaction(Compaction)
        case openItems(OpenItems)
        case askDoc(AskDocEntry)
        case offer(OfferEntry)
        case other(String)
    }

    public let id: String
    public let entryID: String
    public let turn: Int
    public let at: Date?
    public let since: Date?
    public let content: Content
    public let docLinks: [String: String]
    public let docCards: [DocCard]
    public let images: [ImageRef]
    public let imageLinks: [String: String]
    public let taskLinks: [String: String]
    public let cardLinks: [String: CardLink]
    public let open: Bool
    public let handoff: String?
    let raw: JSONValue

    enum CodingKeys: String, CodingKey {
        case kind, id, turn, at, since, answeredAt, text, content, tool, plan, toolCall, options, outcome, notice, afk, from, compaction, elicitation, response, completed, stoppable, doc, hidden, docLinks, docCards, images, imageLinks, taskLinks, cardLinks, open, handoff, card, voice, items, overflow, later, line, toolSummary, gate, heldCalls, gateMessage, questionDocs, askDoc, askedDoc, offer, toolGroup
    }

    static let outgoingPrefix = "outgoing/"
    static let askDocKind = "askdoc"

    init(outgoing text: String, images: [Data], files: [String] = [], entryID: String = UUID().uuidString) {
        self.entryID = entryID
        id = Self.outgoingPrefix + entryID
        turn = 0
        at = nil
        since = nil
        content = .user(text: text, fromAgent: false, images: images, files: files)
        docLinks = [:]
        docCards = []
        self.images = []
        imageLinks = [:]
        taskLinks = [:]
        cardLinks = [:]
        open = false
        handoff = nil
        raw = .null
    }

    public static func == (lhs: TranscriptEntry, rhs: TranscriptEntry) -> Bool {
        lhs.id == rhs.id && lhs.turn == rhs.turn && lhs.at == rhs.at && lhs.since == rhs.since && lhs.content == rhs.content && lhs.docLinks == rhs.docLinks && lhs.docCards == rhs.docCards && lhs.images == rhs.images && lhs.imageLinks == rhs.imageLinks && lhs.taskLinks == rhs.taskLinks && lhs.cardLinks == rhs.cardLinks && lhs.open == rhs.open && lhs.handoff == rhs.handoff
    }

    public var isOutgoing: Bool {
        id.hasPrefix(Self.outgoingPrefix)
    }

    var toolCall: ToolCall? {
        if case .tool(let call) = content { call } else { nil }
    }

    public init(from decoder: any Decoder) throws {
        raw = try JSONValue(from: decoder)
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let raw = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        entryID = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        id = raw + "/" + entryID
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        at = try? c.decodeIfPresent(Date.self, forKey: .at)
        since = try? c.decodeIfPresent(Date.self, forKey: .since)
        docLinks = (try? c.decodeIfPresent([String: String].self, forKey: .docLinks)) ?? [:]
        docCards = DocCard.list(try? c.decodeIfPresent(JSONValue.self, forKey: .docCards))
        images = ImageRef.list(try? c.decodeIfPresent(JSONValue.self, forKey: .images))
        imageLinks = (try? c.decodeIfPresent([String: String].self, forKey: .imageLinks)) ?? [:]
        taskLinks = (try? c.decodeIfPresent([String: String].self, forKey: .taskLinks)) ?? [:]
        cardLinks = (try? c.decodeIfPresent([String: CardLink].self, forKey: .cardLinks)) ?? [:]
        open = (try? c.decodeIfPresent(Bool.self, forKey: .open)) ?? false
        handoff = (try? c.decodeIfPresent(JSONValue.self, forKey: .handoff))?.flatMap { $0.objectValue.map { $0["to"]?.stringValue ?? "" } }
        let text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        if raw == Self.askDocKind {
            content = (try? c.decodeIfPresent(AskDocEntry.self, forKey: .askDoc)).flatMap { $0 }.map(Content.askDoc) ?? .other(raw)
            return
        }
        switch TranscriptEntryKind(raw) {
        case .user:
            if let voice = try? c.decodeIfPresent(VoicePrompt.Heard.self, forKey: .voice) {
                content = .voice(VoicePrompt(heard: voice.heard, utterance: voice.utterance, prompt: text))
                return
            }
            if let gate = try? c.decodeIfPresent(GateMessage.self, forKey: .gateMessage), !gate.groups.isEmpty {
                content = .gateMessage(gate)
                return
            }
            let blocks = (try? c.decodeIfPresent([JSONValue].self, forKey: .content)) ?? []
            let images = blocks.compactMap { $0["type"]?.stringValue == "image" ? Data(base64Encoded: $0["data"]?.stringValue ?? "") ?? Data() : nil }
            let files = blocks.compactMap { block -> String? in
                switch block["type"]?.stringValue {
                case "resource_link": block["name"]?.stringValue
                case "resource": block["resource"]?["uri"]?.stringValue.flatMap { $0.contains("#L") ? nil : URL(string: $0)?.lastPathComponent }
                default: nil
                }
            }
            content = .user(text: text, fromAgent: !(try c.decodeIfPresent(String.self, forKey: .from) ?? "").isEmpty, images: images, files: files)
        case .agent:
            content = .agent(text)
        case .thought:
            content = .thought(text)
        case .tool:
            content = .tool(ToolCall(id: entryID, fields: (try? c.decodeIfPresent(JSONValue.self, forKey: .tool)) ?? .null, stoppable: (try? c.decodeIfPresent(Bool.self, forKey: .stoppable)) ?? false, at: at, doc: try? c.decodeIfPresent(String.self, forKey: .doc), hidden: (try? c.decodeIfPresent(Bool.self, forKey: .hidden)) ?? false, summary: try? c.decodeIfPresent(ToolSummary.self, forKey: .toolSummary), gate: try? c.decodeIfPresent(CallBlock.self, forKey: .gate), held: ((try? c.decodeIfPresent([TranscriptEntry].self, forKey: .heldCalls)) ?? []).compactMap(\.toolCall), group: try? c.decodeIfPresent(String.self, forKey: .toolGroup)))
        case .plan:
            let plan = (try? c.decodeIfPresent(JSONValue.self, forKey: .plan)) ?? .null
            content = .plan((plan["entries"]?.arrayValue ?? []).map(PlanItem.init))
        case .permission:
            content = .permission(PermissionRequest(
                id: entryID,
                toolCall: ToolCall(id: entryID, fields: (try? c.decodeIfPresent(JSONValue.self, forKey: .toolCall)) ?? .null),
                options: PermissionOption.ordered((try? c.decodeIfPresent([PermissionOption].self, forKey: .options)) ?? []),
                outcome: try? c.decodeIfPresent(PermissionOutcome.self, forKey: .outcome),
                answeredAt: try? c.decodeIfPresent(Date.self, forKey: .answeredAt),
                card: try? c.decodeIfPresent(PermissionCardContent.self, forKey: .card)
            ))
        case .elicitation:
            content = .elicitation(Elicitation(
                id: entryID,
                request: (try? c.decodeIfPresent(Elicitation.Request.self, forKey: .elicitation)) ?? Elicitation.Request(),
                response: try? c.decodeIfPresent(Elicitation.Response.self, forKey: .response),
                completed: (try? c.decodeIfPresent(Bool.self, forKey: .completed)) ?? false,
                docs: DocCard.list(try? c.decodeIfPresent(JSONValue.self, forKey: .questionDocs)),
                askedDoc: (try? c.decodeIfPresent(Elicitation.AskedDoc.self, forKey: .askedDoc)).flatMap { $0 }
            ))
        case .notice:
            let notice = (try? c.decodeIfPresent(JSONValue.self, forKey: .notice)) ?? .null
            let afk = try? c.decodeIfPresent(Notice.AFK.self, forKey: .afk)
            content = .notice(Notice(title: notice["title"]?.stringValue ?? "", description: notice["description"]?.stringValue ?? "", path: notice["path"]?.stringValue, afk: afk))
        case .compaction:
            let state = (try? c.decodeIfPresent(JSONValue.self, forKey: .compaction)) ?? .null
            content = .compaction(Compaction(status: state["status"]?.stringValue ?? "", summary: text, error: state["error"]?.stringValue ?? ""))
        case .openItems:
            content = .openItems(OpenItems(
                items: (try? c.decodeIfPresent([OpenItem].self, forKey: .items)) ?? [],
                overflow: (try? c.decodeIfPresent([Int].self, forKey: .overflow)) ?? [],
                later: (try? c.decodeIfPresent(Bool.self, forKey: .later)) ?? false,
                line: (try? c.decodeIfPresent(String.self, forKey: .line)) ?? ""
            ))
        case .offer:
            let offer = try? c.decodeIfPresent(JSONValue.self, forKey: .offer)
            content = .offer(OfferEntry(label: offer?["label"]?.stringValue ?? ""))
        case .other:
            content = .other(raw)
        }
    }
}

public struct OfferEntry: Sendable, Equatable {
    public static let line = "Offered on the Mac"

    public let label: String
}

public struct VoicePrompt: Sendable, Equatable {
    struct Heard: Decodable {
        let heard: String
        let utterance: String
    }

    public let heard: String
    public let utterance: String
    public let json: String

    init(heard: String, utterance: String, prompt: String) {
        self.heard = heard
        self.utterance = utterance
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]
        json = (try? JSONDecoder().decode(JSONValue.self, from: Data(prompt.utf8)))
            .flatMap { try? encoder.encode($0) }
            .map { String(decoding: $0, as: UTF8.self) } ?? prompt
    }
}
