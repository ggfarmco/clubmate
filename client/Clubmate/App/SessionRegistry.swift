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
    private var sessions: [String: WorkspaceSession] = [:]
    private var following: Task<Void, Never>?

    init(supervisor: ConnectionSupervisor, settings: AppSettings, launchCache: LaunchCache, takeOverBrowser: @escaping @MainActor (String) -> Bool = { _ in false }, openPluginSettings: @escaping @MainActor (String) -> Void = { _ in }, decideIn: @escaping @MainActor (String) -> Void = { _ in }, openMoved: @escaping @MainActor (String, MovedPlace, Bool) -> Void = { _, _, _ in }, voiceSounds: @escaping @MainActor () -> Bool = { true }, screens: @escaping @MainActor (String) -> WorkspaceScreens? = { _ in nil }, workspace: @escaping @MainActor (String) -> Workspace?) {
        self.supervisor = supervisor
        self.settings = settings
        self.launchCache = launchCache
        self.takeOverBrowser = takeOverBrowser
        self.openPluginSettings = openPluginSettings
        self.decideIn = decideIn
        self.openMoved = openMoved
        self.voiceSounds = voiceSounds
        self.screens = screens
        self.workspace = workspace
    }

    func existing(_ workspaceID: String) -> WorkspaceSession? {
        sessions[workspaceID]
    }

    var all: [WorkspaceSession] {
        Array(sessions.values)
    }

    var stores: [WorkspaceUIStore] {
        sessions.values.compactMap(\.store)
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
        for session in sessions.values {
            adopt(session, client)
        }
    }

    private func open(_ workspaceID: String) {
        let session = WorkspaceSession(workspaceID: workspaceID, launchRecord: launchCache.record(workspaceID), voiceSounds: voiceSounds, screens: { [screens] in screens(workspaceID) }) { [workspace] in workspace(workspaceID) }
        sessions[workspaceID] = session
        session.screens?.isOpen = true
        if let client = supervisor.client { adopt(session, client) }
    }

    private func adopt(_ session: WorkspaceSession, _ client: CoreClient) {
        guard let store = session.adopt(client, settings, launchCache) else { return }
        store.takeOverBrowser = takeOverBrowser
        store.openPluginSettings = openPluginSettings
        store.decideIn = decideIn
        store.openMoved = { [openMoved] place, restored in openMoved(session.workspaceID, place, restored) }
        supervisor.attach(store)
        Task { await session.voice.loadConversation(connect: true) }
    }
}
