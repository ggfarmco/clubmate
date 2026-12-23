import Foundation
import Observation

import ClubmateProtocol

@MainActor
@Observable
public final class EntryLoad: LaunchLoad {
    public private(set) var ready = false
    @ObservationIgnored private let store: AgentsStore
    @ObservationIgnored private let session: String?
    @ObservationIgnored private var task: Task<Void, Never>?

    public init(_ destination: Destination, store: AgentsStore) {
        self.store = store
        if case .session(let id) = destination { session = id } else { session = nil }
        if let session { store.watch(session) }
        task = Task { [weak self] in
            let loaded: Bool
            switch destination {
            case .session(let id):
                await store.loadTranscript(id, incremental: true)
                loaded = store.transcripts[id] != nil && store.transcriptErrors[id] == nil
            case .run(let id):
                await store.loadRun(id)
                loaded = store.runs[id] != nil && store.runErrors[id] == nil
            default:
                loaded = false
            }
            guard !Task.isCancelled else { return }
            self?.ready = loaded
        }
    }

    public func cancel() {
        task?.cancel()
        handOver()
    }

    public func handOver() {
        if let session { store.unwatch(session) }
    }
}

@MainActor
public final class PageLoad: LaunchLoad {
    private struct Before {
        let page: String?
        let rev: Int64?
    }

    private let ui: WorkspaceUI
    private let page: String
    private let sidebar: String
    private let main: String
    private let owner = UUID()
    private var before: Before?
    private var task: Task<Void, Never>?

    public init(_ target: NotifyOpen, ui: WorkspaceUI) {
        self.ui = ui
        page = target.page
        sidebar = target.section + ".sidebar"
        main = target.section + ".main"
        ui.show([sidebar, main], owner: owner)
        task = Task { [weak self] in await self?.load() }
    }

    public var ready: Bool {
        guard PhoneSections.pageReady(page, sidebar: ui.view(sidebar)), let shown = ui.view(main), let before else { return false }
        return before.page == page || before.rev != shown.rev
    }

    public func cancel() {
        let loading = task
        loading?.cancel()
        Task { [self] in
            await loading?.value
            await putBack()
            ui.hide(owner: owner)
        }
    }

    public func handOver() {
        ui.handOver(owner: owner)
    }

    private func load() async {
        let views = Observations { [ui, sidebar] in ui.view(sidebar) != nil }
        for await listed in views where listed { break }
        guard !Task.isCancelled else { return }
        before = Before(page: PhoneSections.selected(in: ui.view(sidebar)), rev: ui.view(main)?.rev)
        await ui.select(page, in: sidebar)
    }

    private func putBack() async {
        guard let kept = before?.page, kept != page, let list = ui.view(sidebar).flatMap({ PhoneSections.list(in: $0.tree) }), let id = list.id else { return }
        let selected = list.string("selected")
        guard selected == page || selected == kept else { return }
        _ = try? await ui.send(slot: sidebar, nodeId: id, action: "select", value: .string(kept))
    }
}
