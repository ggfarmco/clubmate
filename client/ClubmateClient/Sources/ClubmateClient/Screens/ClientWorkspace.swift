import Foundation

import ClubmateProtocol

@MainActor
public final class ClientWorkspace {
    private static let readBatch = 16

    public let ref: WorkspaceRef
    public private(set) var env: ScreenEnv
    public private(set) var line: ClientLine?

    /// The screens of this workspace as the computer named them last. An open screen follows a change.
    public var routes = ClientRoutes() {
        didSet {
            guard routes != oldValue else { return }
            for screen in screens.values {
                let behaves = routes.behaviour(of: screen.ref.route)
                if screen.model.behaves != behaves { screen.model.behaves = behaves }
            }
        }
    }

    let caps: ScreenCaps?
    let storage: any ClientStorage
    let queue: any ActionQueue
    let parts: TreeParts
    let now: () -> Date
    let onEffect: (ScreenModel, ScreenEffect) -> Void

    private var screens: [ScreenRef: LiveScreen] = [:]
    private(set) var entries: [QueuedAction] = []
    private(set) var knowsQueue = false
    private(set) var isEnded = false
    private var writing: Task<Void, Never>?
    private var listening: Task<Void, Never>?

    public init(ref: WorkspaceRef, env: ScreenEnv, caps: ScreenCaps?, storage: any ClientStorage, queue: any ActionQueue, parts: TreeParts = TreeParts(), now: @escaping () -> Date = { Date() }, onEffect: @escaping (ScreenModel, ScreenEffect) -> Void) {
        self.ref = ref
        self.env = env
        self.caps = caps
        self.storage = storage
        self.queue = queue
        self.parts = parts
        self.now = now
        self.onEffect = onEffect
        let changes = queue.changes(of: ref.computer)
        listening = Task { [weak self] in
            for await change in changes { self?.queueChanged(change) }
        }
    }

    deinit {
        listening?.cancel()
    }

    /// The computer is gone from this client: a press that comes late must not reach the next pairing with it.
    public func end() {
        guard !isEnded else { return }
        for screen in screens.values {
            screen.saveDraft()
            parts.release(screen)
        }
        isEnded = true
        listening?.cancel()
        disconnect()
    }

    public static func caps(nodes: [String: Int]) -> ScreenCaps {
        // Both board renderers read column children directly, outside node dispatch.
        var nodes = nodes
        if nodes["board"] != nil { nodes["boardColumn"] = 1 }
        return ScreenCaps(nodes: nodes, expr: Expression.operations, fns: Expression.functions)
    }

    public func connect(_ line: ClientLine) {
        guard !isEnded, line !== self.line, line.isUp, line.signedIn.computer.id == ref.computer else { return }
        disconnect()
        self.line = line
        line.watch(self)
        for screen in screens.values { screen.lineCame() }
    }

    public func disconnect() {
        guard let line else { return }
        line.unwatch(self)
        for screen in screens.values { screen.leaveLine() }
        lineEnded(line)
    }

    func lineEnded(_ line: ClientLine) {
        guard line === self.line else { return }
        self.line = nil
        for screen in screens.values { screen.lineLost() }
    }

    func admitted() {
        for screen in screens.values { screen.takeReturned() }
    }

    func pluginChanged(_ plugin: ClientPlugin) {
        for screen in screens.values where line?.plugin(of: screen.ref.route)?.id == plugin.id { screen.pluginChanged(plugin) }
    }

    var isOpening: Bool { line != nil && screens.values.contains(where: \.isOpening) }

    public func open(_ ref: ScreenRef) -> ScreenModel { open(ref, presence: true) }

    func open(_ ref: ScreenRef, presence: Bool) -> ScreenModel {
        if let screen = screens[ref] {
            screen.uses += 1
            if screen.uses == 1 {
                screen.opening += 1
                screen.lineCame()
            }
            return screen.model
        }
        let screen = LiveScreen(ref: ref, in: self, presence: presence)
        screens[ref] = screen
        screen.start()
        return screen.model
    }

    func part(_ ref: ScreenRef, of base: LiveScreen) -> LiveScreen {
        _ = open(ref, presence: false)
        let screen = screens[ref]!
        screen.base = base
        return screen
    }

    /// The parts of a long list that a view with folds of its own shows. `dropped` names the rows that have to fold: a computer sends only some parts at once.
    public func want(_ parts: [PartWish], on ref: ScreenRef, by owner: String, dropped: @escaping (Set<String>) -> Void) {
        screens[ref]?.want(parts, by: owner, dropped: dropped)
    }

    /// A long list holds the path to the row that a view shows as selected.
    public func pick(_ row: String?, on ref: ScreenRef, by owner: String) {
        screens[ref]?.pick(row, by: owner)
    }

    public func close(_ ref: ScreenRef) {
        guard let screen = screens[ref], screen.uses > 0 else { return }
        screen.uses -= 1
        guard screen.uses == 0 else { return }
        screen.end()
        release(screen)
    }

    func release(_ screen: LiveScreen) {
        if screen.uses == 0, !screen.isActing, !isReplaced(screen) { screens[screen.ref] = nil }
    }

    /// A closed screen can still wait for an answer while the same page is open again as a new screen.
    func isReplaced(_ screen: LiveScreen) -> Bool {
        screens[screen.ref].map { $0 !== screen } ?? false
    }

    public func set(env: ScreenEnv) {
        guard env != self.env else { return }
        self.env = env
        for screen in screens.values { screen.envChanged() }
    }

    public func more(_ ref: ScreenRef, list: String, _ edge: PageEdge) async {
        await screens[ref]?.more(list, edge)
    }

    public func latest(_ ref: ScreenRef) {
        screens[ref]?.latest()
    }

    public func appear(_ ref: ScreenRef) {
        screens[ref]?.appear()
    }

    /// Resolve a visible button without performing the press or opening a sheet.
    public func presentedSheet(on model: ScreenModel, button: String) -> ScreenRef? {
        guard model.status == .live, let screen = screens[model.ref], screen.model === model,
              let sheet = screen.presentedSheet(button), model.tree?.node(button) != nil else { return nil }
        return sheet
    }

    public func retry(_ ref: ScreenRef) {
        screens[ref]?.retry()
    }

    public func finish(_ call: NativeCall, on ref: ScreenRef, value: JSONValue?) {
        screens[ref]?.finish(call, value)
    }

    public func discard(_ ref: ScreenRef) {
        screens[ref]?.discard()
    }

    public func blob(_ blob: String, of ref: ScreenRef) async throws -> (data: Data, type: String?) {
        var data = Data()
        while true {
            guard let line, let sub = screens[ref]?.sub else { throw ChannelError.notSent }
            let part: BlobAnswer = try await line.call("ui.blob", BlobRequest(sub: sub, ref: blob, offset: Int64(data.count)))
            data.append(part.data)
            if Int64(data.count) >= part.size { return (data, part.type) }
            guard !part.data.isEmpty else { throw ChannelError.lost }
        }
    }

    private func queueChanged(_ change: QueueChange) {
        let old = entries
        knowsQueue = true
        entries = change.entries.filter { $0.act.workspace == ref.workspace }
        let ids = Set(entries.map(\.id))
        for action in old where !ids.contains(action.id) {
            let place = ScreenRef(workspace: ref, route: action.act.route, params: action.act.params ?? [:])
            switch (screens[place], change.done[action.id]) {
            case (let screen, let answer?) where answer.existingSession(for: action.act):
                if let screen { Task { await screen.reportDraftReturned(action.act, answer) } }
            case (let screen?, let answer?): screen.settled(action.id, answer)
            case (let screen?, nil): Task { await screen.undone(action.id) }
            case (nil, let answer?): Task { await landed(action.act, answer, in: place) }
            case (nil, nil): break
            }
            for screen in screens.values where screen.ref != place {
                if let answer = change.done[action.id] { screen.settled(action.id, answer) } else { Task { await screen.undone(action.id) } }
            }
        }
        for screen in screens.values { screen.queued(entries) }
    }

    private func landed(_ act: ScreenAct, _ answer: ScreenActed, in place: ScreenRef) async {
        guard let draft = try? await storage.draft(place), screens[place] == nil else { return }
        var local = LocalState(draft: draft)
        local.landed(act, answer)
        storage.type(place, local.draft)
    }

    public func flush() async throws {
        await writing?.value
        try await storage.flush()
    }

    func write(_ work: @escaping @Sendable (any ClientStorage) async throws -> Void) {
        writing = Task { [storage, writing] in
            await writing?.value
            try? await work(storage)
        }
    }

    func displayCopy(_ ref: ScreenRef) async -> (screen: StoredScreen, exact: Bool)? {
        guard routes.behaviour(of: ref.route).copies else { return await stored(ref).map { ($0, true) } }
        await writing?.value
        return try? await storage.documentCopy(ref)
    }

    func stored(_ ref: ScreenRef) async -> StoredScreen? {
        await writing?.value
        return try? await storage.screen(ref)
    }

    func keep(_ body: JSONValue, epoch: String? = nil, rev: Int64 = 0, at: Date, for ref: ScreenRef) {
        let screen = StoredScreen(body: body, epoch: epoch ?? "read-" + UUID().uuidString, rev: rev, at: at)
        write { try await $0.keep(screen, for: ref) }
    }

    @discardableResult
    public func fetch(_ refs: [ScreenRef]) async throws -> [ScreenRef] {
        let read = try await read(refs)
        var skipped = read.skipped
        for ref in read.large where try await !fetchLarge(ref) { skipped.append(ref) }
        return skipped
    }

    func fetchLarge(_ ref: ScreenRef) async throws -> Bool {
        guard let line else { return false }
        guard screens[ref] == nil else { return true }
        let held = await stored(ref).flatMap { try? ScreenCopy(body: $0.body) }
        let at = now()
        do {
            let opened = try await line.open(ask(ref, have: held?.have, presence: false))
            line.leave(opened.sub)
            guard let copy = try? ScreenCopy(opened, over: held, build: line.build) else { return false }
            if screens[ref] == nil { keep(copy.body, epoch: opened.epoch, rev: opened.rev, at: at, for: ref) }
            return true
        } catch {
            _ = try Self.refusal(error)
            forget(ref, on: error)
            return false
        }
    }

    func read(_ refs: [ScreenRef]) async throws -> (skipped: [ScreenRef], large: [ScreenRef]) {
        var large: [ScreenRef] = []
        var left = refs.filter { $0.workspace == ref && screens[$0] == nil }
        var skipped: [ScreenRef] = []
        while let line, !left.isEmpty {
            let asked = Array(left.prefix(Self.readBatch))
            var copies: [ScreenCopy?] = []
            for ref in asked {
                let held = await stored(ref)
                copies.append(held.flatMap { try? ScreenCopy(body: $0.body) })
            }
            let wanted = zip(asked, copies).map { ReadRequest.Screen(route: $0.route, params: $0.params, have: $1?.have) }
            let asking = now()
            let answer: ReadAnswer
            do {
                answer = try await line.call("ui.read", ReadRequest(workspace: ref.workspace, env: env, caps: caps, screens: wanted))
            } catch {
                let reason = try Self.refusal(error)
                let plugin = line.plugin(of: asked[0].route)?.id
                let refused = left.filter { $0 == asked[0] || ["stopped", "unknown"].contains(reason) && plugin != nil && line.plugin(of: $0.route)?.id == plugin }
                skipped += refused
                forget(asked[0], on: error)
                left.removeAll(where: refused.contains)
                continue
            }
            for (at, screen) in answer.screens.enumerated() where at < asked.count && screens[asked[at]] == nil {
                if screen.large == true { large.append(asked[at]) } else { keep(screen, of: asked[at], over: copies[at], build: line.build, at: asking) }
            }
            let next = min(answer.next ?? asked.count, asked.count)
            if next == 0 { skipped.append(asked[0]) }
            left.removeFirst(max(next, 1))
        }
        return (skipped + left, large)
    }

    private static func refusal(_ error: any Error) throws -> String? {
        guard let error = error as? ChannelError else { return nil }
        guard case .refused(_, let reason, _) = error else { throw error }
        return reason
    }

    /// A page that the person may not see any more leaves this device.
    private func forget(_ ref: ScreenRef, on error: any Error) {
        guard case ChannelError.refused(CoreLine.deniedCode, _, _) = error else { return }
        keep(ScreenCopy.gone, at: now(), for: ref)
    }

    private func keep(_ answer: ReadAnswer.Screen, of ref: ScreenRef, over held: ScreenCopy?, build: String, at: Date) {
        if answer.gone == true { return keep(ScreenCopy.gone, at: at, for: ref) }
        var copy = held
        if let reset = answer.reset {
            copy = try? ScreenCopy(reset: reset, marks: answer.marks)
        } else if (try? copy?.apply(answer.ops ?? [], answer.marks)) == nil {
            copy = nil
        }
        copy?.build = build
        if let copy { keep(copy.body, at: at, for: ref) }
    }

    func ask(_ ref: ScreenRef, have: ScreenHave?, presence: Bool) -> ScreenOpen {
        ScreenOpen(workspace: ref.workspace.workspace, route: ref.route, params: ref.params, env: env, caps: caps, presence: presence, have: have)
    }
}
