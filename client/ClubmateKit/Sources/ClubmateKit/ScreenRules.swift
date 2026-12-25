import Foundation

import ClubmateProtocol

public enum CodeMove: Equatable, Sendable {
    case nvim(root: String)
    case session(String)
    case agents
}

public enum TerminalMove: Equatable, Sendable {
    case show(TerminalInstance)
    case start(root: String)
    case back(String)
    case refused(ScreenNote)
}

public enum ColumnFit: Equatable, Sendable {
    case beside(Double)
    case below
    case sheet(Double)
    case alone
}

public enum ScreenRules {
    public static let nvimMinWidth: Double = 600
    public static let docMinWidth: Double = 590
    public static let docAsideFrom: Double = 990
    public static let docAsideWidth: Double = 400
    public static let docAsideWideFrom: Double = 1430
    public static let docAsideWideWidth: Double = 440

    public static func pick(_ screens: Screens, plugin: String, hasTree: Bool = true, treeHidden: Bool = false) -> Screens {
        var next = fronting(screens, plugin, hasTree: hasTree)
        if next.place == .sidebar, treeHidden || !hasTree { next.place = .main }
        return next
    }

    public static func show(_ screens: Screens, activity: String, hasTree: Bool = true, at place: Place = .main) -> Screens {
        let plugin = ActivityID.plugin(of: activity)
        var next = fronting(screens, plugin, hasTree: hasTree)
        next.shown[plugin] = activity
        next.place = place
        return next
    }

    public static func focus(_ screens: Screens, _ place: Place) -> Screens {
        var next = screens
        next.place = place
        return next
    }

    public static func code(_ screens: Screens, root: String?, chat: String?) -> Result<CodeMove, ScreenNote> {
        if screens.front == CodeSection.id { return .success(chat.map(CodeMove.session) ?? .agents) }
        if let root { return .success(.nvim(root: root)) }
        if screens.front == AgentsSection.id { return .failure(.noWorktree) }
        return screens.nvimRoot.map { .success(.nvim(root: $0)) } ?? .failure(.noNvim)
    }

    public static func terminal(_ screens: Screens, root: String?, terminals: [TerminalInstance]) -> TerminalMove {
        if screens.front == TerminalsSection.id { return .back(back(from: screens)) }
        guard let root else { return .refused(.noWorktree) }
        let shown = screens.shown[TerminalsSection.id].flatMap(ActivityID.terminalID(of:))
        return TerminalInstances.target(root: root, shown: shown, in: terminals).map(TerminalMove.show) ?? .start(root: root)
    }

    public static func closed(_ screens: Screens, activity: String) -> String? {
        screens.activity == activity && screens.place == .main ? back(from: screens) : nil
    }

    private static func back(from screens: Screens) -> String {
        screens.back ?? AgentsSection.id
    }

    public static func needs(_ screens: Screens, session: String, root: String?) -> Screens {
        guard screens.front == CodeSection.id, let root, let nvim = screens.nvimRoot, same(root, nvim) else {
            return show(screens, activity: ActivityID.session(session))
        }
        return focus(screens, .column)
    }

    public static func gone(_ screens: Screens, _ activity: String) -> Screens {
        let plugin = ActivityID.plugin(of: activity)
        return screens.map { screens in
            guard screens.shown[plugin] == activity else { return screens }
            var next = screens
            next.shown[plugin] = nil
            if plugin != AgentsSection.id { next.places[plugin] = nil }
            return next
        }
    }

    public static func moved(_ screens: Screens, home: String) -> (screens: Screens, address: String?) {
        let gone = { (address: String) in MovedPlaces.place(of: address) != nil }
        let address = screens.activity ?? screens.front
        let next = screens.map { screens in
            var next = screens
            next.shown = screens.shown.filter { !gone($0.key) && !gone($0.value) }
            next.places = screens.places.filter { !gone($0.key) }
            if gone(next.front) { next.front = home }
            if gone(next.tree) { next.tree = home }
            if next.back.map(gone) == true { next.back = nil }
            return next
        }
        return (next, gone(address) ? address : nil)
    }

    public static func successor(_ screens: Screens, old: String, new: String) -> Screens {
        screens.map { screens in
            guard screens.shown[AgentsSection.id] == ActivityID.session(old) else { return screens }
            var next = screens
            next.shown[AgentsSection.id] = ActivityID.session(new)
            return next
        }
    }

    public static func views(of screens: Screens, chat: String? = nil) -> (front: [String], behind: [String], keys: String?) {
        let beside = screens.front == CodeSection.id ? chat.map(ActivityID.session) : nil
        let front = [screens.activity, beside].compactMap(\.self)
        let behind = screens.shown.sorted { $0.key < $1.key }.map(\.value).filter { !front.contains($0) }
        return (front, behind, screens.place == .column ? beside ?? screens.activity : screens.activity)
    }

    public static func step(_ place: Place, by delta: Int, sidebar: Bool, column: Bool, side: SidebarSide = .left) -> Place? {
        let panes: [Place] = column ? [.main, .column] : [.main]
        let order = sidebar ? (side == .left ? [.sidebar] + panes : panes + [.sidebar]) : panes
        guard let index = order.firstIndex(of: place), order.indices.contains(index + delta) else { return nil }
        return order[index + delta]
    }

    public static func chatFits(_ plugin: String, width: Double, gap: Double) -> Bool {
        switch plugin {
        case CodeSection.id: width - gap - ChatColumn.defaultWidth >= nvimMinWidth
        case FactorySection.id: FactorySection.sideWidth(main: width, gap: gap, saved: nil) != nil
        default: true
        }
    }

    public static func column(_ slot: String, width: Double, gap: Double, aside: Double? = nil, chat: Double? = nil, factory: Double? = nil, doc: Bool = false) -> ColumnFit {
        if slot == AgentsSection.asideSlot, doc {
            guard width >= docAsideFrom else { return .below }
            let preferred = aside ?? (width >= docAsideWideFrom ? docAsideWideWidth : docAsideWidth)
            return .beside(min(max(preferred, ChatColumn.minWidth), width - gap - docMinWidth))
        }
        if slot == AgentsSection.asideSlot {
            let room = width - gap - ChatColumn.minWidth
            return room < ChatColumn.minWidth ? .alone : .beside(min(max(aside ?? ChatColumn.defaultWidth, ChatColumn.minWidth), room))
        }
        if slot == ChatColumn.slot(for: FactorySection.id) {
            return FactorySection.sideWidth(main: width, gap: gap, saved: factory).map(ColumnFit.beside) ?? .sheet(min(ChatColumn.defaultWidth, width))
        }
        guard slot == ChatColumn.slot(for: CodeSection.id) else { return .beside(ChatColumn.width(saved: chat, limit: (width - gap) / 2)) }
        return chatFits(CodeSection.id, width: width, gap: gap) ? .beside(ChatColumn.defaultWidth) : .sheet(min(ChatColumn.defaultWidth, width))
    }

    public static let voiceColumnWidth: Double = 400
    public static let voiceMainMinWidth: Double = 480

    public static func voiceColumnFits(_ plugin: String, width: Double, gap: Double) -> Bool {
        width - gap - voiceColumnWidth >= (plugin == CodeSection.id ? nvimMinWidth : voiceMainMinWidth)
    }

    public static func same(_ a: String, _ b: String) -> Bool {
        URL(fileURLWithPath: a).standardized.path == URL(fileURLWithPath: b).standardized.path
    }

    private static func fronting(_ screens: Screens, _ plugin: String, hasTree: Bool) -> Screens {
        var next = screens
        if plugin != screens.front, !screens.front.isEmpty { next.back = screens.front }
        next.front = plugin
        if hasTree { next.tree = plugin }
        return next
    }
}
