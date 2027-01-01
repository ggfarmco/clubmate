import Foundation
import os

import ClubmateProtocol

@MainActor
final class LiveScreen {
    private static let signposts = OSSignposter(subsystem: "com.clubmate.client", category: "screens")
    private static let firstPause = 0.5
    private static let maxPause = 15.0
    private static let stopDelay: Duration = .seconds(1)
    private static let frameWait: Duration = .seconds(10)
    private static let keptRows = 600
    private static let oldCopyWait: Duration = .milliseconds(500)

    let ref: ScreenRef
    let workspace: ClientWorkspace
    let presence: Bool
    private(set) var model: ScreenModel!
    var uses = 1
    var opening = 1
    /// The last online submission of a dismissible form, until the user moves on.
    var waitingSubmit: String?

    var copy: ScreenCopy?
    var local = LocalState()
    var pending: [PendingAct] = [] {
        didSet {
            let acting = pending.last { $0.isOwn && !$0.queued && !$0.answered }?.node
            if model.acting != acting { model.acting = acting }
        }
    }
    var problems: [String: String] = [:]
    var saving: Task<Void, Never>?
    var knowsPicks = false
    var appeared: [String: JSONValue] = [:]
    /// Returned texts that this opening has reported as taken.
    var told: Set<String> = []
    private(set) var frames = 0

    private(set) var rev: Int64 = 0
    private(set) var sub: String?
    private var epoch = ""
    private var at = Date.distantPast
    private(set) var loaded = false
    private var damaged = false
    private var fresh = false
    private var borrowed = false
    /// The copy is of another build of the core, whose labels can differ. It stays off the screen for a moment, since the answer is near.
    private var hidesOldCopy = false
    /// What the core said since the page opened. The stored mark only takes the old copy off the disk: the object can be there again.
    private var isGone = false
    private var stop: PluginStop?
    private var nextStop: PluginStop?
    private var stumbles = 0
    private var catching: Task<Void, Never>?
    private var stopping: Task<Void, Never>?
    private var ticking: Task<Void, Never>?

    var asking = 0
    var late: [ScreenFrame] = []
    var paging: Set<String> = []
    var unchecked: [String: [String]] = [:]
    var refreshing = false
    private var waiting: [CheckedContinuation<Void, Never>] = []

    /// This screen is a part of the list on another one.
    weak var base: LiveScreen?
    var parts: [String: (open: OpenPart, order: Int)] = [:]
    var partOrder = 0
    /// How many rows of a part the person asked for.
    var partCounts: [String: Int] = [:]
    var wantedParts: [String: (wishes: [PartWish], dropped: (Set<String>) -> Void)] = [:]
    /// The rows that the windows show as selected.
    var picks: [String: String] = [:]
    var rowSource: [String: String] = [:]
    var knownRows: Set<String> = []
    /// Picked rows that the list does not have. The next frame of the base asks again.
    var lostRows: Set<String> = []

    init(ref: ScreenRef, in workspace: ClientWorkspace, presence: Bool) {
        self.ref = ref
        self.workspace = workspace
        self.presence = presence
        model = ScreenModel(ref: ref, behaves: workspace.routes.behaviour(of: ref.route), onSet: { [weak self] in self?.set($0, $1) }, onSend: { [weak self] in self?.send($0) })
    }

    func start() {
        Task {
            let stored = await workspace.displayCopy(ref)
            let draft = try? await workspace.storage.draft(ref)
            guard uses > 0 else { return }
            if let (screen, exact) = stored {
                copy = try? ScreenCopy(body: screen.body)
                at = screen.at
                if exact {
                    (epoch, rev) = (screen.epoch, screen.rev)
                } else {
                    // The other address supplies only the body. Never acknowledge
                    // its marks or save its revision under the requested address.
                    borrowed = true
                    copy?.tree.nodes["doc"]?.props["anchor"] = ref.params["anchor"].map(JSONValue.string)
                }
            }
            let typed = local
            if let draft { local = local.over(LocalState(draft: draft)) }
            loaded = true
            if typed != LocalState() { saveDraft() }
            hideOldCopy()
            queued(workspace.entries)
            draw()
            catchUp()
        }
    }

    private func hideOldCopy() {
        guard let copy, let line = workspace.line, copy.build != line.build, !isPart, stop == nil else { return }
        hidesOldCopy = true
        Task {
            try? await Task.sleep(for: Self.oldCopyWait)
            showOldCopy()
        }
    }

    private func showOldCopy() {
        guard hidesOldCopy else { return }
        hidesOldCopy = false
        if uses > 0 { draw() }
    }

    func end() {
        waitingSubmit = nil
        stopCatching()
        isGone = false
        tick(false)
        releaseParts()
        if let copy { local.leave(copy.tree.state) }
        local.forgetSecrets(in: copy?.tree)
        saveDraft()
        defer { leaveLine() }
        guard let copy else { return }
        for list in copy.tree.nodes.values where list.isTranscript && list.end && list.children.count > Self.keptRows {
            let last = list.children.count - Self.keptRows
            let row = model.readingRows[list.id].flatMap { anchor in
                list.index(anchor) ?? list.children.firstIndex { row in
                    row.props["group"]?.stringValue == anchor || row.id + "/actions" == anchor
                }
            }
            let start = row.map { min(last, max(0, $0 - Self.keptRows / 2)) } ?? last
            copy.tree.cut(list, to: start..<(start + Self.keptRows))
        }
        if sub == nil { keep() }
    }

    private func releaseParts() {
        guard !isPart else { return }
        workspace.parts.release(self)
        copy?.tree.root.map { Materialiser.forget($0) }
    }

    private func stopCatching() {
        catching?.cancel()
        catching = nil
        runs()
    }

    private func runs() {
        stopping?.cancel()
        (stopping, stop, nextStop) = (nil, nil, nil)
    }

    func leaveLine() {
        if let sub { workspace.line?.leave(sub) }
        unsubscribed()
    }

    private func unsubscribed() {
        if sub != nil {
            keep()
            sub = nil
        }
        unchecked = [:]
        wake()
    }

    func lineCame() {
        stumbles = 0
        catchUp()
        draw()
        tick(copy?.tree.root?.drawn?.ticks == true)
    }

    var isOpening: Bool { uses > 0 && presence && sub == nil && !isGone && stop == nil && stopping == nil && stumbles == 0 }

    func lineLost() {
        waitingSubmit = nil
        stopCatching()
        model.refusal = nil
        unsubscribed()
        local.forgetSecrets(in: copy?.tree)
        hidesOldCopy = false
        settleTree()
    }

    func envChanged() {
        copy?.tree.root.map { Materialiser.refresh($0) }
        draw()
        reopen()
    }

    func latest() {
        fresh = true
        reopen()
    }

    func retry() {
        stumbles = 0
        isGone = false
        model.refusal = nil
        reopen()
    }

    private func reopen() {
        leaveLine()
        catching?.cancel()
        catching = nil
        catchUp()
    }

    func pluginChanged(_ plugin: ClientPlugin) {
        if plugin.state == "running" {
            runs()
            if sub == nil {
                stumbles = 0
                reopen()
            }
            return showStatus()
        }
        stopped(plugin)
    }

    private func stopped(_ plugin: ClientPlugin?) {
        nextStop = PluginStop(plugin: plugin?.id ?? "", state: plugin.map { $0.state == "running" ? "stopped" : $0.state } ?? "stopped", lastError: plugin?.lastError ?? "")
        if stop != nil {
            stop = nextStop
            return showStatus()
        }
        guard stopping == nil else { return }
        stopping = Task {
            try? await Task.sleep(for: Self.stopDelay)
            guard !Task.isCancelled else { return }
            (stopping, stop) = (nil, nextStop)
            showStatus()
        }
    }

    func showStatus() {
        let status: ScreenStatus = if isGone {
            .gone
        } else if let stop {
            .stopped(stop)
        } else if sub != nil {
            .live
        } else if !loaded || workspace.line != nil {
            .loading
        } else {
            copy == nil ? .missing : .copy(since: at)
        }
        guard model.status != status else { return }
        model.status = status
        base?.partChanged(self)
    }

    private func catchUp() {
        defer { showStatus() }
        guard loaded, uses > 0, catching == nil, sub == nil, let line = workspace.line else { return }
        catching = Task {
            while !Task.isCancelled {
                if stumbles > 1 {
                    try? await Task.sleep(for: .seconds(min(Self.maxPause, Self.firstPause * pow(2, Double(min(stumbles, 8) - 2)))))
                    guard !Task.isCancelled else { return }
                }
                if await open(on: line) { break }
                showOldCopy()
            }
            guard !Task.isCancelled else { return }
            catching = nil
            if sub == nil, !isGone { catchUp() }
        }
    }

    private func open(on line: ClientLine) async -> Bool {
        let whole = damaged || fresh || borrowed
        let have = whole ? nil : copy?.have
        let opened: ScreenOpened
        do {
            opened = try await line.open(workspace.ask(ref, have: have, presence: presence))
        } catch {
            guard !Task.isCancelled else { return true }
            return refused(error)
        }
        guard !Task.isCancelled, line.isUp, uses > 0 else {
            line.leave(opened.sub)
            return true
        }
        do {
            copy = try ScreenCopy(opened, over: copy, build: line.build)
        } catch {
            line.leave(opened.sub)
            damaged = true
            stumbles += 1
            return false
        }
        (damaged, fresh, borrowed, isGone, hidesOldCopy) = (false, false, false, false, false)
        model.refusal = nil
        runs()
        (epoch, rev, sub, at) = (opened.epoch, opened.rev, opened.sub, workspace.now())
        keep()
        dropAnswered()
        told = []
        takeReturned()
        settleTree()
        showStatus()
        line.follow(opened.sub) { [weak self] in self?.take($0) }
        fetchMissing(all: opened.reset == nil)
        return true
    }

    private func refused(_ error: any Error) -> Bool {
        guard let error = error as? ChannelError, case .refused(let code, let reason, let message) = error else {
            stumbles += 1
            return false
        }
        switch reason {
        case "gone":
            isGone = true
            (copy, model.tree, model.refusal, model.goneReason) = (nil, nil, nil, message)
            workspace.keep(ScreenCopy.gone, at: workspace.now(), for: ref)
            model.goneOnPress = pending.contains { $0.pressed != nil }
            workspace.parts.release(self)
            showStatus()
            return true
        case "stopped":
            stopped(workspace.line?.plugin(of: ref.route))
        case _ where code == CoreLine.deniedCode:
            // The person may not see this any more, so nothing of it stays here. What they typed does.
            (copy, model.tree) = (nil, nil)
            workspace.parts.release(self)
            borrowed = false
            workspace.keep(ScreenCopy.gone, at: workspace.now(), for: ref)
            model.refusal = AccessWords.refused("this page", message)
            base?.partLost(self)
        default:
            if stumbles > 0 { model.refusal = message }
            // The computer keeps no more screens for this connection. Other failures, such as a plugin that starts, pass.
            if code == CoreLine.invalidCode { base?.partLost(self) }
        }
        stumbles += 1
        return false
    }

    private func take(_ frame: ScreenFrame) {
        guard frame.sub == sub else { return }
        let taking = Self.signposts.beginInterval("frame")
        defer { Self.signposts.endInterval("frame", taking) }
        let resets = frame.reset == true
        if !resets, frame.epoch == epoch, frame.rev <= rev { return }
        guard !resets, frame.epoch == epoch, frame.base == rev else { return stale() }
        do {
            try copy?.apply(frame.ops ?? [], frame.marks)
        } catch {
            damaged = true
            return stale()
        }
        rev = frame.rev
        lostRows = []
        frames += 1
        stumbles = 0
        if asking > 0 { late.append(frame) }
        let change = StorageChange.Frame(ref: ref, epoch: epoch, base: frame.base, rev: frame.rev, ops: frame.ops ?? [], marks: frame.marks)
        workspace.write { try await $0.apply(change) }
        dropAnswered()
        takeReturned()
        settleTree()
        wake()
        fetchMissing(all: false)
    }

    private func stale() {
        stumbles += 1
        leaveLine()
        catchUp()
    }

    func keep() {
        if sub != nil { at = workspace.now() }
        guard let copy, !damaged, !borrowed else { return }
        workspace.keep(copy.body, epoch: epoch, rev: rev, at: at, for: ref)
    }

    func saveDraft() {
        if loaded, !workspace.isEnded, !workspace.isReplaced(self) { workspace.storage.type(ref, local.draft) }
    }

    func reached(_ wanted: Int64, on asked: String) async -> Bool {
        guard sub == asked, rev < wanted else { return sub == asked }
        let overdue = Task {
            try? await Task.sleep(for: Self.frameWait)
            if !Task.isCancelled, sub == asked, rev < wanted { stale() }
        }
        defer { overdue.cancel() }
        while sub == asked, rev < wanted {
            await withCheckedContinuation { waiting.append($0) }
        }
        return sub == asked
    }

    private func wake() {
        let all = waiting
        waiting = []
        all.forEach { $0.resume() }
    }

    func settleTree() {
        copy?.tree.root.map { Materialiser.refresh($0) }
        draw()
    }

    func draw() {
        defer { showStatus() }
        if let meta = copy?.tree.meta {
            let (title, page) = (meta["title"]?.stringValue, meta["defaultParam"]?.stringValue)
            if model.title != title { model.title = title }
            if model.defaultParam != page { model.defaultParam = page }
        }
        guard !hidesOldCopy, let copy, let root = copy.tree.root, root.drawn == nil || model.tree == nil else { return }
        let drawing = Self.signposts.beginInterval("draw")
        defer { Self.signposts.endInterval("draw", drawing) }
        let overlay = pending.reduce(into: [:]) { all, act in all.merge(act.overlay) { $0 + $1 } }
        model.tree = Materialiser(tree: copy.tree, local: local, assemble: { [unowned self] in assemble(&$0) }, overlay: overlay, problems: problems, sending: Set(pending.filter { !$0.queued && !$0.answered }.map(\.node)), env: workspace.env, now: workspace.now()).draw()
        model.revision += 1
        tick(root.drawn?.ticks == true)
        base?.partChanged(self)
        claimParts()
    }

    private func tick(_ on: Bool) {
        guard on != (ticking != nil) else { return }
        ticking?.cancel()
        ticking = nil
        guard on else { return }
        ticking = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                guard !Task.isCancelled, let self, let root = copy?.tree.root else { return }
                Materialiser.refresh(root, ticking: true)
                draw()
            }
        }
    }
}
