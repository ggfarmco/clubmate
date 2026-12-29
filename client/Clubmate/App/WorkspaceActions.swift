import AppKit
import Foundation
import Observation

import ClubmateKit

@MainActor
@Observable
final class WorkspaceActions {
    private let supervisor: ConnectionSupervisor
    private let windows: WindowRouter
    private let sessions: SessionRegistry
    private let workspace: @MainActor (String) -> Workspace?

    init(supervisor: ConnectionSupervisor, windows: WindowRouter, sessions: SessionRegistry, workspace: @escaping @MainActor (String) -> Workspace?) {
        self.supervisor = supervisor
        self.windows = windows
        self.sessions = sessions
        self.workspace = workspace
    }

    @discardableResult
    func openFolder(in window: String?) -> Bool {
        guard let folders = Self.chooseFolders(prompt: "Open") else { return false }
        perform { [windows] client in
            let id = try await client.openFolders(folders)
            windows.open(id, in: window)
        }
        return true
    }

    @discardableResult
    func pick(_ entry: WelcomeEntry, in window: String?) -> Bool {
        switch entry {
        case .openFolder:
            return openFolder(in: window)
        case .workspace(let id):
            windows.open(id, in: window)
        }
        return true
    }

    func newHomeTerminal(in window: String?) {
        perform { [windows, sessions] client in
            let id = try await client.homeWorkspace()
            windows.open(id, in: window)
            let session = sessions.existing(id)
            session?.requestTerminal(cwd: NSHomeDirectory())
        }
    }

    func openHome(in window: String?) {
        perform { [windows] client in
            windows.open(try await client.homeWorkspace(), in: window)
        }
    }

    func addFolder(to workspaceID: String) {
        guard worksHere(workspaceID) else { return }
        guard let folders = Self.chooseFolders(prompt: "Add") else { return }
        perform { client in
            for folder in folders {
                try await client.addRepo(workspaceID, path: folder)
            }
        }
    }

    func rename(_ workspaceID: String) {
        guard worksHere(workspaceID) else { return }
        Task {
            guard let name = await TextPrompt.ask("Rename Workspace", text: workspace(workspaceID)?.name ?? "", action: "Rename"),
                  !name.trimmingCharacters(in: .whitespaces).isEmpty else { return }
            perform { client in try await client.renameWorkspace(workspaceID, name: name) }
        }
    }

    func remove(_ workspaceID: String) {
        guard worksHere(workspaceID), workspace(workspaceID)?.home != true else { return }
        Task {
            guard await Confirmation.ask(
                "Remove “\(workspace(workspaceID)?.name ?? "workspace")”?",
                detail: "Its terminals, editors and agents will stop, and it will be removed from Clubmate.",
                action: "Remove",
                destructive: true
            ) else { return }
            perform { client in try await client.deleteWorkspace(workspaceID) }
        }
    }

    func ask(_ text: String, in workspaceID: String) {
        guard let session = sessions.existing(workspaceID), let store = session.store else { return }
        windows.open(workspaceID)
        guard session.isLocal else { return session.newSession(draft: text) }
        Task {
            if let error = await store.runNew(CommandInvocation(id: "agents.new", args: .object([:])), draft: text) { session.banner.show(error.commandText) }
        }
    }

    /// Each computer changes its own workspaces.
    private func worksHere(_ workspaceID: String) -> Bool {
        guard !WorkspaceKey(workspaceID).isLocal else { return true }
        AppAlert.inform("This workspace is on another computer", detail: "Open Clubmate on that computer to change its folders or its name.")
        return false
    }

    private func perform(_ action: @escaping (CoreClient) async throws -> Void) {
        guard let client = supervisor.client else {
            return AppAlert.warning("Clubmate is not connected to its core yet.")
        }
        Task {
            do {
                try await action(client)
            } catch {
                AppAlert.warning((error as? ClubmateError)?.message ?? "\(error)")
            }
        }
    }

    private static func chooseFolders(prompt: String) -> [String]? {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = true
        panel.showsHiddenFiles = true
        panel.prompt = prompt
        guard !TestMode.current, panel.runModal() == .OK, !panel.urls.isEmpty else { return nil }
        return panel.urls.map { $0.path(percentEncoded: false) }
    }
}
