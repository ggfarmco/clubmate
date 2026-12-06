import Foundation

public enum ShellRules {
    private static let agents = AgentsSection.id

    public static func select(row: String, plugin: String, option: Bool, root: String? = nil, in state: ShellState) -> ShellChange {
        var next = state
        let session = plugin == agents
        if state.screen == .scratch {
            guard session else {
                next.screen = .main
                next.mainPlugin = plugin
                next.keys = .main
                return ShellChange(state: next)
            }
            next.selected = row
            if let root {
                next.scratchRoot = root
                next.keys = .scratchColumn
            } else {
                next.screen = .main
                next.mainPlugin = agents
                next.keys = .main
            }
            return ShellChange(state: next, select: picked(row, from: state))
        }
        guard session else {
            if option, plugin != state.mainPlugin {
                next.split = .page(plugin: plugin)
                next.keys = .split
            } else {
                next.mainPlugin = plugin
                next.keys = .main
            }
            return ShellChange(state: next)
        }
        if option {
            guard state.mainSession == row else {
                next.split = .session(row)
                next.keys = .split
                return ShellChange(state: next)
            }
            guard case .session(let other) = state.split else { return ShellChange(state: state) }
            next.selected = other
            next.split = .session(row)
            next.keys = .split
            return ShellChange(state: next, select: other)
        }
        if state.split == .session(row) {
            next.keys = .split
            return ShellChange(state: next)
        }
        next.mainPlugin = agents
        next.selected = row
        next.keys = .main
        return ShellChange(state: next, select: picked(row, from: state))
    }

    public static func toggleScratch(selected: String?, keysSession: String?, rootOf: (String) -> String?, in state: ShellState) -> ShellChange {
        var next = state
        if state.screen == .scratch {
            next.screen = .main
            next.keys = .main
            return ShellChange(state: next)
        }
        guard let session = scratchTarget(selected: selected, keysSession: keysSession, in: state), let root = rootOf(session) else { return ShellChange(state: state, note: .noWorktree) }
        return scratch(root, session: session, in: state)
    }

    public static func offer(_ move: OfferMove, in state: ShellState) -> ShellChange {
        var next = state
        switch move.kind {
        case .scratch:
            guard let root = move.root else { break }
            return scratch(root, session: move.session, in: state)
        case .terminal:
            guard let terminal = move.terminal else { break }
            next.screen = .main
            next.split = .terminal(terminal)
            next.keys = .split
        case .place:
            guard let section = move.section else { break }
            next.screen = .main
            if move.slot == "\(section).sidebar" {
                next.pickedPlugin = section
                next.keys = .sidebar
            } else {
                next.mainPlugin = section
                next.keys = .main
            }
        case .browser:
            break
        }
        return ShellChange(state: next)
    }

    private static func scratch(_ root: String, session: String?, in state: ShellState) -> ShellChange {
        var next = state
        next.screen = .scratch
        next.scratchRoot = root
        next.keys = .scratchEditor
        if next.split == .nvim(root: root) { next.split = nil }
        guard let session, session != state.selected else { return ShellChange(state: next) }
        if state.split == .session(session), let old = state.mainSession { next.split = .session(old) }
        next.selected = session
        return ShellChange(state: next, select: session)
    }

    public static func scratchTarget(selected: String?, keysSession: String?, in state: ShellState) -> String? {
        if let keysSession { return keysSession }
        let pageInFront = state.keys != .split && state.mainSession == nil
        return pageInFront ? nil : selected
    }

    public static func scratchChat(hidden: Bool, in state: ShellState) -> (keys: ShellPane, show: Bool) {
        if hidden { return (.scratchColumn, true) }
        return (state.keys == .scratchColumn ? .scratchEditor : .scratchColumn, false)
    }

    public static func closeKey(in state: ShellState) -> ShellChange {
        switch state.keys {
        case .split:
            return closeSplit(in: state)
        case .main:
            guard state.screen == .main, let split = state.visibleSplit, case .session(let id) = split else { return ShellChange(state: state) }
            var next = state
            next.split = nil
            next.mainPlugin = agents
            next.selected = id
            return ShellChange(state: next, note: .now(split), select: picked(id, from: state))
        default:
            return ShellChange(state: state)
        }
    }

    public static func selected(_ id: String, in state: ShellState) -> ShellState {
        var next = state
        next.selected = id
        guard state.split == .session(id) else { return next }
        next.split = nil
        if next.keys == .split { next.keys = .main }
        return next
    }

    public static func put(_ content: SplitContent, in state: ShellState) -> ShellChange {
        guard state.screen == .main else { return ShellChange(state: state) }
        var next = state
        next.split = content
        next.keys = .split
        return ShellChange(state: next)
    }

    public static func closeSplit(in state: ShellState) -> ShellChange {
        var next = state
        next.split = nil
        if next.keys == .split { next.keys = .main }
        return ShellChange(state: next)
    }

    public static func pickPlugin(index: Int, dock: DockState, in state: ShellState) -> ShellChange {
        guard dock.order.indices.contains(index - 1) else { return ShellChange(state: state) }
        var next = state
        next.pickedPlugin = dock.order[index - 1]
        next.keys = .sidebar
        return ShellChange(state: next)
    }

    public static func stepPane(_ delta: Int, panes: [ShellPane], in state: ShellState) -> ShellChange {
        let order = [ShellPane.sidebar] + panes.filter { $0 != .sidebar }
        let at = order.firstIndex(of: state.keys) ?? 1
        var next = state
        next.keys = order[min(max(at + delta, 0), order.count - 1)]
        return ShellChange(state: next)
    }

    public static func escape(sidebarOnScreen: Bool, in state: ShellState) -> ShellChange {
        guard sidebarOnScreen, state.screen == .main, state.keys != .sidebar else { return ShellChange(state: state) }
        var next = state
        next.keys = .sidebar
        return ShellChange(state: next)
    }

    public static func terminalKey(selectedRoot: String?, terminal: String?, narrow: Bool = false, in state: ShellState) -> ShellChange {
        guard selectedRoot != nil else { return ShellChange(state: state, note: .noWorktree) }
        guard let terminal, state.screen == .main else { return ShellChange(state: state) }
        guard state.split == .terminal(terminal), !narrow || state.keys == .split else { return put(.terminal(terminal), in: state) }
        return closeSplit(in: state)
    }

    public static func scratchTerminal(_ terminal: String?, scratch: ScratchState, in state: ShellState) -> (change: ShellChange, scratch: ScratchState) {
        var next = state
        var column = scratch
        if let terminal {
            column.column = .terminal
            column.terminal = terminal
            next.keys = .scratchColumn
        } else {
            column.column = .chat
            if next.keys == .scratchColumn { next.keys = .scratchEditor }
        }
        return (ShellChange(state: next), column)
    }

    public static func sessionGone(_ id: String, successor: String?, in state: ShellState) -> ShellChange {
        guard let successor else { return ShellChange(state: state) }
        var next = state
        var select: String?
        if state.selected == id {
            next.selected = successor
            select = successor
        }
        switch state.split {
        case .session(id): next.split = .session(successor)
        case .aside(id): next.split = .aside(parent: successor)
        case .tour(id): next.split = .tour(parent: successor)
        case .askPage(id): next.split = .askPage(parent: successor)
        default: break
        }
        return ShellChange(state: next, select: select)
    }

    public static func rootGone(_ root: String, in state: ShellState) -> ShellChange {
        var next = state
        if state.split == .nvim(root: root) {
            next.split = nil
            if next.keys == .split { next.keys = .main }
        }
        guard state.scratchRoot == root else { return ShellChange(state: next) }
        next.scratchRoot = nil
        guard state.screen == .scratch else { return ShellChange(state: next) }
        next.screen = .main
        next.keys = .main
        return ShellChange(state: next, note: .worktreeRemoved)
    }

    public static func narrow(_ narrow: Bool, in state: ShellState) -> ShellChange {
        guard narrow, state.screen == .main, state.keys == .sidebar else { return ShellChange(state: state) }
        var next = state
        next.keys = .main
        return ShellChange(state: next)
    }

    public static func newTarget(in state: ShellState) -> ShellNew {
        guard state.keys == .sidebar, !state.pickedPlugin.isEmpty, state.pickedPlugin != agents else { return .session }
        return .plugin(state.pickedPlugin)
    }

    private static func picked(_ row: String, from state: ShellState) -> String? {
        row == state.selected ? nil : row
    }
}
