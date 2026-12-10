import Foundation

public struct PaletteEntry: Hashable, Sendable {
    public let id: String
    public let title: String
    public let detail: String

    public init(id: String, title: String, detail: String) {
        self.id = id
        self.title = title
        self.detail = detail
    }
}

public enum CommandPalette {
    public static func rank(_ entries: [PaletteEntry], query: String) -> [PaletteEntry] {
        FuzzyRank.rank(entries, query: query, text: \.title)
    }
}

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
    case nvim
    case terminal
    case newSession

    public var rowAction: String? {
        switch self {
        case .nvim: "folder.nvim"
        case .terminal: "folder.terminal"
        case .newSession: "folder.newSession"
        default: nil
        }
    }
}

public struct PaletteParts: Hashable, Sendable {
    public struct Thing: Hashable, Sendable {
        public let id: String
        public let name: String

        public init(id: String, name: String) {
            self.id = id
            self.name = name
        }
    }

    public let close: String?
    public let nvims: [Thing]
    public let terminals: [Thing]

    public init(close: String? = nil, nvims: [Thing] = [], terminals: [Thing] = []) {
        self.close = close
        self.nvims = nvims
        self.terminals = terminals
    }
}

public struct PaletteWorktree: Hashable, Sendable {
    public let path: String
    public let name: String

    public init(path: String, name: String) {
        self.path = path
        self.name = name
    }

    public static func rows(in tree: SDUINode?) -> [PaletteWorktree] {
        func visit(_ items: [SDUITreeItem]) -> [PaletteWorktree] {
            items.flatMap { item in
                var rows: [PaletteWorktree] = []
                if let root = RowSplit.worktree(item.id), root.hasPrefix("/") { rows.append(PaletteWorktree(path: root, name: item.item.label)) }
                return rows + visit(item.children)
            }
        }
        var seen = Set<String>()
        return visit(tree?.treeItems() ?? []).filter { seen.insert($0.path).inserted }
    }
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
    case editor(String)
    case folder(FolderAction, String)
    case closePart
    case quitNvim(String)
    case closeTerminal(String)

    public static let pairCommand = "remote.pair"

    private static let fixed: [PaletteAction] = [
        .toggleChat, .hideChat, .toggleSidebar, .openFolder, .openHome, .newHomeTerminal,
        .renameWorkspace, .closeWorkspace, .removeWorkspace, .moveWorkspaceToNewWindow,
        .switchBranch, .newWorktree, .addFolder, .showFolders, .removeWorktree, .openDoc, .pairDevice, .closePart,
    ]

    public init?(entryID: String) {
        if let id = entryID.dropPrefix("command:") {
            self = .command(id)
        } else if let id = entryID.dropPrefix("section:") {
            self = .section(id)
        } else if let id = entryID.dropPrefix("workspace:") {
            self = .switchWorkspace(id)
        } else if let root = entryID.dropPrefix("quit-nvim:") {
            self = .quitNvim(root)
        } else if let id = entryID.dropPrefix("close-terminal:") {
            self = .closeTerminal(id)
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
        case .quitNvim(let root): "quit-nvim:\(root)"
        case .closeTerminal(let id): "close-terminal:\(id)"
        case .closePart: "close-part"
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
        }
    }
}

extension CommandPalette {
    public static func entries(commands: [Command], sections: [SectionInfo], sidebar: Bool, chat: Bool = false, hideChat: Bool = false, workspaces: [PaletteWorkspace] = [], active: String? = nil, worktrees: [Worktree] = [], editors: [EditorCommand] = [], keys: [String: String]? = nil, folders: [PaletteFolder] = [], foldersList: Bool = false, rows: [PaletteWorktree] = [], parts: PaletteParts = PaletteParts()) -> [PaletteEntry] {
        let commandEntries = commands.filter { !$0.hidden && $0.running }.map {
            PaletteEntry(id: PaletteAction.command($0.id).entryID, title: $0.title, detail: pluginName($0.plugin, sections: sections))
        }
        let keys = keys ?? SectionHosting.railKeys(sections)
        let sectionEntries = SectionHosting.rail(sections).map { section in
            PaletteEntry(id: PaletteAction.section(section.id).entryID, title: "Go to \(section.title)", detail: keys[section.id] ?? "")
        }
        let chatEntries = (chat ? [PaletteEntry(id: PaletteAction.toggleChat.entryID, title: "Toggle chat", detail: "⌘B")] : []) + (hideChat ? [PaletteEntry(id: PaletteAction.hideChat.entryID, title: "Hide chat column", detail: "")] : [])
        let sidebarEntries = sidebar ? [PaletteEntry(id: PaletteAction.toggleSidebar.entryID, title: "Toggle sidebar", detail: "⌃⌘S")] : []
        let docEntries = commands.contains { $0.id == DocsPicker.listCommand } ? [PaletteEntry(id: PaletteAction.openDoc.entryID, title: "Open doc…", detail: "⇧⌘D")] : []
        let pairEntries = commands.contains { $0.id == PaletteAction.pairCommand } ? [PaletteEntry(id: PaletteAction.pairDevice.entryID, title: "Pair iPhone or iPad…", detail: "Remote")] : []
        let editorEntries = editors.map { PaletteEntry(id: PaletteAction.editor($0.id).entryID, title: $0.title, detail: $0.detail) }
        return commandEntries + sectionEntries + chatEntries + sidebarEntries + docEntries + pairEntries + editorEntries + workspaceEntries(workspaces, active: active, foldersList: foldersList) + worktreeEntries(worktrees) + rowEntries(rows) + folderEntries(folders, workspace: workspaces.first { $0.id == active }?.name) + partEntries(parts)
    }

    private static func partEntries(_ parts: PaletteParts) -> [PaletteEntry] {
        (parts.close.map { [PaletteEntry(id: PaletteAction.closePart.entryID, title: "Close Part", detail: $0)] } ?? [])
            + parts.nvims.map { PaletteEntry(id: PaletteAction.quitNvim($0.id).entryID, title: "Quit nvim", detail: $0.name) }
            + parts.terminals.map { PaletteEntry(id: PaletteAction.closeTerminal($0.id).entryID, title: "Close Terminal", detail: $0.name) }
    }

    private static func rowEntries(_ rows: [PaletteWorktree]) -> [PaletteEntry] {
        rows.flatMap { row in
            [
                PaletteEntry(id: PaletteAction.folder(.nvim, row.path).entryID, title: "Show nvim", detail: row.name),
                PaletteEntry(id: PaletteAction.folder(.terminal, row.path).entryID, title: "Open terminal", detail: row.name),
                PaletteEntry(id: PaletteAction.folder(.newSession, row.path).entryID, title: "New session in…", detail: row.name),
            ]
        }
    }

    private static func folderEntries(_ folders: [PaletteFolder], workspace: String?) -> [PaletteEntry] {
        guard let workspace else { return [] }
        return folders.flatMap { folder in
            var entries: [PaletteEntry] = []
            if folder.repo {
                entries.append(PaletteEntry(id: PaletteAction.folder(.cleanUp, folder.path).entryID, title: "Clean up worktrees…", detail: folder.name))
            } else {
                entries.append(PaletteEntry(id: PaletteAction.folder(.addRepos, folder.path).entryID, title: "Add repos…", detail: folder.name))
            }
            entries.append(PaletteEntry(id: PaletteAction.folder(.remove, folder.path).entryID, title: "Remove \(folder.name) from \(workspace)…", detail: folder.name))
            entries.append(PaletteEntry(id: PaletteAction.folder(.reveal, folder.path).entryID, title: "Reveal in Finder", detail: folder.name))
            return entries
        }
    }

    private static func pluginName(_ plugin: String, sections: [SectionInfo]) -> String {
        sections.filter { $0.plugin == plugin }.min { $0.order < $1.order }?.title ?? plugin.prefix(1).uppercased() + plugin.dropFirst()
    }

    private static func worktreeEntries(_ worktrees: [Worktree]) -> [PaletteEntry] {
        guard !worktrees.isEmpty else { return [] }
        var entries = [
            PaletteEntry(id: PaletteAction.switchBranch.entryID, title: "Switch branch…", detail: ""),
            PaletteEntry(id: PaletteAction.newWorktree.entryID, title: "New worktree…", detail: ""),
        ]
        if worktrees.contains(where: { !$0.main }) {
            entries.append(PaletteEntry(id: PaletteAction.removeWorktree.entryID, title: "Remove worktree…", detail: ""))
        }
        return entries
    }

    private static func workspaceEntries(_ workspaces: [PaletteWorkspace], active: String?, foldersList: Bool) -> [PaletteEntry] {
        var entries = [
            PaletteEntry(id: PaletteAction.openFolder.entryID, title: "Open folder…", detail: "⌘O"),
            PaletteEntry(id: PaletteAction.openHome.entryID, title: "Open Home", detail: "⇧⌘H"),
            PaletteEntry(id: PaletteAction.newHomeTerminal.entryID, title: "New home terminal", detail: "⇧⌘N"),
        ]
        guard let active, workspaces.contains(where: { $0.id == active }) else { return entries }
        entries += [
            PaletteEntry(id: PaletteAction.renameWorkspace.entryID, title: "Rename workspace…", detail: ""),
            PaletteEntry(id: PaletteAction.closeWorkspace.entryID, title: "Close workspace", detail: ""),
        ]
        if let workspace = workspaces.first(where: { $0.id == active }), !workspace.home {
            if foldersList { entries.append(PaletteEntry(id: PaletteAction.showFolders.entryID, title: "Folders of \(workspace.name)", detail: "")) }
            entries.append(PaletteEntry(id: PaletteAction.addFolder.entryID, title: "Add a folder to \(workspace.name)…", detail: ""))
            entries.append(PaletteEntry(id: PaletteAction.removeWorkspace.entryID, title: "Remove workspace…", detail: ""))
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
