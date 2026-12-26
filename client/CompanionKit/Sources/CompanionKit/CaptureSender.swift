import Foundation
import Observation

import ClubmateProtocol

@MainActor
@Observable
public final class CaptureSender {
    public static let composer = "capture"

    public let computer: String
    public let workspace: String
    public let model: CaptureModel
    public var caret: Int?
    public private(set) var handed: String?
    private let queue: ActionQueue
    private let mac: @MainActor () -> String
    @ObservationIgnored private let queues: @MainActor () -> Bool
    @ObservationIgnored private let flush: @MainActor () -> Void
    @ObservationIgnored private let sleep: @Sendable (Duration) async throws -> Void
    @ObservationIgnored private var pushing = false
    @ObservationIgnored private let drafts: Drafts

    @MainActor
    private final class Drafts {
        var store: CaptureDraftStore?
        var isOpen = true

        init(_ store: CaptureDraftStore?) { self.store = store }
    }

    init(
        computer: String,
        workspace: String,
        runner: any CommandRunner,
        queue: ActionQueue,
        drafts: UserDefaults?,
        mac: @escaping @MainActor () -> String,
        queues: @escaping @MainActor () -> Bool,
        flush: @escaping @MainActor () -> Void,
        sleep: @escaping @Sendable (Duration) async throws -> Void
    ) {
        self.computer = computer
        self.workspace = workspace
        self.queue = queue
        self.mac = mac
        self.queues = queues
        self.flush = flush
        self.sleep = sleep
        let store = Drafts(drafts.map { CaptureDraftStore(defaults: $0, workspace: Self.key(computer, workspace)) })
        self.drafts = store
        model = CaptureModel(
            draft: store.store?.load() ?? CaptureDraft(),
            save: { store.store?.save($0) },
            propose: { text, kinds in
                (try? await runner.command(CaptureAsk.propose, workspace: workspace, args: CaptureAsk.args(text, kinds))).flatMap(CaptureAsk.kind)
            },
            look: { board in
                let args = board.map { JSONValue.object(["board": .string($0)]) }
                return try? await runner.command(CaptureAsk.look, workspace: workspace, args: args).decode(CaptureLook.self)
            }
        )
    }

    /// The computer was forgotten: an answer that comes late does not bring the draft back, and nothing goes in the queue.
    func end() {
        (drafts.store, drafts.isOpen) = (nil, false)
    }

    static func key(_ computer: String, _ workspace: String) -> String {
        computer + "|" + workspace
    }

    static func belongs(_ key: String, to computer: String) -> Bool {
        key.hasPrefix(computer + "|")
    }

    private var items: [QueuedAction] {
        queue.items.filter { $0.isCaptured && $0.computer == computer && $0.workspace == workspace }
    }

    private var failed: [QueuedAction] {
        items.filter { $0.failure != nil }
    }

    public var lines: [CaptureLine] {
        let sending = items.filter { $0.failure == nil }.compactMap(Self.thought).map(CaptureLine.sending)
        let held = failed.compactMap(held).map(CaptureLine.held)
        return model.lines.reversed().filter { if case .sent = $0 { true } else { false } } + sending + held + model.draft.held.map(CaptureLine.held)
    }

    public func opened(picking kind: CaptureKind? = nil) {
        model.offline = queues()
        model.opened(picking: kind)
        adopt()
    }

    public func submit() {
        guard let thought = model.submit() else { return }
        do {
            guard drafts.isOpen else { throw RemoteError.unauthorized }
            try queue.enqueue(Self.item(thought, computer: computer, workspace: workspace))
        } catch {
            return model.giveBack(CaptureHeld(thought, .refused(thought, (error as? RemoteError)?.message ?? error.localizedDescription)))
        }
        caret = nil
        push()
    }

    private func push() {
        guard !queues() else { return }
        flush()
        guard !pushing else { return }
        pushing = true
        Task {
            while !queues(), items.contains(where: { $0.failure == nil && $0.nextTry == nil }) {
                do { try await sleep(ActionQueue.retryDelay) } catch { break }
                if !queues() { flush() }
            }
            pushing = false
        }
    }

    public func insert(_ dictated: String) {
        let next = Dictation.insert(dictated, into: model.text, at: caret)
        model.text = next.text
        caret = next.caret
    }

    public func putBack(_ id: String) throws {
        guard let item = failed.first(where: { $0.id == id }) else { return model.putBack(id) }
        guard let held = held(item) else { return }
        try queue.takeBack(id) {
            model.giveBack(held)
            model.putBack(held.id)
            drafts.store?.settle()
        }
    }

    func landed(_ landed: Landed) {
        guard let thought = Self.thought(landed.item) else { return }
        model.settle(thought, .sent(landed.result))
    }

    func cancelled(_ item: QueuedAction) {
        guard let held = held(item) else { return }
        model.giveBack(held)
        drafts.store?.settle()
    }

    /// The app stopped while it gave this back: the text may be in the field already.
    func returned(_ item: QueuedAction) {
        if model.text != item.text, !model.draft.held.contains(where: { $0.id == item.id }) { cancelled(item) }
    }

    public func closed() {
        model.closed()
    }

    public func handOver() {
        handed = model.isBlank ? nil : model.text
    }

    public func takeHanded() -> String? {
        defer { handed = nil }
        return handed
    }

    public func adopt() {
        guard model.isOpen, model.isBlank, !model.occupied, let oldest = failed.first else { return }
        try? putBack(oldest.id)
    }

    public func clear(_ text: String) {
        model.clear(text)
    }

    private func held(_ item: QueuedAction) -> CaptureHeld? {
        guard let thought = Self.thought(item) else { return nil }
        guard let failure = item.failure else { return CaptureHeld(id: thought.id, text: thought.text, kind: thought.kind, board: thought.board) }
        return CaptureHeld(thought, failure == QueuedAction.checkOnMac ? .lost(thought, on: mac()) : .refused(thought, failure))
    }

    static func item(_ thought: CaptureThought, computer: String, workspace: String) -> QueuedAction {
        let title = switch thought.kind {
        case .card: "Send to the board \(AgentsStore.quoted(thought.title))"
        case .task: "Add “\(thought.title)”"
        case .session: "New session \(AgentsStore.quoted(CaptureText.trimmed(thought.text)))"
        }
        var item = QueuedAction(computer: computer, workspace: workspace, command: thought.command, args: .object(thought.args), target: QueuedAction.captureTarget + thought.id, title: title, text: thought.text)
        item.id = thought.id
        return item
    }

    static func thought(_ item: QueuedAction) -> CaptureThought? {
        guard item.isCaptured, let text = item.text, let kind = CaptureKind.allCases.first(where: { CaptureThought(text: "", kind: $0).command == item.command }) else { return nil }
        return CaptureThought(id: item.id, text: text, kind: kind, board: item.args?["board"]?.stringValue, worktree: item.args?["worktree"]?.stringValue)
    }
}

extension CaptureTrouble {
    static func lost(_ thought: CaptureThought, on mac: String) -> CaptureTrouble {
        let open = switch thought.kind {
        case .card: CaptureOpen(kind: .card, id: thought.board ?? "", place: true, label: "Open board")
        case .task: CaptureOpen(kind: .task, id: "", place: true, label: "Open Backlog")
        case .session: CaptureOpen(kind: .session, id: "", place: true, label: "Open Agents")
        }
        return CaptureTrouble(text: "\(mac) stopped answering. It may have gone through: check before you send it again.", short: "\(mac) stopped answering", open: open)
    }
}

extension CompanionModel {
    public func capture(computer: String, workspace: String) -> CaptureSender? {
        let key = CaptureSender.key(computer, workspace)
        if let existing = captures[key] { return existing }
        guard let connection = connections[computer] else { return nil }
        let sender = CaptureSender(computer: computer, workspace: workspace, runner: connection, queue: queue, drafts: cursors, mac: { [weak connection] in connection?.computer.name ?? "The Mac" }, queues: { [weak connection] in connection?.queues ?? true }, flush: { [weak self, weak connection] in
            if let self, let connection { self.flushQueue(connection) }
        }, sleep: sleep)
        captures[key] = sender
        return sender
    }

    func forgetCaptures(computer: String, keeping workspaces: [String] = []) {
        let kept = Set(workspaces.map { CaptureSender.key(computer, $0) })
        let gone = { (key: String) in CaptureSender.belongs(key, to: computer) && !kept.contains(key) }
        for (key, sender) in captures where gone(key) { sender.end() }
        captures = captures.filter { !gone($0.key) }
        if let cursors { CaptureDraftStore.remove(from: cursors, where: gone) }
    }
}
