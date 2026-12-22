import Foundation

import ClubmateProtocol

extension SessionGroup {
    public var title: String {
        switch self {
        case .needsInput: "Needs you"
        case .paused: "Paused"
        case .open: "Open"
        case .running: "Running"
        case .idle: "Done"
        case .closed: "Closed"
        case .service: "Service"
        }
    }

    public var folds: Bool {
        self == .closed || self == .service
    }
}

public struct SessionSection: Sendable, Equatable, Identifiable {
    public let group: SessionGroup
    public let until: Date?
    public let sessions: [SessionNode]

    public var id: String {
        until.map { "\(group.rawValue)-\(Int($0.timeIntervalSince1970))" } ?? group.rawValue
    }

    public func title(now: Date, calendar: Calendar = .autoupdatingCurrent) -> String {
        guard let until else { return group.title }
        return "Paused until \(LimitWindow.clock(until, now: now, calendar: calendar))"
    }
}

extension AgentSession {
    public var displayTitle: String {
        if let gateRound, !gateRound.label.isEmpty { return gateRound.label }
        if title.isEmpty { return "New Session" }
        return GraphRun.numbered(title, run?.number)
    }

    public var worktreeName: String {
        worktree.split(separator: "/").last.map(String.init) ?? worktree
    }

    public var agentName: String {
        agent == "claude" ? "Claude" : agent.capitalized
    }

    public var displayStatus: AgentSessionStatus {
        childStatus ?? status
    }

    public var needsYouAt: Date? {
        needsYou ? needsYouSince ?? pendingSummary?.at ?? updatedAt : nil
    }

    public var isTurnActive: Bool {
        status == .running || status == .waiting
    }

    public static func grouped(_ sessions: [AgentSession]) -> [SessionSection] {
        let buckets = Dictionary(grouping: trees(sessions), by: \.group)
        return SessionGroup.allCases.flatMap { group -> [SessionSection] in
            guard let list = buckets[group], !list.isEmpty else { return [] }
            let order = switch group {
            case .needsInput: SessionNode.waitingLonger
            case .open: SessionNode.openLonger
            case .running, .idle: SessionNode.startedFirst
            default: SessionNode.newerFirst
            }
            guard group == .paused else { return [SessionSection(group: group, until: nil, sessions: list.sorted(by: order))] }
            let resets = Dictionary(grouping: list, by: \.session.pausedUntil)
            return resets.keys.sorted { ($0 ?? .distantFuture) < ($1 ?? .distantFuture) }.map { until in
                SessionSection(group: group, until: until, sessions: (resets[until] ?? []).sorted(by: order))
            }
        }
    }

    static func trees(_ sessions: [AgentSession]) -> [SessionNode] {
        let ids = Set(sessions.map(\.id))
        var kids: [String: [AgentSession]] = [:]
        var roots: [AgentSession] = []
        for session in sessions {
            if let parent = session.rowUnder ?? session.parentSession, parent != session.id, ids.contains(parent) {
                kids[parent, default: []].append(session)
            } else {
                roots.append(session)
            }
        }
        var seen: Set<String> = []
        var trees = roots.map { SessionNode.build($0, kids: kids, seen: &seen) }
        for session in sessions where !seen.contains(session.id) {
            trees.append(SessionNode.build(session, kids: kids, seen: &seen))
        }
        return trees
    }
}

public struct SessionNode: Sendable, Equatable, Identifiable {
    public let session: AgentSession
    public let children: [SessionNode]
    public let group: SessionGroup
    public let updatedAt: Date
    public let needsYouAt: Date?

    public var id: String { session.id }

    public var descendants: Int {
        children.reduce(children.count) { $0 + $1.descendants }
    }

    public var openInTree: Int {
        children.reduce(session.openCount) { $0 + $1.openInTree }
    }

    static func build(_ session: AgentSession, kids: [String: [AgentSession]], seen: inout Set<String>) -> SessionNode {
        seen.insert(session.id)
        var children: [SessionNode] = []
        for kid in kids[session.id] ?? [] where !seen.contains(kid.id) {
            children.append(build(kid, kids: kids, seen: &seen))
        }
        let landing = Dictionary(session.taskRows.enumerated().compactMap { index, row in row.session.map { ($0, index) } }, uniquingKeysWith: min)
        return SessionNode(
            session: session,
            children: children.sorted { a, b in
                if a.session.isAside != b.session.isAside { return b.session.isAside }
                let (x, y) = (landing[a.id] ?? .max, landing[b.id] ?? .max)
                return x != y ? x < y : startedFirst(a, b)
            },
            group: session.group,
            updatedAt: children.map(\.updatedAt).reduce(session.updatedAt, max),
            needsYouAt: (children.map(\.needsYouAt) + [session.needsYouAt]).compactMap { $0 }.min()
        )
    }

    static func waitingLonger(_ a: SessionNode, _ b: SessionNode) -> Bool {
        let (x, y) = (a.needsYouAt ?? .distantFuture, b.needsYouAt ?? .distantFuture)
        return x != y ? x < y : a.id < b.id
    }

    static func openLonger(_ a: SessionNode, _ b: SessionNode) -> Bool {
        let (x, y) = (a.session.openSince ?? .distantFuture, b.session.openSince ?? .distantFuture)
        return x != y ? x < y : a.id < b.id
    }

    static func startedFirst(_ a: SessionNode, _ b: SessionNode) -> Bool {
        let (x, y) = (a.session.listKey ?? "", b.session.listKey ?? "")
        if x != y { return x < y }
        return a.session.createdAt != b.session.createdAt ? a.session.createdAt < b.session.createdAt : a.id < b.id
    }

    static func newerFirst(_ a: SessionNode, _ b: SessionNode) -> Bool {
        a.updatedAt != b.updatedAt ? a.updatedAt > b.updatedAt : a.id < b.id
    }
}

public struct AgentMode: Decodable, Sendable, Equatable, Identifiable {
    public let id: String
    public let name: String
}

public struct AgentTurn: Decodable, Sendable, Equatable {
    public let turn: Int
    public let stopReason: String?
}

public struct AgentSearchResult: Decodable, Sendable, Equatable, Identifiable {
    public let session: String
    public let title: String
    public let status: AgentSessionStatus
    public let updatedAt: Date

    public var id: String { session }

    public var displayTitle: String {
        title.isEmpty ? "New Session" : title
    }

    public var glyph: SessionGlyph {
        switch status {
        case .closed: .closed
        case .running: .running
        case .error: .stopped
        default: .done
        }
    }

    public func stateLine(now: Date) -> SessionStateLine {
        SessionStateLine(text: status.label, age: ShortAge.since(updatedAt, now: now))
    }
}

public struct AgentConfigOption: Decodable, Sendable, Equatable, Identifiable {
    public struct Choice: Decodable, Sendable, Equatable, Hashable {
        public let value: String
        public let name: String
        let options: [Choice]

        enum CodingKeys: String, CodingKey {
            case value, name, options
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            value = try c.decodeIfPresent(String.self, forKey: .value) ?? ""
            name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
            options = try c.decodeIfPresent([Choice].self, forKey: .options) ?? []
        }

        public var label: String {
            name.isEmpty ? value : name
        }
    }

    public let id: String
    public let name: String
    public let category: String
    public let type: String
    public let currentValue: String
    public let choices: [Choice]

    enum CodingKeys: String, CodingKey {
        case id, name, category, type, currentValue, options
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        category = try c.decodeIfPresent(String.self, forKey: .category) ?? ""
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        if let text = try? c.decodeIfPresent(String.self, forKey: .currentValue) {
            currentValue = text
        } else if let on = try? c.decodeIfPresent(Bool.self, forKey: .currentValue) {
            currentValue = String(on)
        } else {
            currentValue = ""
        }
        choices = (try c.decodeIfPresent([Choice].self, forKey: .options) ?? []).flatMap { $0.options.isEmpty ? [$0] : $0.options }
    }

    public var pickable: Bool {
        (type == "select" || isToggle) && category != "mode"
    }

    public var isToggle: Bool {
        type == "boolean"
    }
}

public struct AgentUsage: Decodable, Sendable, Equatable {
    public struct Cost: Decodable, Sendable, Equatable {
        public let amount: Double
        public let currency: String
    }

    public let used: Int
    public let size: Int
    public let cost: Cost?

    public var percent: Int {
        size > 0 ? Int((Double(used) * 100 / Double(size)).rounded()) : 0
    }

    public var nearlyFull: Bool {
        percent >= 80
    }

    public var contextLabel: String {
        "\(percent)% context"
    }

    public var tokensLabel: String {
        "\(Self.tokens(used)) of \(Self.tokens(size)) tokens"
    }

    public var costLabel: String? {
        guard let cost, cost.amount > 0 else { return nil }
        let amount = String(format: "%.2f", cost.amount)
        return cost.currency.isEmpty || cost.currency == "USD" ? "$" + amount : amount + " " + cost.currency
    }

    static func tokens(_ n: Int) -> String {
        n >= 1000 ? "\(Int((Double(n) / 1000).rounded()))k" : String(n)
    }
}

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
    public let steps: StepControls?
    public let tour: TourMap?
    let header: [String: JSONValue]

    enum CodingKeys: String, CodingKey {
        case session, modes, configOptions, advisor, usage, turns, entries, cursor, delta, request, repos, prefills, optionAsides, pinned, asidePanel, steps, tour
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
        prefills: [AsidePrefill] = [], optionAsides: [OptionAside] = [], pinned: PinnedQuestion? = nil, asidePanel: AsidePanel? = nil, steps: StepControls? = nil, tour: TourMap? = nil, header: [String: JSONValue] = [:]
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
        self.steps = steps
        self.tour = tour
        self.header = header
    }

    public var lastTurn: Int {
        entries.map(\.turn).max() ?? 0
    }

    public func merging(_ newer: AgentTranscript, fromTurn: Int) -> AgentTranscript {
        AgentTranscript(
            session: newer.session, modes: newer.modes, configOptions: newer.configOptions, advisor: newer.advisor, usage: newer.usage, turns: newer.turns,
            entries: entries.filter { $0.turn < fromTurn } + newer.entries, cursor: newer.cursor, request: newer.request, repos: newer.repos,
            prefills: newer.prefills, optionAsides: newer.optionAsides, pinned: newer.pinned, asidePanel: newer.asidePanel, steps: newer.steps, tour: newer.tour, header: newer.header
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
            prefills: newer.prefills, optionAsides: newer.optionAsides, pinned: newer.pinned, asidePanel: newer.asidePanel, steps: newer.steps, tour: newer.tour, header: header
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
        steps = try? c.decodeIfPresent(StepControls.self, forKey: .steps)
        tour = try? c.decodeIfPresent(TourMap.self, forKey: .tour)
        let all = try decoder.container(keyedBy: Key.self)
        var header: [String: JSONValue] = [:]
        for key in all.allKeys where key.stringValue != CodingKeys.entries.rawValue && key.stringValue != CodingKeys.delta.rawValue {
            header[key.stringValue] = try? all.decode(JSONValue.self, forKey: key)
        }
        self.header = header
    }

    public static func == (lhs: AgentTranscript, rhs: AgentTranscript) -> Bool {
        lhs.session == rhs.session && lhs.modes == rhs.modes && lhs.configOptions == rhs.configOptions && lhs.advisor == rhs.advisor && lhs.usage == rhs.usage && lhs.turns == rhs.turns && lhs.cursor == rhs.cursor && lhs.delta == rhs.delta && lhs.request == rhs.request && lhs.repos == rhs.repos && lhs.prefills == rhs.prefills && lhs.optionAsides == rhs.optionAsides && lhs.pinned == rhs.pinned && lhs.asidePanel == rhs.asidePanel && lhs.steps == rhs.steps && lhs.tour == rhs.tour && lhs.headerRev == rhs.headerRev && lhs.chip == rhs.chip && lhs.pickers == rhs.pickers && lhs.entries == rhs.entries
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
        case step(GuideStep)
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
        case kind, id, turn, at, since, answeredAt, text, content, tool, plan, toolCall, options, outcome, notice, afk, from, compaction, elicitation, response, completed, stoppable, doc, hidden, docLinks, docCards, images, imageLinks, taskLinks, cardLinks, open, handoff, card, voice, items, overflow, later, line, toolSummary, gate, heldCalls, gateMessage, quiz, step, questionDocs, askDoc, askedDoc, offer, toolGroup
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
        if raw == "step", let step = try? c.decodeIfPresent(GuideStep.self, forKey: .step) {
            content = .step(step)
            return
        }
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
                quiz: try? c.decodeIfPresent(Quiz.self, forKey: .quiz),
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

public struct PermissionOption: Decodable, Sendable, Equatable, Identifiable {
    public let optionId: String
    public let name: String
    public let kind: PermissionKind

    public var id: String { optionId }

    public static func ordered(_ options: [PermissionOption]) -> [PermissionOption] {
        let rank: [PermissionKind] = [.allowOnce, .allowAlways, .rejectOnce, .rejectAlways]
        return options.enumerated().sorted { a, b in
            let ra = rank.firstIndex(of: a.element.kind) ?? rank.count, rb = rank.firstIndex(of: b.element.kind) ?? rank.count
            return ra == rb ? a.offset < b.offset : ra < rb
        }.map(\.element)
    }
}

public struct PermissionOutcome: Decodable, Sendable, Equatable {
    public let outcome: PermissionOutcomeKind
    public let optionId: String?
}

public struct PermissionCardContent: Decodable, Sendable, Equatable {
    public struct Option: Decodable, Sendable, Equatable, Identifiable {
        public let id: String
        public let label: String
        public let kind: PermissionKind
        public var shortcut: String?
        public var menu = false
        public var rule: String?
        public var scope: String?
        public var workspace: String?
        public var confirmTitle: String?
        public var confirmText: String?

        public init(id: String, label: String, kind: PermissionKind, menu: Bool = false) {
            self.id = id
            self.label = label
            self.kind = kind
            self.menu = menu
        }

        enum CodingKeys: String, CodingKey {
            case id, label, kind, shortcut, menu, rule, scope, workspace, confirmTitle, confirmText
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            id = try c.decode(String.self, forKey: .id)
            label = try c.decodeIfPresent(String.self, forKey: .label) ?? id
            kind = try c.decodeIfPresent(PermissionKind.self, forKey: .kind) ?? .other
            shortcut = try c.decodeIfPresent(String.self, forKey: .shortcut)
            menu = try c.decodeIfPresent(Bool.self, forKey: .menu) ?? false
            rule = try c.decodeIfPresent(String.self, forKey: .rule).flatMap { $0.isEmpty ? nil : $0 }
            scope = try c.decodeIfPresent(String.self, forKey: .scope).flatMap { $0.isEmpty ? nil : $0 }
            workspace = try c.decodeIfPresent(String.self, forKey: .workspace).flatMap { $0.isEmpty ? nil : $0 }
            confirmTitle = try c.decodeIfPresent(String.self, forKey: .confirmTitle).flatMap { $0.isEmpty ? nil : $0 }
            confirmText = try c.decodeIfPresent(String.self, forKey: .confirmText).flatMap { $0.isEmpty ? nil : $0 }
        }
    }

    public let title: String
    public let command: String?
    public let caption: String?
    public let options: [Option]
    public let note: String?

    enum CodingKeys: String, CodingKey {
        case title, command, caption, options, note
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        command = try c.decodeIfPresent(String.self, forKey: .command).flatMap { $0.isEmpty ? nil : $0 }
        caption = try c.decodeIfPresent(String.self, forKey: .caption).flatMap { $0.isEmpty ? nil : $0 }
        options = try c.decodeIfPresent([Option].self, forKey: .options) ?? []
        note = try c.decodeIfPresent(String.self, forKey: .note).flatMap { $0.isEmpty ? nil : $0 }
    }

    public var buttons: [Option] {
        options.filter { !$0.menu }
    }

    public var menu: [Option] {
        options.filter(\.menu)
    }
}

public struct PermissionRequest: Sendable, Equatable {
    public let id: String
    public let toolCall: ToolCall
    public let options: [PermissionOption]
    public let outcome: PermissionOutcome?
    public let answeredAt: Date?
    public var card: PermissionCardContent?

    public var answer: String? {
        guard let outcome else { return nil }
        if outcome.outcome == .cancelled { return "Cancelled" }
        return options.first { $0.optionId == outcome.optionId }?.name ?? outcome.optionId
    }
}

public struct Notice: Sendable, Equatable {
    public struct AFK: Decodable, Sendable, Equatable {
        public let detail: String
        public var remove: String?
    }

    public let title: String
    public let description: String
    public var path: String?
    public var afk: AFK?
}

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
    public var quiz: Quiz?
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

public struct AgentChoice: Decodable, Sendable, Hashable, Identifiable {
    public let agent: String
    public let label: String
    public let word: String?
    public let isDefault: Bool
    public let blocked: String?

    public var id: String { agent }

    public init(agent: String, label: String, word: String? = nil, isDefault: Bool = false, blocked: String? = nil) {
        self.agent = agent
        self.label = label
        self.word = word
        self.isDefault = isDefault
        self.blocked = blocked
    }

    enum CodingKeys: String, CodingKey { case agent, label, word, isDefault, blocked }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            agent: try c.decode(String.self, forKey: .agent),
            label: try c.decode(String.self, forKey: .label),
            word: try c.decodeIfPresent(String.self, forKey: .word),
            isDefault: try c.decodeIfPresent(Bool.self, forKey: .isDefault) ?? false,
            blocked: try c.decodeIfPresent(String.self, forKey: .blocked)
        )
    }
}

struct AgentChoiceList: Decodable {
    let agents: [AgentChoice]
}
