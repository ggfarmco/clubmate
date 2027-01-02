import Foundation
import Observation

import ClubmateKit

@MainActor
final class SessionRegistry {
    private let supervisor: ConnectionSupervisor
    private let settings: AppSettings
    private let launchCache: LaunchCache
    private let workspace: @MainActor (String) -> Workspace?
    private let takeOverBrowser: @MainActor (String) -> Bool
    private let openPluginSettings: @MainActor (String) -> Void
    private let decideIn: @MainActor (String) -> Void
    private let openMoved: @MainActor (String, MovedPlace, Bool) -> Void
    private let voiceSounds: @MainActor () -> Bool
    private let screens: @MainActor (String) -> WorkspaceScreens?
    /// The client of another computer, by the key of its workspace.
    private let remote: @MainActor (String) -> CoreClient?
    private var sessions: [String: WorkspaceSession] = [:]
    private var following: Task<Void, Never>?

    init(supervisor: ConnectionSupervisor, settings: AppSettings, launchCache: LaunchCache, takeOverBrowser: @escaping @MainActor (String) -> Bool = { _ in false }, openPluginSettings: @escaping @MainActor (String) -> Void = { _ in }, decideIn: @escaping @MainActor (String) -> Void = { _ in }, openMoved: @escaping @MainActor (String, MovedPlace, Bool) -> Void = { _, _, _ in }, voiceSounds: @escaping @MainActor () -> Bool = { true }, screens: @escaping @MainActor (String) -> WorkspaceScreens? = { _ in nil }, remote: @escaping @MainActor (String) -> CoreClient? = { _ in nil }, workspace: @escaping @MainActor (String) -> Workspace?) {
        self.supervisor = supervisor
        self.settings = settings
        self.launchCache = launchCache
        self.takeOverBrowser = takeOverBrowser
        self.openPluginSettings = openPluginSettings
        self.decideIn = decideIn
        self.openMoved = openMoved
        self.voiceSounds = voiceSounds
        self.screens = screens
        self.remote = remote
        self.workspace = workspace
    }

    func existing(_ workspaceID: String) -> WorkspaceSession? {
        sessions[workspaceID]
    }

    var all: [WorkspaceSession] {
        Array(sessions.values)
    }

    /// The supervisor of the core of this Mac has only these.
    var localStores: [WindowShell] {
        sessions.values.compactMap(\.store).filter(\.isLocal)
    }

    func sync(_ layout: WindowLayout) {
        for workspace in layout.workspaces where sessions[workspace] == nil {
            open(workspace)
        }
        for (workspace, session) in sessions where SurfaceDeckPolicy.shouldCloseDeck(workspace: workspace, layout: layout) {
            sessions[workspace] = nil
            session.screens?.isOpen = false
            session.deck.closeAll()
            Task { await session.close() }
        }
        front(layout)
        guard following == nil else { return }
        following = Task { [weak self] in
            for await _ in Observations({ layout.windows.map(\.active) }) { self?.front(layout) }
        }
    }

    private func front(_ layout: WindowLayout) {
        let shown = Set(layout.windows.compactMap(\.active))
        for (workspace, session) in sessions { session.screens?.isFront = shown.contains(workspace) }
    }

    func adopt(_ client: CoreClient) {
        for session in sessions.values where WorkspaceKey(session.workspaceID).isLocal { adopt(session, client) }
    }

    /// The plugins of another computer changed: its windows read them again.
    func adopt(_ client: CoreClient, of computer: String) {
        for session in sessions.values where WorkspaceKey(session.workspaceID).computer == computer {
            if let store = session.store { Task { await store.attach(client) } } else { adopt(session, client) }
        }
    }

    private func open(_ workspaceID: String) {
        let session = WorkspaceSession(workspaceID: workspaceID, launchRecord: launchCache.record(workspaceID), voiceSounds: voiceSounds, screens: { [screens] in screens(workspaceID) }) { [workspace] in workspace(workspaceID) }
        sessions[workspaceID] = session
        session.screens?.isOpen = true
        if let client = WorkspaceKey(workspaceID).isLocal ? supervisor.client : remote(workspaceID) { adopt(session, client) }
    }

    private func adopt(_ session: WorkspaceSession, _ client: CoreClient) {
        guard let store = session.adopt(client, settings, launchCache) else { return }
        store.takeOverBrowser = takeOverBrowser
        store.openPluginSettings = openPluginSettings
        store.decideIn = decideIn
        store.openMoved = { [openMoved] place, restored in openMoved(session.workspaceID, place, restored) }
        store.openPassage = { [weak session] thread in
            guard let screens = session?.screens else { return }
            screens.openDoc(screens.screen(PassageEntry.route, [PassageEntry.param: thread]))
        }
        store.passageShown = { [weak session] in
            session?.screens?.doc.flatMap { PassageEntry.thread(of: PageRoute($0.route, $0.params)) }
        }
        guard store.isLocal else {
            Task { await store.attach(client) }
            return
        }
        supervisor.attach(store)
        Task { await session.voice.loadConversation(connect: true) }
    }
}
