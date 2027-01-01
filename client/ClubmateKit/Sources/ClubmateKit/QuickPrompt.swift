import Foundation
import Observation

import ClubmateProtocol

public enum QuickPromptPhase: Hashable, Sendable {
    case writing
    case opening(session: String)
    case refused(String)
    case silent(session: String)
}

@MainActor
public struct QuickPromptScreen {
    let open: @MainActor (String) -> OpeningSession?
    let shows: @MainActor (String) -> Bool
    let fieldShown: @MainActor () -> Bool
    let returned: @MainActor (_ here: Bool, _ reason: String) -> Void
    let reveal: @MainActor (String) -> Void

    public init(
        open: @escaping @MainActor (String) -> OpeningSession?,
        shows: @escaping @MainActor (String) -> Bool,
        fieldShown: @escaping @MainActor () -> Bool,
        returned: @escaping @MainActor (_ here: Bool, _ reason: String) -> Void,
        reveal: @escaping @MainActor (String) -> Void
    ) {
        self.open = open
        self.shows = shows
        self.fieldShown = fieldShown
        self.returned = returned
        self.reveal = reveal
    }
}

/// A start from this field that the computer refused. Its row in the queue holds the only copy of the text.
public struct QuickRefusal: Sendable {
    public let id: String
    let thought: CaptureThought
    let reason: String

    /// Nil for a request of another page: a quick entry names its session after its request.
    public init?(id: String, session: String, text: String, reason: String) {
        guard id.hasPrefix(Self.prefix) else { return nil }
        let thought = CaptureThought(id: String(id.dropFirst(Self.prefix.count)), text: text, kind: .session)
        guard thought.session == session else { return nil }
        self.id = id
        self.thought = thought
        self.reason = reason
    }

    private static let prefix = "rq_"

    public static func request(_ thought: CaptureThought) -> String { prefix + thought.id.lowercased() }
}

@MainActor
public struct QuickQueue {
    let refused: @MainActor () -> [QuickRefusal]
    let drop: @MainActor (String) async throws -> Void

    public init(refused: @escaping @MainActor () -> [QuickRefusal], drop: @escaping @MainActor (String) async throws -> Void) {
        self.refused = refused
        self.drop = drop
    }
}

@MainActor
@Observable
public final class QuickPrompt {
    public private(set) var draft: CaptureDraft {
        didSet { if draft != oldValue { store.save(draft) } }
    }
    private var known: (screen: String?, place: QuickPlace)?
    private var sending: String?
    private var block: String?

    @ObservationIgnored private let store: CaptureDraftStore
    @ObservationIgnored private let caller: CaptureCaller
    @ObservationIgnored private let screen: QuickPromptScreen
    @ObservationIgnored private var calls: Set<String> = []
    @ObservationIgnored private var again: CaptureThought?
    @ObservationIgnored private let queue: QuickQueue?
    /// The sessions whose page waits for the answer, and those whose page the user looked at when the refusal came.
    @ObservationIgnored private var waits: Set<String> = []
    @ObservationIgnored private var here: Set<String> = []
    @ObservationIgnored private var reconciling = false

    public init(store: CaptureDraftStore, caller: CaptureCaller, screen: QuickPromptScreen, queue: QuickQueue? = nil) {
        self.store = store
        self.caller = caller
        self.screen = screen
        self.queue = queue
        var restored = store.load()
        let asked = Self.asked(restored)
        restored.held += restored.queue.filter { !asked.contains($0.session) }.map { CaptureHeld($0, $0.attempted ? .unknown($0) : .unsent) }
        restored = Self.pruned(restored)
        draft = restored
        if restored != store.load() { store.save(restored) }
    }

    public var text: String {
        get { draft.text }
        set {
            guard newValue != draft.text else { return }
            block = nil
            var next = draft
            next.text = newValue
            if CaptureText.trimmed(newValue).isEmpty { closed() }
            if Self.session(of: next.trouble) == nil || CaptureText.trimmed(newValue).isEmpty { next.trouble = nil }
            draft = Self.pruned(next, sending)
        }
    }

    public var place: QuickPlace? {
        guard let known, known.screen == caller.worktree() else { return nil }
        return known.place
    }

    public var starting: Bool { sending != nil }

    public var phase: QuickPromptPhase {
        if let sending { return .opening(session: sending) }
        guard let trouble = draft.trouble else { return block.map { .refused($0) } ?? .writing }
        return Self.session(of: trouble).map { .silent(session: $0) } ?? .refused(block ?? trouble.text)
    }

    public var trouble: String? {
        sending == nil ? block ?? draft.trouble?.text : nil
    }

    public var ready: Bool {
        guard !CaptureText.trimmed(draft.text).isEmpty else { return false }
        switch phase {
        case .writing, .refused: return true
        case .opening, .silent: return false
        }
    }

    public func opened() {
        known = nil
    }

    public func refresh() async {
        await reconcile()
        let screen = caller.worktree()
        if let place = await caller.place(screen) {
            known = (screen, place)
            block = nil
        }
        for session in draft.held.compactMap({ Self.session(of: $0.trouble) }) where !calls.contains(session) && Self.session(of: draft.trouble) != session {
            if await caller.find(session) == true { finish(session) }
        }
        guard case .silent(let session) = phase, !calls.contains(session), await caller.find(session) == true else { return }
        if case .silent(session) = phase { arrive(session) }
    }

    /// Keep the original text until the common outbox has taken responsibility for it.
    /// `put` returns the wait for the session: its page is open before the session exists.
    public func enqueue(_ put: @escaping @MainActor (CaptureThought) async throws -> @MainActor () async -> Bool) {
        guard ready else { return }
        let thought = CaptureThought(text: draft.text, kind: .session, worktree: worktree)
        sending = thought.session
        block = nil
        Task {
            do {
                let made = try await put(thought)
                if draft.text == thought.text {
                    text = ""
                    if screen.fieldShown(), let opening = screen.open(thought.session) { wait(for: made, thought.session, opening) }
                }
            } catch {
                block = error.localizedDescription
            }
            sending = nil
            await reconcile()
        }
    }

    private func wait(for made: @escaping @MainActor () async -> Bool, _ session: String, _ opening: OpeningSession) {
        waits.insert(session)
        Task {
            let created = await made()
            if !created, screen.shows(session) { here.insert(session) }
            opening.done(created)
            waits.remove(session)
            await reconcile()
            here.remove(session)
        }
    }

    /// Gives each refused text of the queue back to the draft, and only then takes its row out of the queue.
    public func reconcile() async {
        guard let queue, !reconciling else { return }
        reconciling = true
        defer { reconciling = false }
        var failed: Set<String> = []
        while let refused = queue.refused().first(where: { !failed.contains($0.id) && $0.thought.session != sending && !waits.contains($0.thought.session) }) {
            if draft.returned?.contains(refused.id) != true {
                var next = Self.adding(refused.thought, Self.refusal(refused.reason), to: draft)
                next.returned = (next.returned ?? []) + [refused.id]
                draft = Self.pruned(next, sending)
                screen.returned(here.remove(refused.thought.session) != nil, refused.reason)
            }
            store.settle()
            do {
                try await queue.drop(refused.id)
            } catch {
                failed.insert(refused.id)
                continue
            }
            var next = draft
            next.returned?.removeAll { $0 == refused.id }
            if next.returned?.isEmpty == true { next.returned = nil }
            draft = next
        }
    }

    public func sendAgain(commands: [String]) {
        guard case .silent(let session) = phase, !CaptureText.trimmed(draft.text).isEmpty else { return }
        block = blocked(commands)
        guard block == nil else { return }
        let thought = Self.thought(session, draft.text, worktree: worktree)
        sending = session
        again = thought
        guard !calls.contains(session) else { return }
        Task { await resend(thought) }
    }

    public func closed() {
        guard again != nil else { return }
        again = nil
        sending = nil
    }

    public func putBack(_ id: String) {
        guard sending == nil, let held = draft.held.first(where: { $0.id == id }) else { return }
        var next = draft
        next.held.removeAll { $0.id == id }
        if !CaptureText.trimmed(next.text).isEmpty {
            next.held.append(CaptureHeld(text: next.text, kind: .session, trouble: next.trouble))
        }
        next.text = held.text
        block = nil
        next.trouble = nil
        if let session = Self.session(of: held.trouble) {
            next.trouble = held.trouble
            if !next.queue.contains(where: { $0.session == session }) { next.queue.append(Self.thought(session, held.text)) }
        }
        draft = Self.pruned(next)
    }

    /// Keeps a text of another field under “Not sent”.
    public func hold(_ text: String) {
        draft.held.append(CaptureHeld(text: text, kind: .session, trouble: .unsent))
    }

    public func discard(_ id: String) {
        var next = draft
        next.held.removeAll { $0.id == id }
        draft = Self.pruned(next, sending)
    }

    private var worktree: String? {
        place.flatMap { $0.worktree.isEmpty ? nil : $0.worktree } ?? caller.worktree()
    }

    private func blocked(_ commands: [String]) -> String? {
        if !caller.connected() { return "Clubmate’s core is not running" }
        if commands.isEmpty { return "Clubmate is still starting" }
        return commands.contains(CaptureCaller.command) ? nil : CaptureTrouble.off(CaptureKind.session.plugin)
    }

    private func send(_ thought: CaptureThought) {
        var thought = thought
        thought.attempted = true
        var next = draft
        if next.text == thought.text { next.text = "" }
        next.trouble = nil
        next.queue.removeAll { $0.session == thought.session }
        next.queue.append(thought)
        draft = next
        sending = thought.session
        Task { await start(thought) }
    }

    private func start(_ thought: CaptureThought) async {
        let session = thought.session
        let opening = screen.open(session)
        calls.insert(session)
        let call = Task { await caller.start(thought) }
        let first = await caller.within(caller.limit) { await call.value }
        guard case .failure(let error) = first else {
            opening?.done(true)
            return finish(session)
        }
        let found = await caller.find(session)
        if found == true {
            opening?.done(true)
            let here = screen.shows(session)
            finish(session)
            if here { screen.reveal(session) }
            return
        }
        let here = screen.shows(session)
        opening?.done(false)
        let trouble = found == false ? Self.refusal(error) ?? .unknown(thought) : .unknown(thought)
        giveBack(thought, trouble)
        screen.returned(here, trouble.text)
        if error == .timeout {
            let late = await call.value
            await settle(thought, late)
        } else {
            calls.remove(session)
        }
    }

    private func settle(_ thought: CaptureThought, _ late: Result<JSONValue, ClubmateError>) async {
        let session = thought.session
        var found: Bool? = true
        if case .failure = late { found = await caller.find(session) }
        if found == true { return arrive(session) }
        calls.remove(session)
        if let again, again.session == session { return await resend(again) }
        if found == false, case .failure(let error) = late, let refusal = Self.refusal(error), Self.session(of: draft.trouble) == session {
            var next = draft
            next.trouble = refusal
            draft = Self.pruned(next, sending)
        }
    }

    private func resend(_ thought: CaptureThought) async {
        let found = await caller.find(thought.session)
        if found == true { return arrive(thought.session) }
        guard again?.id == thought.id else { return }
        again = nil
        guard found == false else {
            sending = nil
            return
        }
        send(thought)
    }

    private func arrive(_ session: String) {
        let waited = sending == session || Self.session(of: draft.trouble) == session
        finish(session)
        if waited, screen.fieldShown() { screen.reveal(session) }
    }

    private func finish(_ session: String) {
        calls.remove(session)
        if again?.session == session { again = nil }
        if sending == session { sending = nil }
        var next = draft
        let text = next.queue.first { $0.session == session }?.text
        next.queue.removeAll { $0.session == session }
        next.held.removeAll { Self.session(of: $0.trouble) == session && $0.text == text }
        for index in next.held.indices where Self.session(of: next.held[index].trouble) == session { next.held[index].trouble = .unsent }
        if Self.session(of: next.trouble) == session {
            next.trouble = nil
            if next.text == text { next.text = "" }
        }
        draft = next
    }

    private func giveBack(_ thought: CaptureThought, _ trouble: CaptureTrouble) {
        sending = nil
        draft = Self.pruned(Self.adding(thought, trouble, to: draft))
    }

    /// What the user typed since then stays in the field.
    private static func adding(_ thought: CaptureThought, _ trouble: CaptureTrouble, to draft: CaptureDraft) -> CaptureDraft {
        var next = draft
        if CaptureText.trimmed(next.text).isEmpty {
            next.text = thought.text
            next.trouble = trouble
        } else {
            next.held.append(CaptureHeld(thought, trouble))
        }
        return next
    }

    private static func thought(_ session: String, _ text: String, worktree: String? = nil) -> CaptureThought {
        var thought = CaptureThought(id: String(session.dropFirst(AgentSessionID.prefix.count)), text: text, kind: .session, worktree: worktree)
        thought.attempted = true
        return thought
    }

    private static func asked(_ draft: CaptureDraft) -> Set<String> {
        Set(([draft.trouble] + draft.held.map(\.trouble)).compactMap { session(of: $0) })
    }

    private static func pruned(_ draft: CaptureDraft, _ sending: String? = nil) -> CaptureDraft {
        var next = draft
        let asked = asked(draft)
        next.queue.removeAll { $0.session != sending && !asked.contains($0.session) }
        return next
    }

    private static func session(of trouble: CaptureTrouble?) -> String? {
        guard let open = trouble?.open, open.kind == .session else { return nil }
        return open.id
    }

    private static func refusal(_ error: ClubmateError) -> CaptureTrouble? {
        guard case .rpc = error else { return nil }
        return refusal(error.commandText.contains("unknown command") ? CaptureTrouble.off(CaptureKind.session.plugin) : error.commandText)
    }

    private static func refusal(_ reason: String) -> CaptureTrouble {
        CaptureTrouble(text: reason, short: reason)
    }
}

extension WindowShell {
    public var startTree: SDUINode? {
        guard let activity, activity == AgentsSection.startActivity || activity == ActivityID.main(AgentsSection.id),
              let list = slot(AgentsSection.sidebarSlot)?.tree else { return nil }
        return list.children.last(where: { $0.type == "empty" }) ?? SDUINode(type: "empty")
    }

    public var showsStart: Bool {
        guard let tree = startTree else { return false }
        return tree.type == "empty" && tree.string("title") == nil && tree.string("icon") == nil && tree.children.isEmpty && tree.bool("loading") != true
    }

    public func continueRows() async -> [PaletteThing] {
        var known: [PaletteKind: [PaletteThing]] = [:]
        for kind in RecentThings.continued where paletteKinds.contains(kind) {
            known[kind] = try? await names(kind)
        }
        return recents.continueRows(known)
    }
}
