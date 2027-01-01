import Foundation

import ClubmateShared

public struct PaletteEntry: Hashable, Sendable {
    public let id: String
    public let title: String
    public let detail: String
    /// Stands after every other command while the text does not name its place.
    public let last: Bool

    public init(id: String, title: String, detail: String, last: Bool = false) {
        self.id = id
        self.title = title
        self.detail = detail
        self.last = last
    }
}

public enum CommandPalette {}

public struct PaletteWorkspace: Hashable, Sendable {
    public let id: String
    public let name: String
    public let home: Bool

    public init(id: String, name: String, home: Bool = false) {
        self.id = id
        self.name = name
        self.home = home
    }
}

public struct PaletteFolder: Hashable, Sendable {
    public let path: String
    public let repo: Bool

    public init(path: String, repo: Bool) {
        self.path = path
        self.repo = repo
    }

    public var name: String { URL(fileURLWithPath: path).lastPathComponent }
}

public enum FolderAction: String, Hashable, Sendable, CaseIterable {
    case cleanUp
    case addRepos
    case remove
    case reveal
    case editor
    case terminal
    case newSession

    static let editorRow = "folder.editor"

    public var rowAction: String? {
        switch self {
        case .editor: Self.editorRow
        case .terminal: "folder.terminal"
        case .newSession: "folder.newSession"
        default: nil
        }
    }
}

public struct PaletteRunning: Hashable, Sendable {
    public struct Thing: Hashable, Sendable {
        public let id: String
        public let name: String

        public init(id: String, name: String) {
            self.id = id
            self.name = name
        }
    }

    public let terminals: [Thing]

    public init(terminals: [Thing] = []) {
        self.terminals = terminals
    }
}

public struct PaletteWorktree: Hashable, Sendable {
    public let path: String
    public let name: String
    let last: Bool

    public init(path: String, name: String, last: Bool = false) {
        self.path = path
        self.name = name
        self.last = last
    }

    public static func rows(in sidebar: SDUINode?) -> [PaletteWorktree] {
        AgentsSection.tree(sidebar)?.treeRoots().map { PaletteWorktree(path: $0.path, name: $0.name) } ?? []
    }

    /// Each worktree once, with the name that Agents gives it: the one on the screen, those of Agents, the folders, then the others that git knows.
    static func all(_ worktrees: [Worktree], listed: [PaletteWorktree], folders: [PaletteFolder], current: String?) -> [PaletteWorktree] {
        let folders = folders.map { PaletteWorktree(path: $0.path, name: $0.name) }
        let names = Dictionary(listed.map { (TerminalInstances.path($0.path), $0.name) }) { first, _ in first }
        let places = [current].compactMap(\.self) + (listed + folders).map(\.path)
        let order = Dictionary(places.enumerated().map { (TerminalInstances.path($1), $0) }) { first, _ in first }
        let repos = Set(worktrees.map(\.repo)).count
        var taken: Set<String> = []
        var known: [(order: Int, row: PaletteWorktree)] = []
        var others: [PaletteWorktree] = []
        func add(_ row: PaletteWorktree, at keys: [String]) {
            if let first = keys.compactMap({ order[$0] }).min() { known.append((first, row)) } else { others.append(row) }
        }
        for tree in worktrees {
            let root = TerminalInstances.path(tree.root), path = TerminalInstances.path(tree.path)
            guard taken.insert(root).inserted else { continue }
            let folder = URL(fileURLWithPath: tree.repo).lastPathComponent
            add(PaletteWorktree(path: tree.root, name: names[root] ?? names[path] ?? (repos > 1 ? "\(folder) · \(tree.name)" : tree.name)), at: [root, path])
        }
        taken.formUnion(worktrees.map { TerminalInstances.path($0.path) })
        for row in listed + folders {
            let key = TerminalInstances.path(row.path)
            if taken.insert(key).inserted { add(row, at: [key]) }
        }
        let front = known.sorted { $0.order < $1.order }.map(\.row)
        return front.prefix(leading) + (front.dropFirst(leading) + others).map { PaletteWorktree(path: $0.path, name: $0.name, last: true) }
    }

    private static let leading = 8
}

public enum PaletteAction: Hashable, Sendable {
    case command(String)
    case section(String)
    case toggleSidebar
    case toggleChat
    case hideChat
    case openFolder
    case openHome
    case newHomeTerminal
    case renameWorkspace
    case closeWorkspace
    case removeWorkspace
    case moveWorkspaceToNewWindow
    case switchWorkspace(String)
    case switchBranch
    case newWorktree
    case addFolder
    case showFolders
    case removeWorktree
    case openDoc
    case pairDevice
    case capture
    case materials
    case checkConnection
    case usageLimits
    case queued
    case editor(String)
    case folder(FolderAction, String)
    case closeTerminal(String)
    case session(String)

    public static let pairCommand = "remote.invite"

    /// These read a path, start a program or change the folders: they work only in a workspace of this Mac.
    public var needsThisMac: Bool {
        switch self {
        case .folder(let action, _): action != .newSession
        case .renameWorkspace, .removeWorkspace, .switchBranch, .newWorktree, .removeWorktree, .addFolder, .closeTerminal: true
        default: false
        }
    }

    private static let fixed: [PaletteAction] = [
        .toggleChat, .hideChat, .toggleSidebar, .openFolder, .openHome, .newHomeTerminal,
        .renameWorkspace, .closeWorkspace, .removeWorkspace, .moveWorkspaceToNewWindow,
        .switchBranch, .newWorktree, .addFolder, .showFolders, .removeWorktree, .openDoc, .pairDevice, .capture, .materials, .checkConnection, .usageLimits, .queued,
    ]

    public init?(entryID: String) {
        if let id = entryID.dropPrefix("command:") {
            self = .command(id)
        } else if let id = entryID.dropPrefix("section:") {
            self = .section(id)
        } else if let id = entryID.dropPrefix("workspace:") {
            self = .switchWorkspace(id)
        } else if let id = entryID.dropPrefix("close-terminal:") {
            self = .closeTerminal(id)
        } else if let id = entryID.dropPrefix("session:") {
            self = .session(id)
        } else if let id = entryID.dropPrefix("editor:") {
            self = .editor(id)
        } else if let rest = entryID.dropPrefix("folder:"), let colon = rest.firstIndex(of: ":"), let action = FolderAction(rawValue: String(rest[..<colon])) {
            self = .folder(action, String(rest[rest.index(after: colon)...]))
        } else if let action = Self.fixed.first(where: { $0.entryID == entryID }) {
            self = action
        } else {
            return nil
        }
    }

    public var entryID: String {
        switch self {
        case .command(let id): "command:\(id)"
        case .section(let id): "section:\(id)"
        case .switchWorkspace(let id): "workspace:\(id)"
        case .editor(let id): "editor:\(id)"
        case .folder(let action, let path): "folder:\(action.rawValue):\(path)"
        case .closeTerminal(let id): "close-terminal:\(id)"
        case .session(let id): "session:\(id)"
        case .toggleSidebar: "toggle-sidebar"
        case .toggleChat: "toggle-chat"
        case .hideChat: "hide-chat"
        case .openFolder: "open-folder"
        case .openHome: "open-home"
        case .newHomeTerminal: "new-home-terminal"
        case .renameWorkspace: "rename-workspace"
        case .closeWorkspace: "close-workspace"
        case .removeWorkspace: "remove-workspace"
        case .moveWorkspaceToNewWindow: "move-workspace-to-new-window"
        case .switchBranch: "switch-branch"
        case .newWorktree: "new-worktree"
        case .addFolder: "add-folder"
        case .showFolders: "show-folders"
        case .removeWorktree: "remove-worktree"
        case .openDoc: "open-doc"
        case .pairDevice: "pair-device"
        case .capture: "capture"
        case .materials: "materials"
        case .checkConnection: "check-connection"
        case .usageLimits: "usage-limits"
        case .queued: "queued"
        }
    }
}

extension CommandPalette {
    public static func entries(commands: [Command], sections: [SectionInfo], sidebar: Bool, chat: Bool = false, hideChat: Bool = false, materials: Bool = false, workspaces: [PaletteWorkspace] = [], active: String? = nil, worktrees: [Worktree] = [], editors: [EditorCommand] = [], keys: [String: String]? = nil, folders: [PaletteFolder] = [], foldersList: Bool = false, rows: [PaletteWorktree] = [], current: String? = nil, opensEditor: Bool = false, running: PaletteRunning = PaletteRunning(), session: SDUINode? = nil, pluginKeys: [String: String] = [:], label: (Shortcut) -> String? = { $0.labels.first }) -> [PaletteEntry] {
        let commandEntries = commands.filter { !$0.hidden && $0.running }.map {
            PaletteEntry(id: PaletteAction.command($0.id).entryID, title: $0.title, detail: pluginKeys[$0.id] ?? pluginName($0, sections: sections))
        }
        let keys = keys ?? SectionHosting.railKeys(sections)
        let sectionEntries = SectionHosting.rail(sections).map { section in
            PaletteEntry(id: PaletteAction.section(section.id).entryID, title: "Go to \(section.title)", detail: keys[section.id] ?? "")
        }
        let chatEntries = (chat ? [PaletteEntry(id: PaletteAction.toggleChat.entryID, title: "Toggle chat", detail: label(AppShortcuts.toggleChat) ?? "")] : []) + (hideChat ? [PaletteEntry(id: PaletteAction.hideChat.entryID, title: "Hide chat column", detail: "")] : [])
        let sidebarEntries = sidebar ? [PaletteEntry(id: PaletteAction.toggleSidebar.entryID, title: "Toggle sidebar", detail: label(AppShortcuts.toggleSidebar) ?? "")] : []
        let docEntries = commands.contains { $0.id == DocsPicker.listCommand } ? [PaletteEntry(id: PaletteAction.openDoc.entryID, title: "Open doc", detail: label(AppShortcuts.openDoc) ?? "")] : []
        let captureEntries = [PaletteEntry(id: PaletteAction.capture.entryID, title: "Quick session", detail: label(AppShortcuts.capture) ?? "")]
        let materialsEntries = materials ? [PaletteEntry(id: PaletteAction.materials.entryID, title: "Materials", detail: "Answers and documents of this session")] : []
        let pairEntries = commands.contains { $0.id == PaletteAction.pairCommand } ? [PaletteEntry(id: PaletteAction.pairDevice.entryID, title: "Pair iPhone or iPad", detail: "Remote")] : []
        let linkEntries = [
            PaletteEntry(id: PaletteAction.checkConnection.entryID, title: "Check connection", detail: ""),
            PaletteEntry(id: PaletteAction.usageLimits.entryID, title: UsageWords.title, detail: ""),
            PaletteEntry(id: PaletteAction.queued.entryID, title: "Queued", detail: "Actions that wait to be sent"),
        ]
        let editorEntries = editors.map { PaletteEntry(id: PaletteAction.editor($0.id).entryID, title: $0.title, detail: $0.detail) }
        return commandEntries + sectionEntries + chatEntries + sidebarEntries + captureEntries + sessionEntries(session) + materialsEntries + docEntries + pairEntries + linkEntries + editorEntries + workspaceEntries(workspaces, active: active, foldersList: foldersList, label: label) + worktreeEntries(worktrees) + rowEntries(PaletteWorktree.all(worktrees, listed: rows, folders: folders, current: current), editor: opensEditor) + folderEntries(folders, workspace: workspaces.first { $0.id == active }?.name) + runningEntries(running)
    }

    public static func sessionMenu(_ header: SDUINode?) -> [(title: String, entry: SDUIMenuEntry)] {
        guard let header, header.headerMaterials != nil else { return [] }
        return header.titleMenu.flatMap { entry in
            entry.children.isEmpty ? [(entry.label, entry)] : entry.children.filter { !$0.action.hasPrefix(folderActions) }.map { ("\(entry.label) › \($0.label)", $0) }
        }.filter { !$0.1.disabled }
    }

    private static let folderActions = "folder."

    private static func sessionEntries(_ header: SDUINode?) -> [PaletteEntry] {
        sessionMenu(header).map { PaletteEntry(id: PaletteAction.session($0.entry.id).entryID, title: $0.title, detail: header?.string("title") ?? "") }
    }

    private static func runningEntries(_ running: PaletteRunning) -> [PaletteEntry] {
        running.terminals.map { PaletteEntry(id: PaletteAction.closeTerminal($0.id).entryID, title: "Close terminal", detail: $0.name) }
    }

    private static func rowEntries(_ rows: [PaletteWorktree], editor: Bool) -> [PaletteEntry] {
        rows.flatMap { row in
            (editor ? [PaletteEntry(id: PaletteAction.folder(.editor, row.path).entryID, title: "Open in editor", detail: row.name, last: row.last)] : []) + [
                PaletteEntry(id: PaletteAction.folder(.terminal, row.path).entryID, title: "Open terminal", detail: row.name, last: row.last),
                PaletteEntry(id: PaletteAction.folder(.newSession, row.path).entryID, title: "New session in worktree", detail: row.name, last: row.last),
            ]
        }
    }

    private static func folderEntries(_ folders: [PaletteFolder], workspace: String?) -> [PaletteEntry] {
        guard let workspace else { return [] }
        return folders.flatMap { folder in
            var entries: [PaletteEntry] = []
            if folder.repo {
                entries.append(PaletteEntry(id: PaletteAction.folder(.cleanUp, folder.path).entryID, title: "Clean up worktrees", detail: folder.name))
            } else {
                entries.append(PaletteEntry(id: PaletteAction.folder(.addRepos, folder.path).entryID, title: "Add repos", detail: folder.name))
            }
            entries.append(PaletteEntry(id: PaletteAction.folder(.remove, folder.path).entryID, title: "Remove \(folder.name) from \(workspace)", detail: folder.name))
            entries.append(PaletteEntry(id: PaletteAction.folder(.reveal, folder.path).entryID, title: "Reveal in Finder", detail: folder.name))
            return entries
        }
    }

    private static func pluginName(_ command: Command, sections: [SectionInfo]) -> String {
        if !command.pluginName.isEmpty { return command.pluginName }
        return sections.filter { $0.plugin == command.plugin }.min { $0.order < $1.order }?.title ?? command.plugin.prefix(1).uppercased() + command.plugin.dropFirst()
    }

    private static func worktreeEntries(_ worktrees: [Worktree]) -> [PaletteEntry] {
        guard !worktrees.isEmpty else { return [] }
        var entries = [
            PaletteEntry(id: PaletteAction.switchBranch.entryID, title: "Switch branch", detail: ""),
            PaletteEntry(id: PaletteAction.newWorktree.entryID, title: "New worktree", detail: ""),
        ]
        if worktrees.contains(where: { !$0.main }) {
            entries.append(PaletteEntry(id: PaletteAction.removeWorktree.entryID, title: "Remove worktree", detail: ""))
        }
        return entries
    }

    private static func workspaceEntries(_ workspaces: [PaletteWorkspace], active: String?, foldersList: Bool, label: (Shortcut) -> String?) -> [PaletteEntry] {
        var entries = [
            PaletteEntry(id: PaletteAction.openFolder.entryID, title: "Open folder", detail: label(AppShortcuts.openFolder) ?? ""),
            PaletteEntry(id: PaletteAction.openHome.entryID, title: "Open Home", detail: label(AppShortcuts.openHome) ?? ""),
            PaletteEntry(id: PaletteAction.newHomeTerminal.entryID, title: "New home terminal", detail: label(AppShortcuts.newHomeTerminal) ?? ""),
        ]
        guard let active, workspaces.contains(where: { $0.id == active }) else { return entries }
        entries += [
            PaletteEntry(id: PaletteAction.renameWorkspace.entryID, title: "Rename workspace", detail: ""),
            PaletteEntry(id: PaletteAction.closeWorkspace.entryID, title: "Close workspace", detail: ""),
        ]
        if let workspace = workspaces.first(where: { $0.id == active }), !workspace.home {
            if foldersList { entries.append(PaletteEntry(id: PaletteAction.showFolders.entryID, title: "Folders of \(workspace.name)", detail: "")) }
            entries.append(PaletteEntry(id: PaletteAction.addFolder.entryID, title: "Add a folder to \(workspace.name)", detail: ""))
            entries.append(PaletteEntry(id: PaletteAction.removeWorkspace.entryID, title: "Remove workspace", detail: ""))
        }
        if workspaces.count > 1 {
            entries.append(PaletteEntry(id: PaletteAction.moveWorkspaceToNewWindow.entryID, title: "Move workspace to new window", detail: ""))
        }
        return entries + workspaces.filter { $0.id != active }.map {
            PaletteEntry(id: PaletteAction.switchWorkspace($0.id).entryID, title: "Switch to \($0.name)", detail: "")
        }
    }
}

private extension String {
    func dropPrefix(_ prefix: String) -> String? {
        hasPrefix(prefix) ? String(dropFirst(prefix.count)) : nil
    }
}
