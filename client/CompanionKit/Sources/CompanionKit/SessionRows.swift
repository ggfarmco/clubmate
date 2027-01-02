import Foundation

import ClubmateProtocol

public enum SessionGlyph: Sendable, Equatable {
    case connect
    case permission
    case question
    case step
    case cap
    case childWaiting
    case asksParent
    case running
    case stopped
    case paused
    case open
    case review
    case done
    case closed
    case aside
    case gate
    case held
    case slotWait
    case trust
    case landing
    case talk
}

public struct SessionStateLine: Sendable, Equatable {
    public enum Tone: Sendable, Equatable {
        case primary
        case secondary
        case faint
        case needsYou
        case danger
        case accent
        case success

        init(word: String?) {
            switch Roles.canonicalTone(word) {
            case "accent": self = .accent
            case "success": self = .success
            case "warning": self = .needsYou
            case "danger": self = .danger
            default: self = .secondary
            }
        }
    }

    public var lead: String?
    public var text: String
    public var mono = false
    public var tone: Tone = .secondary
    public var age: String?

    public init(lead: String? = nil, text: String, mono: Bool = false, tone: Tone = .secondary, age: String? = nil) {
        self.lead = lead
        self.text = text
        self.mono = mono
        self.tone = tone
        self.age = age
    }
}

extension AgentSession {
    public var glyph: SessionGlyph {
        if isClosed { return .closed }
        if kind == GateEntry.kind { return .gate }
        if talk != nil { return .talk }
        if isRun, needsYou { return pending.contains { $0.hasPrefix(GraphRun.stepRequest) } ? .step : .cap }
        if needsYou {
            if pendingSummary?.kind == .connect { return .connect }
            if pendingSummary?.kind == .askDoc || QuestionEntry.matches(id) { return .question }
            if pendingSummary?.kind == .question, pending.contains(where: AgentSession.isQuestion) { return .question }
            return status == .waiting || !pending.isEmpty || answersOnMac ? .permission : .question
        }
        if isAside { return .aside }
        if asksParent { return .asksParent }
        if childStatus == .waiting { return .childWaiting }
        if status != .error, landing?.glyph == SessionLanding.trust { return .trust }
        if status != .error, landing?.glyph == SessionLanding.shield { return .held }
        if status != .error, landing?.glyph == SessionLanding.hourglass { return .slotWait }
        if rowGlyph == SessionLanding.queue { return .landing }
        if displayStatus == .running { return .running }
        if status == .error { return paused ? .paused : .stopped }
        if openLabel != nil { return .open }
        if review { return .review }
        return .done
    }

    public var subagentLabel: String {
        if isAside { return "Aside" }
        return afk ? "Subagent · AFK" : "Subagent"
    }

    public var askedQuestion: String? {
        if let summary = pendingSummary, summary.kind == .question, !summary.text.isEmpty { return summary.text }
        return question.flatMap { $0.isEmpty ? nil : $0 }
    }

    public func glyph(waitingChildren: Int) -> SessionGlyph {
        waitingChildren > 0 && !needsYou ? .childWaiting : glyph
    }

    public func askHoldLine(now: Date) -> SessionStateLine? {
        guard let askHoldUntil, let askHoldWord, askHoldUntil > now else { return nil }
        return SessionStateLine(text: AskHold.word(askHoldWord, until: askHoldUntil, now: now), tone: .accent)
    }

    public func askHeader(now: Date) -> String? {
        guard let askHeaderWord, !askHeaderWord.isEmpty else { return nil }
        guard askHeaderWord.contains("%d") else { return askHeaderWord }
        guard let askHoldUntil, askHoldUntil > now else { return nil }
        return AskHold.word(askHeaderWord, until: askHoldUntil, now: now)
    }

    public func listLine(now: Date, mirror: Bool, words: Bool = true, place: String? = nil, waitingChildren: Int = 0, waitingAsides: Int = 0, folded: Bool = false) -> SessionStateLine? {
        if let hold = askHoldLine(now: now) { return hold }
        if folded, words, !mirror, let rowFolded = rowFolded?.nilIfEmpty {
            return SessionStateLine(text: rowFolded, tone: rowFoldedTone.map(SessionStateLine.Tone.init(word:)) ?? .needsYou)
        }
        if folded, words, !mirror, rowFolded == nil, !needsYou, waitingChildren > 0 {
            return SessionStateLine(text: waitingChildren == 1 ? "1 needs you" : "\(waitingChildren) need you", tone: .needsYou)
        }
        if mirror, let inboxWords = inboxWords?.nilIfEmpty {
            return SessionStateLine(text: inboxWords, tone: .needsYou, age: place)
        }
        if !words || mirror || isAside || needsYou && !pointsToNeedsYou {
            var line = stateLine(now: now, waitingChildren: waitingChildren, waitingAsides: waitingAsides)
            if talk == nil { line.age = words ? (mirror ? place : nil) : place ?? line.age }
            return line
        }
        guard let rowLine else { return nil }
        return SessionStateLine(text: rowLine, tone: SessionStateLine.Tone(word: rowTone))
    }

    public func stateLine(now: Date, waitingChildren: Int = 0, waitingAsides: Int = 0) -> SessionStateLine {
        let age = { (date: Date) in ShortAge.since(date, now: now) }
        if let hold = askHoldLine(now: now) { return hold }
        if let talk, let words = pendingText {
            return SessionStateLine(text: words, age: talk.since.map(age))
        }
        if let cardEntryLine {
            return SessionStateLine(text: cardEntryLine, tone: .needsYou, age: pendingSummary.map { age($0.at) })
        }
        if let rowDetail, kind == GateEntry.kind, let cut = rowDetail.range(of: " · ") {
            return SessionStateLine(lead: String(rowDetail[..<cut.lowerBound]), text: "· " + rowDetail[cut.upperBound...])
        }
        if let rowDetail {
            return SessionStateLine(text: rowDetail, tone: needsYou ? .needsYou : status == .error ? .danger : .secondary)
        }
        let shown = glyph(waitingChildren: waitingChildren)
        let landingLine = { (landing: SessionLanding) in
            SessionStateLine(text: landing.line ?? landing.words, tone: landing.lineTone, age: landing.verdict == "reviewing" ? nil : age(landing.sinceDate ?? self.updatedAt))
        }
        if let landing, !needsYou, status != .error, shown != .held {
            return landingLine(landing)
        }
        switch shown {
        case .connect:
            guard let summary = pendingSummary, let subject = summary.subject else {
                return SessionStateLine(text: pendingSummary?.text ?? SessionState.waitingForYou.label, tone: .needsYou, age: pendingSummary.map { age($0.at) })
            }
            return SessionStateLine(lead: summary.lead, text: subject, tone: .primary, age: age(summary.at))
        case .step:
            if let role = pendingSummary?.role {
                return SessionStateLine(lead: "\(role) wants to run", text: pendingSummary?.text ?? "", mono: true, tone: .primary)
            }
            return SessionStateLine(lead: "Wants to run", text: pendingSummary?.text ?? "", mono: true, tone: .primary, age: pendingSummary.map { age($0.at) })
        case .cap:
            return SessionStateLine(lead: (pendingSummary?.text ?? SessionState.waitingForYou.label) + " ·", text: "continue or stop")
        case .permission:
            if let summary = pendingSummary, answersOnMac {
                return SessionStateLine(text: summary.text, tone: .needsYou, age: age(summary.at))
            }
            guard let summary = pendingSummary, summary.kind == .permission, !summary.text.isEmpty else {
                return SessionStateLine(text: SessionState.waitingForYou.label, tone: .needsYou, age: age(updatedAt))
            }
            if summary.isCommand {
                return SessionStateLine(lead: "Wants to run", text: summary.text, mono: true, tone: .primary, age: age(summary.at))
            }
            return SessionStateLine(lead: "Wants:", text: summary.text, tone: .primary, age: age(summary.at))
        case .question:
            if let summary = pendingSummary, summary.kind == .askDoc {
                return SessionStateLine(lead: summary.lead, text: summary.text, tone: .primary, age: age(summary.at))
            }
            guard let question = askedQuestion else { return SessionStateLine(text: SessionState.askingYou.label, tone: .needsYou) }
            return SessionStateLine(lead: "Asks:", text: question, tone: .primary)
        case .asksParent:
            guard let question = askedQuestion else { return SessionStateLine(text: SessionState.askingParent.label) }
            return SessionStateLine(lead: "Asks parent:", text: question, age: pendingSummary.map { age($0.at) })
        case .childWaiting:
            let count = max(waitingChildren, 1)
            if waitingAsides >= count { return SessionStateLine(text: count == 1 ? "An aside asks you" : "\(count) asides ask you") }
            return SessionStateLine(text: count == 1 ? "1 subagent waiting" : "\(count) subagents waiting")
        case .landing:
            return SessionStateLine(text: rowLine ?? rowWord ?? "", tone: .accent)
        case .held, .slotWait, .trust:
            return landing.map(landingLine) ?? SessionStateLine(text: SessionState.running.label, age: age(turnStartedAt ?? updatedAt))
        case .running:
            if status != .running { return SessionStateLine(text: "Waiting for subagents") }
            if let activity, !activity.title.isEmpty { return SessionStateLine(text: activity.title, age: age(activity.at)) }
            return SessionStateLine(text: SessionState.running.label, age: age(turnStartedAt ?? updatedAt))
        case .stopped:
            return SessionStateLine(text: stopped.word, tone: .danger)
        case .paused:
            return SessionStateLine(text: stopped.line.isEmpty ? stopped.word : stopped.line)
        case .open:
            return SessionStateLine(text: [SessionState.done.label, openKinds?.text ?? openLabel ?? ""].joined(separator: " · "))
        case .review:
            return SessionStateLine(text: reviewProgress?.text ?? SessionState.review.label, age: age(updatedAt))
        case .done:
            if reviewProgress == nil, mayAsk { return SessionStateLine(text: SessionState.done.label + " · may have left a question", tone: .faint) }
            return SessionStateLine(text: reviewProgress?.text ?? SessionState.done.label, age: age(updatedAt))
        case .closed:
            return SessionStateLine(text: autoClosed ? "Auto-closed" : SessionState.closed.label, age: age(updatedAt))
        case .aside:
            return SessionStateLine(text: aside?.detail.nilIfEmpty ?? aside?.state.rawValue ?? "", tone: aside?.state == .thinking ? .primary : .secondary)
        case .gate, .talk:
            return SessionStateLine(text: title, tone: .needsYou)
        }
    }

    public var talkSession: String? { talk?.session.nilIfEmpty }
}

extension SessionLanding {
    public static let shield = "shield"
    public static let hourglass = "hourglass"
    public static let trust = "exclamationmark.shield"
    public static let queue = "arrow.down.to.line"

    public var headerParts: (lead: String, accent: String, rest: String)? {
        guard let header = header?.nilIfEmpty else { return nil }
        guard let accent = headerAccent?.nilIfEmpty, let range = header.range(of: accent) else { return (header, "", "") }
        return (String(header[..<range.lowerBound]), accent, String(header[range.upperBound...]))
    }

    var lineTone: SessionStateLine.Tone {
        tone == "danger" ? .secondary : SessionStateLine.Tone(word: tone)
    }
}

extension SessionNode {
    public var waitingDescendants: Int {
        children.reduce(0) { $0 + ($1.session.needsYou ? 1 : 0) + $1.waitingDescendants }
    }

    public var waitingAsides: Int {
        children.reduce(0) { $0 + ($1.session.isAside && $1.session.needsYou ? 1 : 0) + $1.waitingAsides }
    }

    public var needsYouInTree: Bool {
        session.needsYou || waitingDescendants > 0
    }

    public func rows(expanded: Set<String>, folded: Set<String> = []) -> [SessionRowItem] {
        rows(depth: 0, expanded: expanded, folded: folded, row: nil)
    }

    var unstarted: [RepoRow] {
        guard openTask else { return [] }
        return session.taskRows.filter { row in row.session.map { id in !children.contains { $0.id == id } } ?? true }
    }

    var openTask: Bool {
        !session.isClosed && !session.taskRows.isEmpty
    }

    private func rows(depth: Int, expanded: Set<String>, folded: Set<String>, row: RepoRow?) -> [SessionRowItem] {
        let open = expanded.contains(id) || openTask && !folded.contains(id)
        let repoRow = { (kid: SessionNode) in session.taskRows.first { $0.session == kid.id } }
        let shown = open ? children : []
        let nested = shown.flatMap { kid in kid.rows(depth: depth + 1, expanded: expanded, folded: folded, row: repoRow(kid)) }
        let repos = (open ? unstarted : []).map { SessionRowItem(node: self, depth: depth + 1, expanded: false, hidden: 0, repo: $0) }
        let total = descendants + unstarted.count
        let hidden = open ? 0 : total
        return [SessionRowItem(node: self, depth: depth, expanded: open, hidden: hidden, taskRow: row)] + nested + repos
    }
}

public struct SessionRowItem: Sendable, Equatable, Identifiable {
    public let node: SessionNode
    public let depth: Int
    public let expanded: Bool
    public let hidden: Int
    public var repo: RepoRow?
    public var taskRow: RepoRow?

    public var id: String { repo.map { node.id + "/" + $0.id } ?? node.id }

    public var toggleCount: Int? {
        let total = node.descendants + node.unstarted.count
        if repo != nil || total == 0 { return nil }
        if expanded { return total }
        return hidden > 0 ? hidden : nil
    }
}

public struct AwayItem: Sendable, Equatable, Identifiable {
    public let computer: String
    public let mac: MacTag?
    public let workspace: Workspace
    public let away: Workspace.Away
    public var offline = false

    public var id: String { computer + "|" + workspace.id }

    public var key: WorkspaceKey { WorkspaceKey(computer: computer, workspace: workspace.id) }

    public static func collect(_ sources: [(computer: String, mac: MacTag?, workspaces: [Workspace])], offline: Set<String> = []) -> [AwayItem] {
        let items = sources.flatMap { source in
            Workspace.homeFirst(source.workspaces).compactMap { workspace in
                workspace.activity?.away.map { AwayItem(computer: source.computer, mac: source.mac, workspace: workspace, away: $0, offline: offline.contains(source.computer)) }
            }
        }
        return items.filter(\.away.broken) + items.filter { !$0.away.broken }
    }
}

public struct NeedsYouItem: Sendable, Equatable, Identifiable {
    public let computer: String
    public let mac: MacTag?
    public let workspace: Workspace
    public let session: AgentSession
    public var offline = false
    public var lander: String?
    public var row: WaitingRow?

    public var key: String { row?.key ?? session.id }
    public var isRevocable: Bool { row?.isRevocable == true }

    public var place: WorkspaceKey { WorkspaceKey(computer: computer, workspace: workspace.id) }

    public var destination: Destination {
        session.talkSession.map(Destination.session) ?? .of(entry: session.id, target: row?.target)
    }

    public var thing: WaitingThing {
        session.talkSession.map { WaitingThing(place: place, id: $0) } ?? WaitingThing(place: place, id: session.id, target: row?.target)
    }

    public var id: String { Self.id(computer: computer, session: session.id) }

    public static func id(computer: String, session: String) -> String {
        computer + "|" + session
    }

    public var command: String? {
        guard let summary = session.pendingSummary, summary.isCommand, !summary.text.isEmpty else { return nil }
        return summary.text
    }

    public var title: String {
        if let command { return "Run \(command)?" }
        switch session.glyph {
        case .gate:
            return session.rowDetail ?? session.title
        case .cap:
            return session.pendingSummary?.text ?? SessionState.waitingForYou.label
        case .question:
            return session.askedQuestion ?? SessionState.askingYou.label
        default:
            guard let text = session.pendingText, !text.isEmpty else { return "Waiting for your permission" }
            return session.answersOnMac || session.talk != nil ? text : text + "?"
        }
    }

    public var sessionTitle: String {
        [session.displayTitle, lander].compactMap { $0 }.joined(separator: " · ")
    }

    public var subtitle: String {
        [workspace.name, sessionTitle].joined(separator: " · ")
    }

    public var wants: String {
        if let command { return "wants to run \(command)" }
        if let row, row.target != nil, !row.words.isEmpty { return row.words }
        if session.glyph == .cap { return session.pendingSummary.map { "\($0.text) · continue or stop" } ?? "needs you" }
        if session.glyph == .question { return session.askedQuestion.map { "asks: \($0)" } ?? "asking you" }
        if let summary = session.pendingSummary, let lead = summary.lead, let subject = summary.subject { return lead.lowercased() + " " + subject }
        guard let text = session.pendingText, !text.isEmpty else { return "needs you" }
        return session.isCardEntry ? text : "wants: \(text)"
    }

    public var at: Date {
        session.needsYouAt ?? session.updatedAt
    }

    public struct Source {
        let computer: String
        let mac: MacTag?
        let workspace: Workspace
        var sessions: [AgentSession] = []
        var rows: [WaitingRow] = []

        public init(computer: String, mac: MacTag?, workspace: Workspace, sessions: [AgentSession] = [], rows: [WaitingRow] = []) {
            self.computer = computer
            self.mac = mac
            self.workspace = workspace
            self.sessions = sessions
            self.rows = rows
        }
    }

    public static func collect(_ sources: [Source], offline: Set<String> = []) -> [NeedsYouItem] {
        var items: [NeedsYouItem] = []
        for source in sources {
            let away = offline.contains(source.computer)
            items += source.rows.map { NeedsYouItem(computer: source.computer, mac: source.mac, workspace: source.workspace, session: $0.session, offline: away, row: $0) }
            for session in own(source.sessions) {
                let lander = session.rowUnder.flatMap { id in source.sessions.first { $0.id == id }?.displayTitle }
                items.append(NeedsYouItem(computer: source.computer, mac: source.mac, workspace: source.workspace, session: session, offline: away, lander: lander))
            }
        }
        return items.sorted(by: older)
    }

    static func own(_ sessions: [AgentSession]) -> [AgentSession] {
        let waiting = sessions.filter(\.needsYou)
        let ids = Set(waiting.map(\.id))
        return waiting.filter { $0.rowUnder.map(ids.contains) != true }
    }
}
