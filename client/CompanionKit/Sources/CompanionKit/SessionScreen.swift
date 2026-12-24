import Foundation

import ClubmateProtocol

public enum SessionState: String, Sendable, CaseIterable {
    case waitingForYou
    case askingYou
    case askingParent
    case running
    case stopped
    case review
    case done
    case closed

    public var label: String {
        switch self {
        case .waitingForYou: "Needs you"
        case .askingYou: "Asking you"
        case .askingParent: "Asking parent"
        case .running: "Running"
        case .stopped: "Stopped"
        case .review: "Review"
        case .done: "Done"
        case .closed: "Closed"
        }
    }

    public var needsYou: Bool {
        self == .waitingForYou || self == .askingYou
    }
}

extension AgentSession {
    public var answersOnMac: Bool { pendingSummary?.onMac == true && pendingSummary?.kind != .askDoc }

    public var state: SessionState {
        if isClosed { return .closed }
        if needsYou { return status == .waiting || !pending.isEmpty || answersOnMac ? .waitingForYou : .askingYou }
        if asksParent { return .askingParent }
        if status == .running { return .running }
        if status == .error { return .stopped }
        if review { return .review }
        return .done
    }

    public var stopped: SessionFailure {
        failure ?? SessionFailure(word: SessionState.stopped.label, badge: SessionState.stopped.label + " · error", line: "")
    }

    public func failureButtons(supported: (String) -> Bool) -> [FailureAction] {
        guard status == .error else { return [] }
        return stopped.actions.filter { $0.command.map(supported) ?? false }
    }

    public func failureOnMac(_ mac: String) -> [String] {
        guard status == .error else { return [] }
        return stopped.actions.filter { $0.command == nil }.map { "\($0.label) on \(mac)" }
    }

    public var headerState: String {
        state == .stopped ? stopped.badge : state.label
    }

    public func headerActivity(now: Date) -> String? {
        guard state == .running else { return nil }
        if let activity, !activity.title.isEmpty { return activity.title }
        return turnStartedAt.map { ShortAge.since($0, now: now) }
    }

    public var openLabel: String? {
        openCount > 0 && status == .done && !needsYou ? "\(openCount) open" : nil
    }

    public var openKinds: OpenKinds? {
        openDecisions + openOffers > 0 ? OpenKinds(decisions: openDecisions, offers: openOffers) : nil
    }

    public var headerDetail: String {
        if let taskBadge { return taskBadge }
        if let repo { return repo }
        if let step = cardDiscussion?.card.stepTitle { return step }
        return parentSession == nil ? worktreeName : "subagent"
    }

    public func slotHeaderLine(whole: Bool, now: Date) -> String? {
        guard !state.needsYou, let landing, let segments = landing.segments, !segments.isEmpty else { return nil }
        let age = landing.sinceDate.map { ShortAge.since($0, now: now) }
        return ((whole ? segments : Array(segments.prefix(1))) + [age].compactMap { $0 }).joined(separator: " · ")
    }

    public var composerPlaceholder: String {
        switch state {
        case .askingYou: "Answer \(agentName)…"
        case _ where landing?.hint?.isEmpty == false && landing?.phoneHint == nil: landing?.hint ?? ""
        case _ where isTurnActive: "Queue a message"
        case _ where isAside: "Ask aside…"
        default: "Message \(agentName)"
        }
    }

    public var composerHint: String? {
        landing?.phoneHint?.nilIfEmpty
    }

    public var composerCaption: String? {
        isTurnActive ? "Sends after the current turn" : nil
    }

    public var sendLabel: String {
        isTurnActive ? "Queue" : "Send"
    }
}

public struct ToolGroup: Sendable, Equatable {
    public let calls: [ToolCall]

    public var title: String {
        calls.count == 1 ? calls[0].displayTitle : "\(calls.count) actions"
    }

    func joins(_ call: ToolCall) -> Bool {
        if let group = call.group { return calls.last?.group == group }
        return call.kind != .agent && !calls.contains { $0.kind == .agent }
    }

    public var detail: String {
        calls.map { $0.displayTitle.prefix(1).lowercased() + $0.displayTitle.dropFirst() }.joined(separator: " · ")
    }

    public var changes: (added: Int, removed: Int) {
        calls.map(\.changes).reduce((0, 0)) { ($0.0 + $1.added, $0.1 + $1.removed) }
    }

    public var failed: Bool {
        calls.contains(where: \.countsFailed)
    }

    public var running: Bool {
        calls.contains { $0.status.isOpen }
    }

    public var runningIcon: String? {
        calls.last { $0.status.isOpen }?.gate?.icon?.nilIfEmpty
    }

    public var symbol: String {
        (calls.last { $0.kind.touchesFiles } ?? calls.last)?.kind.symbol ?? ToolKind.other.symbol
    }
}

public enum TranscriptRow: Sendable, Equatable, Identifiable {
    case entry(TranscriptEntry)
    case agent(id: String, text: String, blocks: [MarkdownBlock], docLinks: [String: String], docCards: [DocCard], images: [ImageRef], imageLinks: [String: String], taskLinks: [String: String], cardLinks: [String: CardLink], at: Date?)
    case tools(id: String, ToolGroup)
    case held(id: String, ToolCall)
    case thought(id: String, text: String, title: String, open: Bool)
    case answered(PermissionRequest)
    case asked(Elicitation)
    case openClosed(id: String, OpenItems)
    indirect case handoff(id: String, title: String, agent: TranscriptRow)
    case result(SessionResult)
    case resultLine(SessionResult.Line)

    public var id: String {
        switch self {
        case .entry(let entry): entry.id
        case .agent(let id, _, _, _, _, _, _, _, _, _), .tools(let id, _), .held(let id, _), .thought(let id, _, _, _), .openClosed(let id, _), .handoff(let id, _, _): id
        case .answered(let request): "permission/" + request.id
        case .asked(let question): "elicitation/" + question.id
        case .result(let result): "result/\(result.turn)"
        case .resultLine(let line): "result/\(line.turn)"
        }
    }
}

public enum SessionDock: Sendable, Equatable {
    case permission(PermissionRequest, more: Int)
    case elicitation(Elicitation)
    case question(String)
    case onMac(String)
    case connect(ConnectCard)
    case land(LandCard)
    case docked(DockedPermission)
    case open(OpenCard)
    case askDoc(AskBar)
    case askDock(AskDock)
}

public struct AgreedCard: Sendable, Equatable {
    public enum Space: Sendable { case full, title, held }

    public enum Subject: Sendable, Equatable {
        case task(SessionDiscussion)
        case card(CardDiscussion)
    }

    public let subject: Subject
    public let space: Space
}

extension AgreedCard.Subject {
    var settled: Bool {
        switch self {
        case .task: true
        case .card(let card): card.rev > 0
        }
    }
}

public struct SessionScreen: Sendable, Equatable {
    public let rows: [TranscriptRow]
    public let dock: SessionDock?
    public let agreed: AgreedCard?

    public init(entries: [TranscriptEntry], session: AgentSession?, request: RequestCard? = nil, repos: ReposCard? = nil, askBar: AskBar? = nil, askDock: AskDock? = nil, result: SessionResult? = nil) {
        let pending = Set(session?.pending ?? [])
        let agreed = session.flatMap(Self.subject)
        let itemsOpen = session.map { !$0.isClosed && $0.openCount > 0 } == true && entries.contains { if case .openItems(let items) = $0.content { !items.open.isEmpty } else { false } }
        let asked = itemsOpen || agreed?.settled == true ? nil : Self.asked(entries, session: session)
        var rows: [TranscriptRow] = []
        var waiting: [PermissionRequest] = []
        var questions: [Elicitation] = []
        var unknown: String?
        var opens: [OpenItems] = []
        let calls = Set(entries.compactMap { entry in entry.toolCall.flatMap { $0.hidden ? nil : entry.entryID } })
        var under: [String: [TranscriptEntry]] = [:]
        var moved: Set<String> = []
        for entry in entries {
            if case .gateMessage(let message) = entry.content, calls.contains(message.call) {
                under[message.call, default: []].append(entry)
                moved.insert(entry.id)
            }
        }
        var results = result?.rows()[...] ?? []
        for (index, entry) in entries.enumerated() {
            while let next = results.first, entry.turn > next.turn || entry.isOutgoing {
                rows.append(next.row)
                results.removeFirst()
            }
            switch entry.content {
            case .agent(let text):
                var blocks = MarkdownCache.blocks(text)
                if index + 1 < entries.count, case .plan = entries[index + 1].content {
                    blocks = Self.foldPlan(blocks)
                }
                if asked?.index == index, asked?.drop == true, case .paragraph = blocks.last {
                    blocks.removeLast()
                }
                if !blocks.isEmpty || !entry.images.isEmpty {
                    let agent = TranscriptRow.agent(id: entry.id, text: text, blocks: blocks, docLinks: entry.docLinks, docCards: entry.docCards, images: entry.images, imageLinks: entry.imageLinks, taskLinks: entry.taskLinks, cardLinks: entry.cardLinks, at: entry.at)
                    rows.append(entry.handoff.map { .handoff(id: entry.id, title: Handoff.title(to: $0, text: text), agent: agent) } ?? agent)
                }
            case .thought(let text):
                let next = index + 1 < entries.count ? entries[index + 1].at : nil
                rows.append(.thought(id: entry.id, text: text, title: Self.thoughtTitle(from: entry.since ?? entry.at, to: next), open: entry.open))
            case .tool(let call) where call.hidden:
                break
            case .tool(let call) where call.isHeldBlock:
                rows.append(.held(id: entry.id, call))
                rows += (under[entry.entryID] ?? []).map(TranscriptRow.entry)
            case .tool(let call):
                if case .tools(let id, let group) = rows.last, group.joins(call) {
                    rows[rows.count - 1] = .tools(id: id, ToolGroup(calls: group.calls + [call]))
                } else {
                    rows.append(.tools(id: entry.id, ToolGroup(calls: [call])))
                }
                rows += call.held.map { .held(id: entry.id + "/held/" + $0.id, $0) }
                rows += (under[entry.entryID] ?? []).map(TranscriptRow.entry)
            case .gateMessage where moved.contains(entry.id):
                break
            case .permission(let request):
                if pending.contains(request.id) {
                    waiting.append(request)
                } else {
                    rows.append(.answered(request))
                }
            case .elicitation(let question):
                if pending.contains(question.id) {
                    if ["", "form", "url"].contains(question.request.mode) {
                        questions.append(question)
                    } else {
                        unknown = unknown ?? question.request.message
                    }
                } else {
                    rows.append(.asked(question))
                }
            case .openItems(let items):
                if items.open.isEmpty {
                    if !items.items.isEmpty { rows.append(.openClosed(id: entry.id, items)) }
                } else {
                    opens.append(items)
                }
            case .other:
                break
            default:
                rows.append(.entry(entry))
            }
        }
        self.rows = rows + results.map(\.row)
        if let first = waiting.first {
            dock = .permission(first, more: waiting.count - 1)
        } else if let question = questions.first {
            dock = .elicitation(question)
        } else if let unknown {
            dock = .onMac(unknown)
        } else if case .connect(let card) = request {
            dock = .connect(card)
        } else if case .land(let card) = request {
            dock = .land(card)
        } else if case .permission(let card) = request {
            dock = .docked(card)
        } else if let askDock, askDock.kind != .other, session?.isClosed != true {
            dock = .askDock(askDock)
        } else if let askBar, session?.isClosed != true {
            dock = .askDoc(askBar)
        } else if let summary = session?.pendingSummary, summary.onMac == true, summary.kind != .failed || repos == nil {
            dock = .onMac(summary.text)
        } else if let asked {
            dock = .question(asked.question)
        } else if let session, !session.isClosed, session.openCount > 0, let card = OpenCard(opens) {
            dock = .open(card)
        } else {
            dock = nil
        }
        let space: AgreedCard.Space = switch dock {
        case nil: .full
        case .open: .title
        default: .held
        }
        self.agreed = agreed.map { AgreedCard(subject: $0, space: space) }
    }

    private static func subject(_ session: AgentSession) -> AgreedCard.Subject? {
        if let card = session.cardDiscussion { return session.isClosed && card.over.isEmpty ? nil : .card(card) }
        guard !session.isClosed, let task = session.discussion, task.updated != nil, !task.ways.isEmpty else { return nil }
        return .task(task)
    }

    static func thoughtTitle(from start: Date?, to end: Date?) -> String {
        guard let start, let end else { return "Thought" }
        return ShortAge.thought(Int(end.timeIntervalSince(start).rounded()))
    }

    static func foldPlan(_ blocks: [MarkdownBlock]) -> [MarkdownBlock] {
        func isList(_ block: MarkdownBlock) -> Bool {
            if case .list = block { true } else { false }
        }
        if blocks.contains(where: isList), blocks.allSatisfy({ block in
            if case .paragraph(let text) = block { return text.hasSuffix(":") && block == blocks.first }
            return isList(block)
        }) {
            return []
        }
        var out: [MarkdownBlock] = []
        var inPlan = false
        for block in blocks {
            switch block {
            case .heading(_, let text):
                inPlan = text.lowercased().contains("plan")
                if inPlan { continue }
            case .list where inPlan:
                if case .paragraph(let text) = out.last, text.hasSuffix(":") {
                    out[out.count - 1] = .paragraph(String(text.dropLast()) + ".")
                }
                continue
            default:
                break
            }
            out.append(block)
        }
        return out
    }

    private static func asked(_ entries: [TranscriptEntry], session: AgentSession?) -> (index: Int, question: String, drop: Bool)? {
        guard let session, session.state == .askingYou, let index = entries.lastIndex(where: { if case .agent = $0.content { true } else { false } }),
              case .agent(let text) = entries[index].content
        else { return nil }
        let read = question(in: MarkdownCache.blocks(text))
        guard let sent = session.askedQuestion else { return read.map { (index, $0.text, $0.whole) } }
        let start = sent.hasSuffix("…") ? String(sent.dropLast()) : sent
        guard let read, read.text.contains(start) else { return (index, sent, false) }
        return (index, read.text, read.whole)
    }

    static func question(in blocks: [MarkdownBlock]) -> (text: String, whole: Bool)? {
        for block in blocks.reversed() {
            let texts: [String]
            switch block {
            case .paragraph(let text), .quote(let text): texts = [text]
            case .list(let items): texts = items.map(\.text)
            case .heading(_, let text): texts = [text]
            case .code, .mermaid, .table: continue
            }
            for text in texts.reversed() {
                let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
                guard let sentence = sentences(trimmed).last(where: { $0.hasSuffix("?") }) else { continue }
                if case .paragraph = block, block == blocks.last { return (sentence, sentence == trimmed) }
                return (sentence, false)
            }
        }
        return nil
    }

    private static func sentences(_ text: String) -> [String] {
        var out: [String] = []
        var current = ""
        var previous: Character?
        for character in text {
            if let previous, ".!?\n".contains(previous), character.isWhitespace {
                out.append(current.trimmingCharacters(in: .whitespacesAndNewlines))
                current = ""
            }
            current.append(character)
            previous = character
        }
        out.append(current.trimmingCharacters(in: .whitespacesAndNewlines))
        return out.filter { !$0.isEmpty }
    }
}

public struct AlwaysConfirm: Sendable, Equatable, Identifiable {
    public let optionID: String
    public let label: String
    public let rule: String?
    public let scope: String?
    public var workspace: String?
    public var title: String?
    public var text: String?
    public let forSession: Bool
    public let guessed: Bool

    public var id: String { optionID }
}

public struct CardCommand: Sendable, Equatable {
    public static let lines = 3
    public static let characters = 240

    public let shown: String
    public let hidden: String?

    public init(_ text: String) {
        let all = text.split(separator: "\n", omittingEmptySubsequences: false)
        let head = all.prefix(Self.lines).joined(separator: "\n")
        let long = head.count > Self.characters
        shown = long ? String(head.prefix(Self.characters)) + "…" : head
        let extra = all.count - (long ? shown.split(separator: "\n", omittingEmptySubsequences: false).count : min(all.count, Self.lines))
        let more = extra > 0 ? (extra == 1 ? "1 more line" : "\(extra) more lines") : nil
        let parts = [long ? "the end of a long line" : nil, more].compactMap { $0 }
        hidden = parts.isEmpty ? nil : parts.joined(separator: " · ")
    }
}

extension PermissionRequest {
    public func option(_ kind: PermissionKind) -> PermissionOption? {
        options.first { $0.kind == kind }
    }

    public var fallbackButtons: [PermissionCardContent.Option] {
        let labels: [(PermissionKind, String)] = [(.allowOnce, "Allow once"), (.allowAlways, "Always allow…"), (.rejectOnce, "Reject")]
        return labels.compactMap { kind, label in option(kind).map { PermissionCardContent.Option(id: $0.optionId, label: label, kind: kind) } }
    }

    public var fallbackMenu: [PermissionCardContent.Option] {
        option(.rejectAlways).map { [PermissionCardContent.Option(id: $0.optionId, label: "Reject and don't ask again", kind: .rejectAlways, menu: true)] } ?? []
    }

    public static let keyCount = 3

    public func keyed(_ digit: Int) -> PermissionCardContent.Option? {
        if let card { return card.options.first { $0.shortcut == "opt+\(digit)" } }
        let kinds: [PermissionKind] = [.allowOnce, .allowAlways, .rejectOnce]
        guard digit >= 1, digit <= kinds.count else { return nil }
        return fallbackButtons.first { $0.kind == kinds[digit - 1] }
    }

    public var subject: String {
        (toolCall.command ?? toolCall.displayTitle).split(omittingEmptySubsequences: false, whereSeparator: \.isNewline).joined(separator: "\n")
    }

    public static let dockDiffLines = 6

    public var hiddenInDock: String? {
        let extraFiles = toolCall.diffs.count - 1
        let extraDiff = (toolCall.diffs.first?.lines.count ?? 0) - Self.dockDiffLines
        var parts = [CardCommand(card?.command ?? subject).hidden].compactMap { $0 }
        if extraDiff > 0 { parts.append(extraDiff == 1 ? "1 more changed line" : "\(extraDiff) more changed lines") }
        if extraFiles > 0 { parts.append(extraFiles == 1 ? "1 more file" : "\(extraFiles) more files") }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    public var question: String {
        switch toolCall.kind {
        case .execute: "Run a command?"
        case .edit, .move: "Edit a file?"
        case .delete: "Delete a file?"
        case .fetch: "Fetch a page?"
        case .read, .search: "Read files?"
        default: "Allow \(toolCall.displayTitle)?"
        }
    }

    public var alwaysTitle: String {
        toolCall.kind == .execute ? "Always allow this command?" : "Always allow this action?"
    }

    public func alwaysConfirm(_ id: String) -> AlwaysConfirm? {
        let raw = options.first { $0.optionId == id }
        if let card {
            guard let option = card.options.first(where: { $0.id == id }), option.kind == .allowAlways else { return nil }
            let label = option.confirmTitle == nil ? raw?.name ?? option.label : option.label
            return AlwaysConfirm(optionID: id, label: label, rule: option.rule, scope: option.scope, workspace: option.workspace, title: option.confirmTitle, text: option.confirmText, forSession: Self.forSession(label), guessed: false)
        }
        guard let raw, raw.kind == .allowAlways else { return nil }
        return AlwaysConfirm(optionID: id, label: raw.name, rule: rule(from: raw.name), scope: nil, forSession: Self.forSession(raw.name), guessed: true)
    }

    private static func forSession(_ label: String) -> Bool {
        label.lowercased().contains("during this session")
    }

    private func rule(from name: String) -> String {
        if Self.forSession(name) {
            let rest = name.hasPrefix("Yes, ") ? String(name.dropFirst(5)) : name
            return rest.prefix(1).uppercased() + rest.dropFirst()
        }
        if let range = name.range(of: "don't ask again for ") {
            let target = String(name[range.upperBound...])
            switch toolCall.kind {
            case .execute where target.hasSuffix(" commands"):
                let prefixes = Self.listed(String(target.dropLast(" commands".count)))
                if prefixes != ["similar"] { return prefixes.map { "Bash(\($0):*)" }.joined(separator: "\n") }
            case .execute:
                break
            case .fetch:
                return "WebFetch(domain:\(target))"
            default:
                return target
            }
        }
        if toolCall.kind == .execute, let word = toolCall.command?.split(whereSeparator: \.isWhitespace).first {
            return "Bash(\(word):*)"
        }
        let generic = ["always allow", "allow always", "always", "allow"]
        var rest = name.lowercased()
        for word in generic where rest.hasPrefix(word) {
            rest = String(rest.dropFirst(word.count))
            break
        }
        return rest.trimmingCharacters(in: .whitespacesAndNewlines.union(.punctuationCharacters)).isEmpty ? subject : name
    }

    private static func listed(_ text: String) -> [String] {
        let joined = text.replacingOccurrences(of: ", and ", with: ", ")
        return (joined.contains(", ") ? joined.components(separatedBy: ", ") : joined.components(separatedBy: " and ")).filter { !$0.isEmpty }
    }

    public var verdict: String {
        switch outcome?.outcome {
        case nil: return "No longer pending"
        case .cancelled: return "Cancelled"
        default:
            switch options.first(where: { $0.optionId == outcome?.optionId })?.kind {
            case .allowOnce: return "Allowed once"
            case .allowAlways: return "Always allowed"
            case .rejectOnce: return "Rejected"
            case .rejectAlways: return "Rejected for good"
            default: return answer ?? "Answered"
            }
        }
    }

    public var summary: String {
        verdict + " · " + subject
    }

    public var allowed: Bool {
        options.first { $0.optionId == outcome?.optionId }?.kind.allows ?? false
    }
}
