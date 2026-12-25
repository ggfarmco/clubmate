import Foundation

import ClubmateProtocol

extension WorkspaceUIStore {
    static let screensKey = "screens"
    static let tabsKey = "container"

    func restoreScreens(from saved: [String: JSONValue], first: String) {
        let hasTree = { [sections] (plugin: String) in SectionSidebar.shows(plugin, in: sections) }
        var retired: [String] = []
        if let decoded = try? saved[Self.screensKey]?.decode(Screens.self) {
            screens = decoded
        } else if let tabs = try? saved[Self.tabsKey]?.decode(SavedTabs.self) {
            screens = ScreenMigration.from(tabs: tabs, hasTree: hasTree)
        } else {
            let selected = AgentsSection.selected(sidebar: slot(AgentsSection.sidebarSlot)?.tree)
            (screens, retired) = ScreenMigration.from(shell: saved, selected: selected, first: first, hasTree: hasTree)
        }
        let settled = ScreenRules.moved(screens, home: first)
        screens = settled.screens
        restoredAddress = settled.address
        if !allSections.contains(where: { $0.id == screens.front }) { screens.front = first }
        if !sections.contains(where: { $0.id == screens.tree }) { screens.tree = hasTree(screens.front) ? screens.front : first }
        guard !screens.front.isEmpty else { return }
        if (try? JSONValue.encoding(screens)) != saved[Self.screensKey] { saveScreens() }
        if saved["section"]?.stringValue != screens.tree { updateState("section", .string(screens.tree)) }
        for key in retired { updateState(key, .null) }
    }

    func saveScreens() {
        updateState(Self.screensKey, (try? JSONValue.encoding(screens)) ?? .null)
    }
}

extension ShellScreenReport {
    public init(workspaceId: String, screens: Screens, place: Place, chat: String? = nil, bound: [String] = []) {
        self.init(workspaceId: workspaceId)
        var screens = screens
        screens.place = place
        (views, viewsBehind, viewsKeys) = ScreenRules.views(of: screens, chat: chat)
        var seen: Set<String> = []
        onScreen = (views.map(Self.item(of:)) + bound).filter { seen.insert($0).inserted }
        behind = viewsBehind.map(Self.item(of:)).filter { seen.insert($0).inserted }
        keys = place == .sidebar ? ShellItem.sidebar(screens.tree) : viewsKeys.map(Self.item(of:))
        scratchRoot = screens.nvimRoot
        scratchSession = chat
    }

    public static func item(of activity: String) -> String {
        switch ActivityID.kind(of: activity) {
        case .session: ShellItem.session(ActivityID.sessionID(of: activity) ?? "")
        case .nvim: "nvim:" + (ActivityID.nvimRoot(of: activity) ?? "")
        case .terminal: "terminal:" + (ActivityID.terminalID(of: activity) ?? "")
        case .page: ShellItem.page(ActivityID.plugin(of: activity))
        }
    }
}
