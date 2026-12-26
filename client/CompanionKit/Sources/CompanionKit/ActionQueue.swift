import Foundation
import Observation

import ClubmateClient
import ClubmateProtocol

public struct QueuedAction: Codable, Sendable, Equatable, Identifiable {
    public enum Kind: String, Codable, Sendable {
        case connect
        case archive
        case command
        case report
    }

    public var id = UUID().uuidString
    public let computer: String
    public let workspace: String
    public let session: String
    public let kind: Kind
    public let title: String
    public var request: String?
    public var seen: String?
    public var answers: [ConnectAnswer] = []
    public var choices: [ArchiveChoice] = []
    public var at = Date.now
    public var attempted = false
    public var noted = false
    public var tries = 0
    public var nextTry: Date?
    public var failure: String?
    public var name: String?
    public var args: JSONValue?
    public var place: String?
    public var text: String?
    public var deduped: Bool?
    public var reportFiles: [String]?
    public var reportMac: Bool?
    /// Taken back, but its text may not be in its field yet.
    var undone: Bool?

    public init(computer: String, workspace: String, session: String, kind: Kind, title: String, request: String? = nil, seen: String? = nil, answers: [ConnectAnswer] = [], choices: [ArchiveChoice] = []) {
        self.computer = computer
        self.workspace = workspace
        self.session = session
        self.kind = kind
        self.title = title
        self.request = request
        self.seen = seen
        self.answers = answers
        self.choices = choices
    }

    public init(computer: String, workspace: String, command: String, args: JSONValue, target: String, title: String, text: String? = nil, seen: String? = nil) {
        self.computer = computer
        self.workspace = workspace
        session = target.hasPrefix(Self.sessionTarget) ? String(target.dropFirst(Self.sessionTarget.count)) : ""
        kind = .command
        self.title = title
        self.seen = seen
        name = command
        self.args = args
        place = target
        self.text = text
    }

    public static let sessionTarget = "session/"
    public static let reportTarget = "report"
    public static let captureTarget = "capture/"
    public static let reportTitle = "Problem report"
    public static let mayHaveGoneThrough = "may have gone through"
    public static let reportFilesGone = "Its files are gone from this phone · Dismiss it and report again"
    static let checkOnMac = "Check it on the Mac"
    public static let changedOnMac = "Changed on the Mac"

    public var requestId: String { id }

    public var isCaptured: Bool {
        place?.hasPrefix(Self.captureTarget) == true
    }

    public var target: String {
        place ?? Self.sessionTarget + session
    }

    public var mayHaveRun: Bool {
        attempted && deduped != true
    }
}

extension QueuedAction {
    private static let runTarget = "run/"

    var thing: String? {
        if let id = args?["session"]?.stringValue ?? session.nilIfEmpty { return id }
        return target.hasPrefix(Self.runTarget) ? String(target.dropFirst(Self.runTarget.count)) : nil
    }

    var answersThing: Bool {
        switch command {
        case "agents.permission", AgentCommand.prompt, TaskCommand.connectAnswer, GraphCommand.approve, GraphCommand.continue, GraphCommand.resume, OpenCommand.answer, OpenCommand.later, OpenCommand.backlog, OpenCommand.no, OpenCommand.convert: true
        case "agents.elicitation": args?["action"]?.stringValue != Elicitation.AskDocAction.action
        default: false
        }
    }

    public var canUndo: Bool {
        !attempted && failure == nil
    }

    public var canDismiss: Bool {
        failure != nil
    }

    public func line(queued: String) -> String {
        if kind == .report, let failure { return title + (failure == Self.mayHaveGoneThrough ? " " + failure : " didn't go through") }
        if let failure { return title + (failure == QueuedAction.checkOnMac ? " may have run" : " didn't go through") }
        if mayHaveRun { return title + " may have run" }
        return nextTry == nil ? queued : title + " · trying again"
    }

    public func detail(on computer: String) -> String {
        if kind == .report, failure == Self.mayHaveGoneThrough { return "\(computer) never confirmed it · Send again may send a copy" }
        switch failure ?? (mayHaveRun ? Self.checkOnMac : title) {
        case Self.checkOnMac: return "Check it on \(computer) before trying again."
        case Self.changedOnMac: return "Changed on \(computer)"
        case let line: return line
        }
    }
}

public struct Landed: Sendable, Equatable {
    public let item: QueuedAction
    public let result: JSONValue
    public let at: Date
}

public struct Flushed: Sendable, Equatable {
    public var touched: Set<String> = []
    public var landed: [Landed] = []
}

public struct QueueNote: Codable, Sendable, Equatable, Identifiable {
    public var id = UUID().uuidString
    public let computer: String
    public let session: String
    public let text: String
    public var detail: String?
    public var done: Bool?
    public var at = Date.now
}

public struct NotSaved: Error, Equatable, LocalizedError {
    static let text = "This device could not save it"

    public init() {}

    public var errorDescription: String? { Self.text }
}

@MainActor
@Observable
public final class ActionQueue {
    public private(set) var items: [QueuedAction] = []
    public private(set) var notes: [QueueNote] = []

    public static let maxTries = 8
    public static let firstWait: TimeInterval = 30
    public static let longestWait: TimeInterval = 1800
    public static let retryDelay: Duration = .seconds(5)
    public static let pluginGrace: TimeInterval = 10

    @ObservationIgnored private let file: URL?
    /// False while the file is there and cannot be read, before the first unlock of the phone: nothing is taken then, since it could not be kept.
    @ObservationIgnored public private(set) var isOpen = false
    /// What an app before the update left for the screens that have the other queue now. It is not sent from here; the import takes it.
    @ObservationIgnored public private(set) var old: [JSONValue] = []
    /// Items that this build cannot read. The file keeps them.
    @ObservationIgnored private var strange: [JSONValue] = []
    /// Taken back: the disk knows that they never go out, and holds their text until it is in its field again.
    @ObservationIgnored public private(set) var returned: [QueuedAction] = []
    @ObservationIgnored private var saving: Task<Void, Never>?
    @ObservationIgnored private let reports: URL?
    @ObservationIgnored private let now: @MainActor () -> Date
    @ObservationIgnored private var flushing: Set<String> = []
    @ObservationIgnored private var sending: Set<String> = []
    @ObservationIgnored private var missing: [String: Date] = [:]
    /// True while the work of a forgotten computer may still be on the disk: nothing goes out to it.
    @ObservationIgnored public var isHeld: (@MainActor (String) -> Bool)?
    @ObservationIgnored public var onLanded: (@MainActor (Landed) -> Void)?
    @ObservationIgnored public var onCancelled: (@MainActor (QueuedAction) -> Void)?
    @ObservationIgnored public var onFailed: (@MainActor (QueuedAction) -> Void)?
    @ObservationIgnored public var onEvent: (@MainActor (QueuedAction, String) -> Void)?

    private struct Saved: Encodable {
        enum Item: Encodable {
            case raw(JSONValue), own(QueuedAction)

            func encode(to encoder: any Encoder) throws {
                switch self {
                case .raw(let value): try value.encode(to: encoder)
                case .own(let item): try item.encode(to: encoder)
                }
            }
        }

        var items: [Item]
        var notes: [QueueNote]
    }

    public init(file: URL?, reports: URL? = nil, now: @escaping @MainActor () -> Date = { Date.now }) {
        self.file = file
        self.reports = reports
        self.now = now
        open()
    }

    /// Reads what the last run left. A file that nobody can read is set aside.
    @discardableResult
    public func open() -> Bool {
        guard !isOpen, let file else {
            isOpen = true
            return true
        }
        do {
            let saved = try JSONDecoder().decode(JSONValue.self, from: Data(contentsOf: file))
            for raw in saved["items"]?.arrayValue ?? [] {
                if LegacyImport.moves(raw) {
                    old.append(raw)
                } else if let item = try? raw.decode(QueuedAction.self) {
                    if item.undone == true { returned.append(item) } else { items.append(item) }
                } else {
                    strange.append(raw)
                }
            }
            notes = (saved["notes"]?.arrayValue ?? []).compactMap { try? $0.decode(QueueNote.self) }
        } catch is DecodingError {
            let aside = file.deletingLastPathComponent().appending(path: "queue-unread-\(Int(now().timeIntervalSince1970)).json")
            guard (try? FileManager.default.moveItem(at: file, to: aside)) != nil else { return false }
        } catch let error as CocoaError where error.code == .fileReadNoSuchFile {
        } catch {
            return false
        }
        isOpen = true
        return true
    }

    /// The import has these on the disk now.
    public func imported(_ entries: [JSONValue]) throws {
        let left = old.filter { !entries.contains($0) }
        guard left != old else { return }
        let before = old
        old = left
        do { try save() } catch {
            old = before
            throw error
        }
    }

    /// Takes the item only when it is on the disk: the caller keeps its text until then.
    public func enqueue(_ item: QueuedAction, replacing old: String? = nil) throws {
        guard !holdsAttempted(item) else { return }
        let before = items
        items.removeAll { $0.matches(item) || $0.id == old }
        items.append(item)
        do { try save() } catch {
            items = before
            throw NotSaved()
        }
        emit("queued", item)
    }

    /// Puts back an item that the queue held a moment ago.
    public func restore(_ item: QueuedAction) {
        guard current(item.id) == nil else { return }
        items.append(item)
        persist()
    }

    public func enqueueReport(computer: String, text: String, files: [ReportFile], mac: Bool) throws -> QueuedAction {
        var item = QueuedAction(computer: computer, workspace: "", session: "", kind: .report, title: QueuedAction.reportTitle)
        item.place = QueuedAction.reportTarget
        item.text = text
        item.reportMac = mac
        let kept = files.filter(\.checked)
        item.reportFiles = kept.map(\.name)
        let folder = try reportFolder(item.id)
        do {
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            for file in kept {
                let url = folder.appending(path: file.name)
                try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
                try file.data.write(to: url, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
            }
        } catch {
            try? FileManager.default.removeItem(at: folder)
            throw error
        }
        do { try enqueue(item) } catch {
            try? FileManager.default.removeItem(at: folder)
            throw error
        }
        return item
    }

    public func resendReport(_ item: QueuedAction) throws {
        guard let old = current(item.id), old.kind == .report, old.canResend else { return }
        var fresh = old
        fresh.id = UUID().uuidString
        fresh.at = now()
        fresh.failure = nil
        fresh.attempted = false
        fresh.deduped = nil
        fresh.tries = 0
        fresh.nextTry = nil
        try FileManager.default.moveItem(at: try reportFolder(old.id), to: try reportFolder(fresh.id))
        let before = items
        items.removeAll { $0.id == old.id }
        do { try enqueue(fresh) } catch {
            items = before
            try? FileManager.default.moveItem(at: try reportFolder(fresh.id), to: try reportFolder(old.id))
            throw error
        }
    }

    private func reportFolder(_ id: String) throws -> URL {
        guard let reports else { throw CocoaError(.fileNoSuchFile) }
        return reports.appending(path: id, directoryHint: .isDirectory)
    }

    private func reportData(_ item: QueuedAction) throws -> [(name: String, data: Data)] {
        let folder = try reportFolder(item.id)
        return try (item.reportFiles ?? []).map { ($0, try Data(contentsOf: folder.appending(path: $0))) }
    }

    private func sweepReports() {
        guard let reports, let folders = try? FileManager.default.contentsOfDirectory(atPath: reports.path) else { return }
        let kept = Set(items.filter { $0.kind == .report }.map(\.id))
        for name in folders where !kept.contains(name) {
            try? FileManager.default.removeItem(at: reports.appending(path: name))
        }
    }

    public func writes(computer: String, workspace: String) -> [QueuedAction] {
        items.filter { $0.computer == computer && $0.workspace == workspace && $0.kind == .command && $0.failure == nil }
    }

    public func submit(_ item: QueuedAction, runner: any CommandRunner, queues: Bool, keeps: Bool = true, replacing old: String? = nil) async throws -> JSONValue? {
        guard keeps else { return try await runner.command(item.command, workspace: item.workspace, args: item.sendArgs, requestId: item.id) }
        guard !runner.isForgotten else { throw RemoteError.unauthorized }
        try enqueue(item, replacing: old)
        guard !queues, !held(item), isHeld?(item.computer) != true else { return nil }
        let id = item.id
        sending.insert(id)
        defer { sending.remove(id) }
        do {
            try begin(id, runner)
            let result = try await runner.command(item.command, workspace: item.workspace, args: item.sendArgs, requestId: id)
            land(id, result)
            return result
        } catch RemoteError.notSent {
            markAttempted(id, false)
            return nil
        } catch RemoteError.server(let code, _) where code == ServerReason.stale && item.seen != nil {
            refuse(id, QueuedAction.changedOnMac, event: Self.failed(code))
            return nil
        } catch RemoteError.server(let code, let message) where runner.dedupes && !ServerReason.final(code) {
            backOff(id, message, code: code)
            return nil
        } catch let error where runner.dedupes && Self.outcomeLost(error) {
            return nil
        } catch {
            emit(Self.failed(EventLog.shortCode(error)), id: id)
            items.removeAll { $0.id == id }
            persist()
            throw error
        }
    }

    static func retriesReport(_ error: RemoteError) -> Bool {
        switch error {
        case .unreachable, .http, .badResponse: true
        default: false
        }
    }

    static func outcomeLost(_ error: any Error) -> Bool {
        switch error as? RemoteError {
        case .unreachable, .http: true
        default: false
        }
    }

    private func held(_ item: QueuedAction) -> Bool {
        guard let index = items.firstIndex(where: { $0.id == item.id }) else { return false }
        return items[..<index].contains { $0.computer == item.computer && $0.workspace == item.workspace && $0.target == item.target && $0.failure == nil }
    }

    public func holdsAttempted(_ item: QueuedAction) -> Bool {
        Self.holdsAttempted(item, in: items)
    }

    private static func holdsAttempted(_ item: QueuedAction, in items: [QueuedAction]) -> Bool {
        items.contains { $0.matches(item) && $0.attempted && $0.failure == nil }
    }

    /// Fails, and changes nothing, while the disk does not know that the item never goes out.
    public func cancel(_ item: QueuedAction) throws {
        guard let current = current(item.id), current.canUndo || current.canDismiss else { return }
        try takeBack(current) { onCancelled?(current) }
    }

    public func takeBack(_ id: String, _ giveBack: () -> Void) throws {
        guard let current = current(id), current.canDismiss else { return }
        try takeBack(current, giveBack)
    }

    private func takeBack(_ item: QueuedAction, _ giveBack: () -> Void) throws {
        let before = (items, returned)
        items.removeAll { $0.id == item.id }
        if item.isCaptured {
            var kept = item
            kept.undone = true
            returned.append(kept)
        }
        do { try save() } catch {
            (items, returned) = before
            throw NotSaved()
        }
        emit(item.canUndo ? "undone" : "dismissed", item)
        giveBack()
        gaveBack(item.id)
    }

    /// The text of a returned item is in its field, so the file need not hold it.
    func gaveBack(_ id: String) {
        guard returned.contains(where: { $0.id == id }) else { return }
        returned.removeAll { $0.id == id }
        persist()
    }

    public func isDue(computer: String) -> Bool {
        items.contains { $0.computer == computer && due($0) }
    }

    public func nextWait(computer: String) -> TimeInterval? {
        items.filter { $0.computer == computer && $0.failure == nil }.compactMap { $0.nextTry ?? missing[$0.id] }.min().map { max($0.timeIntervalSince(now()), 0) }
    }

    private func due(_ item: QueuedAction) -> Bool {
        item.failure == nil && (item.nextTry ?? .distantPast) <= now()
    }

    public func dismiss(_ note: QueueNote) {
        notes.removeAll { $0.id == note.id }
        persist()
    }

    public func item(_ session: String) -> QueuedAction? {
        items.first { $0.session == session }
    }

    public func notes(session: String) -> [QueueNote] {
        notes.filter { $0.session == session }
    }

    public func notes(computer: String) -> [QueueNote] {
        notes.filter { $0.computer == computer }
    }

    /// The work made since `paired` belongs to a new pairing with the same computer.
    public func forget(computer: String, since paired: Date? = nil) throws {
        let isOld = { (at: Date) in paired.map { at < $0 } ?? true }
        items.removeAll { $0.computer == computer && isOld($0.at) }
        returned.removeAll { $0.computer == computer && isOld($0.at) }
        for list in [\ActionQueue.old, \.strange] { self[keyPath: list].removeAll { LegacyImport.isGone($0, computer, since: paired) } }
        notes.removeAll { $0.computer == computer && isOld($0.at) }
        try save()
    }

    public func reconnected(computer: String) {
        for item in items where item.computer == computer { missing[item.id] = nil }
    }

    /// `pairing` is the connection that sends: when it is over, its flush stops, and one of the next pairing does not wait for it.
    public func flush(computer: String, runner: any CommandRunner, pairing: UUID? = nil, supports: (String) -> Bool, online: Bool = true, isCurrent: () -> Bool = { true }) async -> Flushed {
        let run = computer + "|" + (pairing?.uuidString ?? "")
        guard flushing.insert(run).inserted else { return Flushed() }
        defer { flushing.remove(run) }
        var tried: Set<String> = []
        var out = Flushed()
        while isCurrent(), isHeld?(computer) != true, let item = items.first(where: { $0.computer == computer && !tried.contains($0.id) && !sending.contains($0.id) && due($0) && !held($0) }) {
            tried.insert(item.id)
            guard item.kind == .report || supports(item.command) else {
                if let thought = CaptureSender.thought(item) {
                    if online { awaitPlugin(item.id, thought.kind.plugin) }
                } else if supports(AgentCommand.sessions), !item.noted {
                    noteTooOld(item)
                }
                continue
            }
            missing[item.id] = nil
            sending.insert(item.id)
            defer { sending.remove(item.id) }
            do {
                let sent = try await send(item.id, runner: runner)
                if sent.touched { out.touched.insert(item.workspace) }
                if let landed = sent.landed {
                    out.landed.append(landed)
                    onLanded?(landed)
                }
            } catch RemoteError.server(let code, let message) where item.kind == .report {
                if code == ServerReason.unknown {
                    refuse(item.id, QueuedAction.mayHaveGoneThrough, event: Self.mayHaveRun)
                } else if ServerReason.final(code) {
                    refuse(item.id, message, event: Self.failed(code))
                } else {
                    backOff(item.id, message, code: code)
                }
            } catch let error as RemoteError where item.kind == .report && Self.retriesReport(error) {
                backOff(item.id, error.message, code: EventLog.shortCode(error))
            } catch RemoteError.server(let code, let message) where ServerReason.drops(code) && item.kind == .command {
                refuse(item.id, code == ServerReason.unknown ? QueuedAction.checkOnMac : code == ServerReason.stale && item.seen != nil ? QueuedAction.changedOnMac : message, event: Self.failed(code))
                out.touched.insert(item.workspace)
            } catch RemoteError.server(let code, let message) where ServerReason.drops(code) {
                drop(item.id, note: Self.staleNote(item, code: code, message), event: Self.failed(code))
                out.touched.insert(item.workspace)
            } catch RemoteError.server(let code, let message) where ServerReason.final(code) {
                refuse(item.id, message, event: Self.failed(code))
                out.touched.insert(item.workspace)
            } catch RemoteError.server(let code, let message) {
                backOff(item.id, message, code: code)
            } catch RemoteError.notSent(NotSaved.text) {
                // The line is good, so no reconnect brings this one back.
                if let index = items.firstIndex(where: { $0.id == item.id }) { items[index].nextTry = now().addingTimeInterval(Self.firstWait) }
                return out
            } catch {
                return out
            }
        }
        return out
    }

    private func current(_ id: String) -> QueuedAction? {
        items.first { $0.id == id }
    }

    private func send(_ id: String, runner: any CommandRunner) async throws -> (touched: Bool, landed: Landed?) {
        guard let item = current(id) else { return (false, nil) }
        do {
            return try await deliver(item, runner: runner)
        } catch RemoteError.notSent(let message) {
            if !item.attempted { markAttempted(id, false) }
            throw RemoteError.notSent(message)
        }
    }

    private func deliver(_ item: QueuedAction, runner: any CommandRunner) async throws -> (touched: Bool, landed: Landed?) {
        let id = item.id
        switch item.kind {
        case .command:
            if item.mayHaveRun {
                refuse(id, QueuedAction.checkOnMac, event: Self.mayHaveRun)
                return (true, nil)
            }
            try begin(id, runner)
            let result = try await runner.command(item.command, workspace: item.workspace, args: item.sendArgs, requestId: id)
            return (true, land(id, result))
        case .connect:
            if !item.attempted {
                let sessions = try await runner.command(AgentCommand.sessions, workspace: item.workspace, args: .object(["session": .string(item.session)]), as: [AgentSession].self)
                guard current(id) != nil else { return (false, nil) }
                guard let request = item.request, sessions.first?.requests.contains(request) == true else {
                    drop(id, note: Self.answeredNote(item), event: Self.failed(ServerReason.answered))
                    return (true, nil)
                }
            }
            try begin(id, runner)
            _ = try await runner.command(TaskCommand.connectAnswer, workspace: item.workspace, args: item.connectArgs, requestId: id)
            drop(id, note: nil, event: Self.landed)
        case .archive:
            try begin(id, runner)
            let result = try await runner.command(TaskCommand.archive, workspace: item.workspace, args: item.archiveArgs, requestId: id)
            let kept = result["kept"]?.arrayValue?.compactMap(\.stringValue) ?? []
            drop(id, note: kept.isEmpty ? nil : ([item.title + " ran; some of it stayed:"] + kept).joined(separator: "\n"), event: Self.landed)
        case .report:
            guard runner.reports else {
                refuse(id, "Update Clubmate on \(runner.macName) to send reports", event: Self.failed("no-reports"))
                return (false, nil)
            }
            guard let files = try? reportData(item) else {
                refuse(id, QueuedAction.reportFilesGone, event: Self.failed("files-missing"))
                return (false, nil)
            }
            try begin(id, runner)
            let report = try await runner.report(text: item.text ?? "", mac: item.reportMac ?? false, files: files, requestId: id)
            drop(id, note: "\(item.title) sent", detail: report, done: true, event: Self.landed)
            return (false, nil)
        }
        return (true, nil)
    }

    @discardableResult
    private func land(_ id: String, _ result: JSONValue) -> Landed? {
        guard let item = current(id) else { return nil }
        emit(Self.landed, item)
        items.removeAll { $0.id == id }
        if item.seen != nil, let cursor = result["cursor"]?.stringValue {
            for i in items.indices where items[i].seen != nil && !items[i].attempted && items[i].computer == item.computer && items[i].workspace == item.workspace && items[i].target == item.target {
                items[i].seen = SyncCursor.newer(items[i].seen, current: cursor)
            }
        }
        persist()
        return Landed(item: item, result: result, at: now())
    }

    private func refuse(_ id: String, _ message: String, event: String) {
        guard let index = items.firstIndex(where: { $0.id == id }) else { return }
        items[index].failure = message
        items[index].nextTry = nil
        persist()
        emit(message == QueuedAction.checkOnMac ? Self.mayHaveRun : event, items[index])
        onFailed?(items[index])
    }

    private func backOff(_ id: String, _ message: String, code: String) {
        guard let index = items.firstIndex(where: { $0.id == id }) else { return }
        items[index].tries += 1
        let tries = items[index].tries
        if tries >= Self.maxTries {
            items[index].failure = message
            items[index].nextTry = nil
            persist()
            emit(Self.failed(code), items[index])
            onFailed?(items[index])
        } else {
            let wait = min(Self.firstWait * pow(2, Double(tries - 1)), Self.longestWait)
            items[index].nextTry = now().addingTimeInterval(wait)
            persist()
            emit("retry try=\(tries) wait=\(Int(wait))s", items[index])
        }
    }

    /// An action goes out only when the disk knows of the try: a restart must not take it for one that never ran.
    private func begin(_ id: String, _ runner: any CommandRunner) throws {
        guard let index = items.firstIndex(where: { $0.id == id }) else { return }
        let before = items[index]
        (items[index].attempted, items[index].deduped) = (true, runner.dedupes)
        do { try save() } catch {
            items[index] = before
            throw RemoteError.notSent(NotSaved.text)
        }
        emit("sending", id: id)
    }

    private func markAttempted(_ id: String, _ attempted: Bool = true) {
        guard let index = items.firstIndex(where: { $0.id == id }) else { return }
        items[index].attempted = attempted
        persist()
    }

    private func awaitPlugin(_ id: String, _ plugin: String) {
        let until = missing[id] ?? now().addingTimeInterval(Self.pluginGrace)
        missing[id] = until
        guard until <= now() else { return }
        missing[id] = nil
        refuse(id, CaptureTrouble.off(plugin), event: Self.failed("plugin-off"))
    }

    private func noteTooOld(_ item: QueuedAction) {
        guard let index = items.firstIndex(where: { $0.id == item.id }) else { return }
        items[index].noted = true
        notes.append(QueueNote(computer: item.computer, session: item.session, text: "\(item.title) waits: this Mac's Clubmate is too old for it. Update Clubmate, or Undo."))
        persist()
    }

    private func drop(_ id: String, note: String?, detail: String? = nil, done: Bool? = nil, event: String) {
        guard let item = current(id) else { return }
        emit(event, item)
        items.removeAll { $0.id == id }
        if let note { notes.append(QueueNote(computer: item.computer, session: item.session, text: note, detail: detail, done: done)) }
        persist()
    }

    static let landed = "landed"
    static let mayHaveRun = "may-have-run"

    static func failed(_ code: String) -> String {
        code == ServerReason.unknown ? mayHaveRun : "failed code=" + code
    }

    private func emit(_ event: String, id: String) {
        if let item = current(id) { emit(event, item) }
    }

    private func emit(_ event: String, _ item: QueuedAction) {
        onEvent?(item, "\(event) cmd=\(item.command) target=\(item.target) req=\(EventLog.requestTag(item.id))")
    }

    static func answeredNote(_ item: QueuedAction) -> String {
        "\(item.title): already answered, so yours wasn't sent."
    }

    static func staleNote(_ item: QueuedAction, code: String, _ message: String) -> String {
        if item.mayHaveRun || code == ServerReason.unknown { return "\(item.title): the Mac never confirmed it, so it may have run. Check it on the Mac." }
        return code == ServerReason.answered ? answeredNote(item) : "\(item.title) wasn't sent: \(message)."
    }

    /// What already happened stays as it is here, and is written again until the disk takes it.
    private func persist() {
        do { try save() } catch {
            guard saving == nil else { return }
            saving = Task { [weak self] in
                try? await Task.sleep(for: Self.retryDelay)
                self?.saving = nil
                self?.persist()
            }
        }
    }

    private func save() throws {
        guard isOpen else { throw NotSaved() }
        guard let file else { return sweepReports() }
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        try encoder.encode(Saved(items: (old + strange).map { .raw($0) } + (returned + items).map { .own($0) }, notes: notes)).write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        sweepReports()
    }
}

extension JSONValue {
    func overlaid(_ changes: JSONValue?) -> JSONValue {
        guard case .object(var fields) = self, let changes = changes?.objectValue else { return self }
        fields.merge(changes) { $1 }
        return .object(fields)
    }
}

public enum ServerReason {
    public static let stale = "stale"
    public static let answered = "answered"
    public static let unknown = "unknown"
    public static let refused = "refused"
    public static let invalidParams = "invalid_params"
    public static let notAllowed = "not_allowed"

    static func drops(_ code: String) -> Bool {
        [stale, answered, unknown].contains(code)
    }

    static func final(_ code: String) -> Bool {
        drops(code) || [refused, invalidParams, notAllowed].contains(code)
    }
}

extension QueuedAction {
    func matches(_ other: QueuedAction) -> Bool {
        kind != .command && kind != .report && session == other.session && kind == other.kind && request == other.request
    }

    var command: String {
        switch kind {
        case .connect: TaskCommand.connectAnswer
        case .archive: TaskCommand.archive
        case .command: name ?? ""
        case .report: "report"
        }
    }

    var sendArgs: JSONValue {
        guard let seen, case .object(var fields) = args ?? .object([:]) else { return args ?? .object([:]) }
        fields["seen"] = .string(seen)
        return .object(fields)
    }

    var connectArgs: JSONValue {
        var args: [String: JSONValue] = ["request": .string(request ?? ""), "key": .string(id), "answers": .array(answers.map(\.json))]
        if let seen { args["seen"] = .string(seen) }
        return .object(args)
    }

    var archiveArgs: JSONValue {
        var args: [String: JSONValue] = ["session": .string(session), "key": .string(id), "choices": .array(choices.map(\.json))]
        if let seen { args["seen"] = .string(seen) }
        return .object(args)
    }
}

extension String {
    var nilIfEmpty: String? {
        isEmpty ? nil : self
    }
}
