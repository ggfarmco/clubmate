import Observation
import SwiftUI

import ClubmateProtocol
import CompanionKit

struct SidebarItem: Hashable {
    let computer: String
    let plugin: String
}

struct VoiceDockFrame: Equatable {
    let id: UUID
    var frame: CGRect
}

struct ReportSheet: Identifiable, Hashable {
    let computer: String
    let about: String?

    var id: String { computer + "|" + (about ?? "") }
}

struct LiveTabs: Equatable {
    let workspace: WorkspaceKey
    let tabs: [CompanionTab]
}

enum RootTab: Hashable {
    case section(CompanionTab)
}

@MainActor
@Observable
final class AppNavigation {
    @ObservationIgnored weak var model: CompanionModel?
    @ObservationIgnored weak var screens: ClientHost? {
        didSet { screens?.onNav = { [weak self] in self?.navigate($0) } }
    }
    @ObservationIgnored let factoryPages = FactoryPages()
    @ObservationIgnored let menu = MenuBoard()
    @ObservationIgnored let finds = VisibleFinds()
    @ObservationIgnored private var stacks: TabStacks {
        didSet {
            guard stacks != oldValue else { return }
            composerFocus.cancelResize()
            factoryPages.trim(stacks)
            publish()
            if persists { stacks.save(to: defaults) }
        }
    }
    var voiceCall = false
    private(set) var workspaceKey: WorkspaceKey?
    private(set) var shownTab: CompanionTab = .agents
    private let paths = Dictionary(uniqueKeysWithValues: CompanionTab.allCases.map { ($0, TabPath()) })
    private(set) var knownTabs: KnownTabs {
        didSet { if persists, knownTabs != oldValue { knownTabs.save(to: defaults) } }
    }
    var connectionSheet: ConnectionSheet?
    var reportSheet: ReportSheet?
    var usageSheet: UsageSheet?
    var showsBeforeUpdate = false
    var captureSheet: CaptureSheetItem?
    var workspaces = LastWorkspaces() {
        didSet {
            guard workspaces != oldValue else { return }
            if persists { workspaces.save(to: defaults) }
            follow()
        }
    }
    @ObservationIgnored private(set) var lastSession: String?
    @ObservationIgnored private var shownSession: String?
    var showingAddComputer = false
    @ObservationIgnored var scanOnPair = false
    @ObservationIgnored private(set) var pairingSheetUp = false
    @ObservationIgnored private var pairedUnderSheet: String?
    @ObservationIgnored private var pending: (computer: String, workspace: String?, tab: CompanionTab, destination: Destination?, origin: Origin?)?
    @ObservationIgnored private let persists: Bool
    @ObservationIgnored private let defaults: UserDefaults
    var sectionItem: String?
    var decideRow: String?
    var trail = WaitingTrail<NeedsYouItem>()
    @ObservationIgnored var linked: ((String) -> Void)?
    private(set) var holds: Set<UUID> = []
    private(set) var voiceDocks: [VoiceDockFrame] = []
    private(set) var searchRequests = 0
    var typing = false
    let composerFocus = ComposerFocus()
    var layout: CompanionLayout = .compact {
        willSet {
            if (layout == .compact) != (newValue == .compact) { composerFocus.beforeResize() }
        }
    }
    var room: ColumnStep.Room = .beside {
        didSet {
            guard room != oldValue else { return }
            listOver = false
        }
    }
    var readingView = false
    var listOver = false
    var windowWidth = 0.0
    var windowIsLandscape = false
    var askAside: AskAsideSpot?
    var askAsideRequest: AskAsideSpot?
    /// The session whose rows above open in the list as soon as the list has it.
    private(set) var unfolding: String?
    private(set) var chatShown = false
    @ObservationIgnored private var chatOpenPending = false
    var lastWiki: [WorkspaceKey: StackEntry] = [:]
    private var answeringEntry: StackEntry?

    var voiceDock: CGRect? { voiceDocks.last?.frame }

    /// Where the tab bar of each tab begins, on the screen.
    private var tabBars: [CompanionTab: CGFloat] = [:]

    /// The top of the tab bar that shows under the page or under the list.
    var tabBar: CGFloat? {
        (layout == .compact ? !hidesTabBar(listTab) : listShown) ? tabBars[listTab] : nil
    }

    func noteTabBar(_ top: CGFloat, of tab: CompanionTab) {
        if tabBars[tab] != top { tabBars[tab] = top }
    }

    private struct OpenIdea {
        let owner: ScreenRef
        let sheet: ScreenRef
    }

    /// The form New card that is open, for the time that the app runs: a page that shows again presents it again. After a start of the app it stays closed, and its draft is kept.
    private var openIdea: OpenIdea?

    func idea(over owner: ScreenRef) -> ScreenRef? {
        guard let openIdea, openIdea.owner == owner, openIdea.sheet.workspace == owner.workspace,
              openIdea.sheet.route == "factory.idea" else { return nil }
        return openIdea.sheet
    }

    func recordIdea(_ sheet: ScreenRef?, over owner: ScreenRef) {
        if let sheet, sheet.route == "factory.idea" {
            openIdea = OpenIdea(owner: owner, sheet: sheet)
        } else if openIdea?.owner == owner {
            openIdea = nil
        }
    }

    init(restore: Bool = AppNavigation.restores, fresh: Bool = AppNavigation.opensFresh, defaults: UserDefaults = .standard) {
        persists = restore
        self.defaults = defaults
        defaults.removeObject(forKey: "sidebarHidden")
        defaults.removeObject(forKey: "factory.openIdea")
        stacks = restore && !fresh ? TabStacks.restore(from: defaults) : TabStacks()
        knownTabs = restore ? KnownTabs.restore(from: defaults) : KnownTabs()
        workspaces = restore ? LastWorkspaces.restore(from: defaults) : LastWorkspaces()
        if let key = stacks.workspace { workspaces[key.computer] = key.workspace }
        publish()
    }

    private func publish() {
        if workspaceKey != stacks.workspace { workspaceKey = stacks.workspace }
        if shownTab != stacks.tab { shownTab = stacks.tab }
        for (tab, box) in paths {
            box.update(stacks.workspace.map { stacks.path(for: StackKey($0, tab: tab)) } ?? [], column: stacks.column(for: tab))
        }
    }

    private func box(_ tab: CompanionTab) -> TabPath {
        paths[tab] ?? TabPath()
    }

    static var restores: Bool {
        #if DEBUG
        let defaults = UserDefaults.standard
        return defaults.string(forKey: "fixtures") == nil || defaults.bool(forKey: "restoreStacks")
        #else
        true
        #endif
    }

    private static var opensFresh: Bool {
        #if DEBUG
        let defaults = UserDefaults.standard
        return defaults.string(forKey: "open") != nil && !defaults.bool(forKey: "restoreStacks")
        #else
        false
        #endif
    }

    var computer: String? { workspaceKey?.computer }

    var tab: CompanionTab {
        get { shownTab }
        set { stacks.tab = newValue }
    }

    var root: RootTab {
        get { .section(tab) }
        set {
            guard case .section(let tab) = newValue else { return }
            switchTab(tab)
        }
    }

    func pick(_ tab: CompanionTab) {
        #if DEBUG
        FrameMonitor.mark("tab")
        #endif
        guard tab == self.tab else { return switchTab(tab) }
        tapped(tab)
    }

    var path: [StackEntry] { path(listTab) }

    func tabs(_ model: CompanionModel) -> [CompanionTab] {
        if let known = knownTabs.tabs(for: workspaceKey, live: liveTabs(model)?.tabs) { return known }
        let partial = CompanionPlugins.tabs(computer.flatMap { model.connection($0) }, sections: [])
        return CompanionTab.allCases.filter { partial.contains($0) || $0 == tab }
    }

    func liveTabs(_ model: CompanionModel) -> LiveTabs? {
        guard let key = workspaceKey, let connection = model.connection(key.computer) else { return nil }
        return CompanionPlugins.liveTabs(connection, ui: connection.workspaceUI(key.workspace), known: knownTabs.known(key)).map { LiveTabs(workspace: key, tabs: $0) }
    }

    func remember(_ live: LiveTabs) {
        knownTabs.remember(live.tabs, for: live.workspace)
    }

    func hidesTabBar(_ tab: CompanionTab) -> Bool {
        let path = path(tab)
        if let route = path.last?.destination.place.route, route == ScreenRoute.card { return true }
        return path.contains { $0.destination.isSession || $0.destination == .decide } || path.last.map { $0 == answeringEntry || $0.destination.isGatePage || $0.destination.isAskDoc } == true
    }

    func answering(_ active: Bool, _ entry: StackEntry) {
        if active {
            answeringEntry = entry
        } else if answeringEntry == entry {
            answeringEntry = nil
        }
    }

    func path(_ tab: CompanionTab) -> [StackEntry] {
        box(tab).entries
    }

    func besideList(_ tab: CompanionTab) -> Bool {
        layout != .compact && room == .beside && columnState(tab) == .listDetail
    }

    /// One stack on the iPhone and in a narrow window; two columns else.
    func columns(_ tab: CompanionTab) -> ColumnPath {
        ColumnPath(path(tab), tab: layout == .compact ? .agents : tab, inbox: besideList(tab))
    }

    func detail(_ tab: CompanionTab) -> [StackEntry] { columns(tab).detail }

    func inboxInColumn(_ tab: CompanionTab) -> Bool { columns(tab).decks.last?.destination == .inbox }

    func setDetail(_ entries: [StackEntry], tab: CompanionTab) {
        setPath(path(tab).prefix(columns(tab).end) + entries, tab: tab)
    }

    /// The Inbox alone closes: the list under it keeps its page.
    func closeInbox(_ tab: CompanionTab) {
        if inboxInColumn(tab) { backInColumn(tab) }
    }

    /// The back arrow of the left column: its last page closes with all that it opened.
    func backInColumn(_ tab: CompanionTab, to deck: Int? = nil) {
        let columns = columns(tab)
        guard !columns.ends.isEmpty else { return }
        setPath(columns.closing(deck ?? columns.ends.count - 1), tab: tab)
    }

    func setPath(_ entries: [StackEntry], tab: CompanionTab) {
        guard let workspace = stacks.workspace else { return }
        let goesBack = path(tab).starts(with: entries)
        stacks.setPath(entries, for: StackKey(workspace, tab: tab))
        // The way back to the list keeps the row that it must show.
        if !goesBack { asksUnfold(nil) }
    }

    func turned(_ entry: StackEntry, tab: CompanionTab) -> ScreenPlace? {
        stacks.workspace.flatMap { stacks.turned(entry, in: StackKey($0, tab: tab)) }
    }

    func turn(_ entry: StackEntry, to place: ScreenPlace, tab: CompanionTab) {
        guard let workspace = stacks.workspace else { return }
        stacks.turn(entry, to: place, in: StackKey(workspace, tab: tab))
    }

    func asksUnfold(_ destination: Destination?) {
        guard case .session(let id)? = destination else { return unfolding = nil }
        unfolding = id
    }

    /// `open` says if the list has the session.
    func takeUnfold(_ open: (String) -> Bool) {
        if let unfolding, open(unfolding) { self.unfolding = nil }
    }

    func workspace(_ computer: String) -> String? {
        workspaces[computer]
    }

    func push(_ destination: Destination, from origin: Origin? = nil, in workspace: WorkspaceKey? = nil) {
        adoptListTab()
        stacks.push(destination, from: origin, in: workspace)
        asksUnfold(destination)
    }

    func replaceTop(_ destination: Destination, in workspace: WorkspaceKey? = nil) {
        adoptListTab()
        guard !path.isEmpty else { return push(destination, in: workspace) }
        if !isPage(path.last, destination, in: workspace) { stacks.replaceTop(destination, in: workspace) }
        asksUnfold(nil)
    }

    func reach(_ destination: Destination, from origin: Origin? = nil) {
        guard path.dropLast().last?.destination == destination else { return push(destination, from: origin) }
        pop()
        asksUnfold(destination)
    }

    func origin(kind: Origin.Kind = .page) -> Origin {
        guard let top = path.last else { return Origin(tab: tab, title: rootTitle, kind: kind) }
        return Origin(tab: top.destination.tab, title: title(top), kind: top.destination == .inbox && kind == .page ? .inbox : kind)
    }

    func title(_ entry: StackEntry) -> String {
        let key = entry.workspace ?? workspaceKey
        switch entry.destination {
        case .session, .askDoc:
            let place = entry.destination.place
            if let key, let space = screens?.screens(key),
               let title = space.title(ScreenRef(workspace: space.ref, route: place.route, params: place.params)) { return title }
            return place.route == ScreenRoute.session ? "Session" : "Ask doc"
        case .run:
            return "Run"
        case .task(let number):
            return "#\(number)"
        case .screen(let route, let params):
            if let kind = CaptureKind.allCases.first(where: { $0.route == route }) { return kind.title }
            if let key, let title = screens?.screens(key)?.title(ScreenRef(workspace: WorkspaceRef(computer: key.computer, workspace: key.workspace), route: route, params: params)) { return title }
            if let file = params["path"] ?? params["page"] { return URL(filePath: file).deletingPathExtension().lastPathComponent }
            if route == ScreenRoute.people { return "People" }
            return namedSection(String(route[..<(route.lastIndex(of: ".") ?? route.endIndex)]), in: key) ?? sectionTitle(ScreenRoute.section(route), in: key)
        case .decide:
            return Self.decideTitle
        case .inbox:
            return "Inbox"
        case .section(let id, let item):
            let place = entry.destination.place
            if item != nil, let key, let title = screens?.screens(key)?.title(ScreenRef(workspace: WorkspaceRef(computer: key.computer, workspace: key.workspace), route: place.route, params: place.params)) { return title }
            return sectionTitle(id, in: key)
        case .macDetails(let computer):
            return model?.connection(computer)?.computer.name ?? "Computer"
        }
    }

    func sectionTitle(_ id: String, in key: WorkspaceKey?) -> String { namedSection(id, in: key) ?? (id == AgentsPluginInfo.openQueue ? "Open" : id.prefix(1).uppercased() + id.dropFirst()) }

    private func namedSection(_ id: String, in key: WorkspaceKey?) -> String? {
        PhoneSections.settings(id)?.title ?? key.flatMap { model?.connection($0.computer)?.workspaceUI($0.workspace).sections.first { $0.id == id }?.title }
    }

    var belowTitle: String { path.dropLast().last.map(title) ?? tab.title }

    var rootTitle: String {
        guard let key = workspaceKey, let connection = model?.connection(key.computer) else { return tab.title }
        return connection.workspaces.first { $0.id == key.workspace }?.name ?? tab.title
    }

    func workspaceName(_ key: WorkspaceKey?) -> String {
        guard let key = key ?? workspaceKey else { return "" }
        return model?.connection(key.computer)?.workspaces.first { $0.id == key.workspace }?.name ?? ""
    }

    func openLink(_ path: String, anchor: String?, from origin: Origin) {
        let shown = workspaceKey
        guard let key = self.path.last?.workspace ?? shown, let connection = model?.connection(key.computer) else { return }
        if let destination = Destination.numbered(path) { return push(destination, from: origin, in: key) }
        let doc = Destination.doc(path: path, anchor: anchor)
        let wiki = WikiCommand.page(of: path)
        let unknown = wiki.map(Destination.wiki) ?? doc
        guard connection.link.state == .online, connection.supports(WikiCommand.locate, in: key.workspace) else { return push(unknown, from: origin, in: key) }
        Task {
            let page = try? await connection.command(WikiCommand.locate, workspace: key.workspace, args: .object(wiki.map { ["page": .string($0)] } ?? ["path": .string(anchor.map { path + "#" + $0 } ?? path)]), as: WikiLocation.self)
            guard workspaceKey == shown else { return }
            if let page, let id = page.id {
                push(.wiki(id), from: origin, in: key)
            } else {
                push(page == nil ? unknown : doc, from: origin, in: key)
            }
        }
    }

    var tabHasSearch: Bool {
        tab != .more
    }

    func focusSearch() {
        guard tabHasSearch else { return }
        if layout == .compact { popToRoot(tab) }
        searchRequests += 1
    }

    func notified(_ tap: NoticeTap, active: Bool) {
        linked?("a notification")
        let (computer, workspace, destination) = (tap.computer, tap.workspace, tap.destination)
        // A question on a closed app comes from no page. The bare Agents list, which can be empty for this person, is not the place to go back to.
        let fromNowhere = !active && Self.isQuestion(destination) && tab == .agents && path.isEmpty
        guard active || tap.stacks, !fromNowhere, let current = workspaceKey, model?.connection(computer) != nil else {
            jump(computer: computer, workspace: workspace, tab: .agents, to: destination, from: Origin(tab: .agents, title: CompanionTab.agents.title, kind: .notification))
            return
        }
        let key = workspace.map { WorkspaceKey(computer: computer, workspace: $0) } ?? (computer == current.computer ? current : nil)
        guard let key else {
            jump(computer: computer, workspace: workspace, tab: .agents, to: destination, from: Origin(tab: .agents, title: CompanionTab.agents.title, kind: .notification))
            return
        }
        guard path.last?.destination != destination || path.last?.workspace ?? current != key else { return }
        closeInbox(listTab)
        push(destination, from: origin(kind: .notification), in: key)
    }

    func jump(computer: String, workspace: String? = nil, tab: CompanionTab = .agents, to destination: Destination? = nil, from origin: Origin? = nil) {
        linked?("a link")
        self.pending = nil
        if let connection = model?.connection(computer) { settle(connection) }
        guard let model, let connection = model.connection(computer), let target = workspace.flatMap({ id in connection.workspaces.first { $0.id == id } }) ?? self.workspace(for: connection) else {
            pending = (computer, workspace, tab, destination, origin)
            return
        }
        if workspace != nil { workspaces[computer] = target.id }
        select(computer: computer, workspace: target.id)
        reset(tab, destination, from: origin)
    }

    func selected(_ tab: CompanionTab) -> String? {
        box(tab).first.flatMap { Self.tag($0.destination) }
    }

    func listed(_ tab: CompanionTab) -> String? {
        tab == .agents && path(tab).contains { $0.destination == .decide } ? decideRow : selected(tab)
    }

    func selection(_ tab: CompanionTab) -> Binding<String?> {
        Binding(get: { self.selected(tab) }, set: { self.select($0, tab: tab) })
    }

    func listSelection(_ tab: CompanionTab) -> Binding<String?> {
        guard layout == .compact else { return selection(tab) }
        return Binding(get: { nil }, set: { tag in
            if let tag { self.select(tag, tab: tab) }
        })
    }

    func select(_ tag: String?, tab: CompanionTab) {
        guard let tag else { return popToRoot(tab) }
        if tab == .agents {
            switch Destination.of(entry: tag, target: workspaceKey.flatMap { model?.target(of: tag, in: $0) }) {
            case .section(FactoryPluginInfo.id, let page?): return openFactoryPage(page)
            case .section(GateEntry.section, let gate?):
                sectionItem = gate
                return setPath([StackEntry(.section(id: GateEntry.section, item: nil))], tab: tab)
            case .inbox: return push(.inbox)
            default: break
            }
        }
        if tab == .agents, tag == TimesEntry.section { return setPath([StackEntry(TimesEntry.destination(session: nil))], tab: tab) }
        setPath([StackEntry(Self.destination(tag, tab: tab))], tab: tab)
    }

    func tapped(_ tab: CompanionTab) {
        guard columns(tab).ends.isEmpty else { return backInColumn(tab) }
        if !path(tab).isEmpty { popToRoot(tab) }
    }

    func pop() {
        adoptListTab()
        stacks.pop()
    }

    private func adoptListTab() {
        let shown = listTab
        if shown != stacks.tab { switchTab(shown) }
    }

    func popToRoot(_ tab: CompanionTab) {
        setPath([], tab: tab)
    }

    func noteSession(_ id: String?) {
        guard let id, id != shownSession else { return }
        if shownSession != nil { lastSession = shownSession }
        shownSession = id
    }

    /// A session that a page names lives in the workspace of that page. One of another workspace opens over the page.
    func openSession(_ id: String, in key: WorkspaceKey? = nil) {
        if let key, key != workspaceKey { return push(.session(id), from: origin(), in: key) }
        if tab != .agents { switchTab(.agents) }
        select(id, tab: .agents)
        asksUnfold(path.last?.destination)
    }

    func switchTab(_ tab: CompanionTab) {
        if shownTab != tab {
            readingView = false
            listOver = false
        }
        closeInbox(stacks.tab)
        stacks.tab = tab
    }

    static let decideTitle = "Needs you"

    var decidesIn: WorkspaceKey? {
        CompanionTab.allCases.lazy.compactMap { [self] in path($0).last { $0.destination == .decide } }.first.flatMap { $0.workspace ?? workspaceKey }
    }

    func openDecide() {
        readingView = false
        guard let index = path.firstIndex(where: { $0.destination == .decide }) else { return push(.decide) }
        setPath(Array(path.prefix(index + 1)), tab: listTab)
    }

    func openFactoryPage(_ page: String) {
        let id = FactoryPluginInfo.id
        if let model, shows(.factory, model) {
            switchTab(.factory)
            return setPath([StackEntry(.section(id: id, item: page))], tab: .factory)
        }
        switchTab(.more)
        setPath([StackEntry(.section(id: id, item: nil)), StackEntry(.section(id: id, item: page))], tab: .more)
    }

    func showIn(_ tab: CompanionTab, _ destination: Destination) {
        switchTab(tab)
        if path.last?.destination != destination { push(destination) }
    }

    func show(in tab: CompanionTab, _ destination: Destination) {
        if path.last?.destination == destination { pop() }
        showIn(tab, destination)
    }

    func switchWorkspace(computer: String, workspace: String) {
        select(computer: computer, workspace: workspace)
        workspaces[computer] = workspace
    }

    func pushFromInbox(_ destination: Destination, in key: WorkspaceKey) {
        let origin = Origin(tab: nil, title: "Inbox", kind: .inbox)
        if inboxInColumn(listTab) {
            return setDetail([StackEntry(destination, origin: origin, workspace: key == workspaceKey ? nil : key)], tab: listTab)
        }
        push(destination, from: origin, in: key)
    }

    func openWaiting(_ item: NeedsYouItem) {
        readingView = false
        if besideList(listTab) {
            openInbox()
        } else if !isTop(.inbox) {
            push(.inbox)
        }
        pushFromInbox(item.destination, in: item.place)
    }

    func hold(_ id: UUID, _ active: Bool) {
        guard holds.contains(id) != active else { return }
        if active { holds.insert(id) } else { holds.remove(id) }
    }

    func follow(_ destination: Destination, in key: WorkspaceKey) {
        switch destination {
        case .inbox:
            reach(.inbox)
        case .section:
            push(destination, from: origin(), in: key)
        default:
            guard !isPage(path.last, destination, in: key) else { return }
            push(destination, from: origin(), in: key)
        }
    }

    private func navigate(_ ref: ScreenRef) {
        follow(Destination(ref), in: WorkspaceKey(computer: ref.workspace.computer, workspace: ref.workspace.workspace))
    }

    func columnState(_ tab: CompanionTab) -> ColumnStep {
        box(tab).column
    }

    var listTab: CompanionTab {
        guard let model else { return tab }
        let tabs = tabs(model)
        return tabs.contains(tab) ? tab : tabs.first ?? tab
    }

    var overlays: Bool { overlays(listTab) }

    func overlays(_ tab: CompanionTab) -> Bool {
        layout != .compact && room == .over && !detail(tab).isEmpty
    }

    var listShown: Bool { listShown(listTab, shown: true) }

    func listShown(_ tab: CompanionTab, shown: Bool) -> Bool {
        guard layout != .compact, !(shown && readingView), !(tab == .wiki && chatDocked), !(tab == .agents && askColumn && windowWidth < Self.askListFrom) else { return false }
        return overlays(tab) ? shown && listOver : columnState(tab) == .listDetail
    }

    func toggleList() {
        toggleList(listTab)
    }

    func toggleList(_ tab: CompanionTab) {
        guard layout != .compact else { return }
        if tab == .wiki, chatDocked, !readingView {
            chatShown = false
            guard !listShown(tab, shown: true) else { return }
        }
        if readingView {
            readingView = false
            return
        }
        if overlays(tab) {
            listOver.toggle()
        } else {
            stacks.toggleColumns(for: tab)
        }
    }

    var chatDocked: Bool { chatShown && layout == .wide }

    static let askColumnFrom = 1100.0
    static let askColumnWidth = 400.0
    static let askListFrom = 1350.0

    var askColumnFits: Bool {
        layout != .compact && windowWidth >= Self.askColumnFrom
    }

    var askColumn: Bool {
        guard let askAside, askColumnFits, let doc = path(.agents).last, doc.destination == askAside.doc, let key = doc.workspace ?? workspaceKey else { return false }
        return screens?.screens(key)?.isOpen(askAside.aside) == true
    }

    var canChat: Bool {
        guard UIDevice.current.userInterfaceIdiom == .pad, tab == .wiki, path.last?.destination.wikiPage != nil else { return false }
        return true
    }

    func toggleChat() {
        if chatShown {
            chatShown = false
            chatOpenPending = false
        } else if canChat {
            chatShown = true
            chatOpenPending = true
        }
    }

    func takeChatOpen() -> Bool {
        defer { chatOpenPending = false }
        return chatOpenPending
    }

    var canRead: Bool {
        guard layout != .compact, let top = path.last else { return false }
        switch top.destination {
        case .session: return true
        default: return top.destination.reads
        }
    }

    func toggleReading() {
        guard readingView || canRead else { return }
        listOver = false
        readingView.toggle()
    }

    var canEscape: Bool {
        layout != .compact && (readingView || overlays && listOver)
    }

    func escape() {
        if readingView {
            readingView = false
        } else if overlays {
            listOver = false
        }
    }

    var canGoBack: Bool {
        path.count > (layout == .compact || !columns(listTab).ends.isEmpty ? 0 : 1)
    }

    func back() {
        guard canGoBack else { return }
        pop()
    }

    func follow(_ model: CompanionModel) {
        model.computers.compactMap { model.connection($0.id) }.forEach(settle)
        if let pending, let connection = model.connection(pending.computer),
           let workspace = pending.workspace.flatMap({ id in connection.workspaces.first { $0.id == id } }) ?? workspace(for: connection) {
            if pending.workspace != nil { workspaces[pending.computer] = workspace.id }
            select(computer: pending.computer, workspace: workspace.id)
            return
        }
        let computer = computer.flatMap { model.connection($0) == nil ? nil : $0 } ?? model.computers.first?.id
        guard let computer, let connection = model.connection(computer), let workspace = workspace(for: connection) else { return }
        select(computer: computer, workspace: workspace.id)
    }

    /// Keeps one workspace of a computer when the computer said where something waits. A person who already opened a page stays there.
    private func settle(_ connection: ComputerConnection) {
        guard connection.listedDate != nil else { return }
        let computer = connection.computer.id
        let open = stacks.workspace.flatMap { $0.computer == computer && !path.isEmpty ? $0.workspace : nil }
        var next = workspaces
        next.settle(computer, in: connection.workspaces, open: open)
        if next != workspaces { workspaces = next }
    }

    private func follow() {
        guard let computer, let model, let connection = model.connection(computer), let workspace = workspace(for: connection) else { return }
        select(computer: computer, workspace: workspace.id)
    }

    private func select(computer: String, workspace: String) {
        if stacks.workspace != WorkspaceKey(computer: computer, workspace: workspace) {
            closeInbox(stacks.tab)
            stacks.select(computer: computer, workspace: workspace)
        }
        guard let pending, pending.computer == computer, pending.workspace == nil || pending.workspace == workspace else { return }
        self.pending = nil
        reset(pending.tab, pending.destination, from: pending.origin)
    }

    private func reset(_ tab: CompanionTab, _ destination: Destination?, from origin: Origin? = nil) {
        switchTab(tab)
        // A guest can have no such tab: the page opens in the one that shows.
        if let destination, Self.isQuestion(destination) {
            // The answer closes the page, and the person lands in the Inbox under it.
            setPath([StackEntry(.inbox), StackEntry(destination, origin: Origin(tab: nil, title: "Inbox", kind: .inbox))], tab: listTab)
        } else {
            setPath(destination.map { [StackEntry($0, origin: origin)] } ?? [], tab: listTab)
        }
        asksUnfold(destination)
    }

    private static func isQuestion(_ destination: Destination) -> Bool {
        if case .screen(QuestionEntry.route, _) = destination { true } else { false }
    }

    func land(_ session: String) {
        guard tab != .agents else { return replaceTop(.session(session)) }
        setPath([StackEntry(.session(session))], tab: .agents)
    }

    func isTop(_ destination: Destination) -> Bool {
        path.last?.destination == destination
    }

    /// The decisions of each workspace have the same destination, so a page is the same only in its workspace. No key is the shown workspace.
    func isPage(_ entry: StackEntry?, _ destination: Destination, in key: WorkspaceKey?) -> Bool {
        entry?.destination == destination && (entry?.workspace ?? workspaceKey) == (key ?? workspaceKey)
    }

    static func destination(_ detail: String, tab: CompanionTab) -> Destination {
        switch tab {
        case .agents where AgentSessionID.matches(detail):
            .session(detail)
        case .agents where GraphRun.isRun(detail):
            .run(detail)
        case .backlog:
            Int(detail).map(Destination.task) ?? .screen(route: ScreenRoute.backlogNew, params: [:])
        default:
            Destination.section(id: detail, item: nil).moved
        }
    }

    static func tag(_ destination: Destination) -> String? {
        switch destination {
        case .session(let id), .run(let id): id
        case .task(let id): String(id)
        case .section(let id, _): id
        case .screen(let route, _): ScreenRoute.row(route)
        default: nil
        }
    }

    func dock(_ id: UUID, at frame: CGRect) {
        if let index = voiceDocks.firstIndex(where: { $0.id == id }) {
            voiceDocks[index].frame = frame
        } else {
            voiceDocks.append(VoiceDockFrame(id: id, frame: frame))
        }
    }

    func undock(_ id: UUID) {
        voiceDocks.removeAll { $0.id == id }
    }

    func openPaired(_ computer: String) {
        showingAddComputer = false
        guard pairingSheetUp else {
            jump(computer: computer)
            return
        }
        pairedUnderSheet = computer
    }

    func pairingSheetAppeared() {
        pairingSheetUp = true
    }

    func pairingSheetDismissed() {
        pairingSheetUp = false
        guard let computer = pairedUnderSheet else { return }
        pairedUnderSheet = nil
        jump(computer: computer)
    }

    func workspace(for connection: ComputerConnection) -> Workspace? {
        workspaces.workspace(for: connection.computer.id, in: connection.workspaces)
    }

    func forget(_ computer: String) {
        workspaces.forget(computer: computer)
    }
}

@MainActor
@Observable
final class TabPath {
    private(set) var entries: [StackEntry] = []
    private(set) var first: StackEntry?
    private(set) var column: ColumnStep = .listDetail

    func update(_ entries: [StackEntry], column: ColumnStep) {
        if self.entries != entries { self.entries = entries }
        if first != entries.first { first = entries.first }
        if self.column != column { self.column = column }
    }
}

@MainActor
@Observable
final class PairingFlow {
    enum Phase: Equatable {
        case idle
        case pairing(String)
        case failed(InvitationFailure)
    }

    private(set) var phase: Phase = .idle
    private(set) var review: PairingReview?
    /// What the invitation of a person gives.
    private(set) var offer: JoinOffer?
    /// The request that the sheet shows.
    private(set) var waiting: JoinWait.ID?
    private(set) var paired: Computer?
    /// A computer that the user picked in the list of damaged pairings. An invitation alone never picks one.
    var recovering: String?
    @ObservationIgnored private var work: Task<Void, Never>?

    var trouble: InvitationFailure? {
        if case .failed(let trouble) = phase { return trouble }
        return nil
    }

    var isWorking: Bool {
        if case .pairing = phase { return true }
        return false
    }

    func received(_ text: String, model: CompanionModel, navigation: AppNavigation) {
        // The answer of the pairing that runs now decides about the next one.
        guard !isWorking else { return }
        navigation.showingAddComputer = !Self.autoConfirm
        (review, offer, waiting) = (nil, nil, nil)
        do {
            let link = try PairingLink.parse(text, policy: model.policy)
            guard link.kind == .own else { return look(link, model: model) }
            review = PairingReview(link: link, existing: model.store.computers)
            phase = .idle
        } catch {
            phase = .failed(InvitationFailure(error, device: ClientHost.device))
            return
        }
        if Self.autoConfirm { connect(model: model, navigation: navigation) }
    }

    /// Asks the computer what the invitation gives. It spends nothing. The same link again shows the request that waits.
    private func look(_ link: PairingLink, model: CompanionModel) {
        if let wait = model.joining.wait(for: link) { return show(wait) }
        phase = .pairing(link.computerName)
        ask(link, from: nil, model: model) { [recovering] in
            self.offer = try await model.joining.look(link, recovering: recovering == link.computerID)
        }
    }

    func join(_ offer: JoinOffer, model: CompanionModel) {
        guard !isWorking else { return }
        phase = .pairing(offer.computer)
        ask(offer.link, from: offer.from, model: model) { [recovering] in
            let id = try await model.join(offer, recovering: recovering == offer.link.computerID)
            // The answer can be here already: then the page of the wait has nothing to show.
            (self.offer, self.waiting) = (nil, id)
        }
    }

    private func ask(_ link: PairingLink, from: String?, model: CompanionModel, _ step: @escaping @MainActor () async throws -> Void) {
        work = Task {
            do {
                try await step()
                phase = .idle
            } catch is CancellationError {
                phase = .idle
            } catch {
                guard !Task.isCancelled else { return phase = .idle }
                offer = nil
                again = link
                phase = .failed(InvitationFailure(error, computer: link.computerName, device: ClientHost.device, isDamaged: model.store.damagedIDs.contains(link.computerID), from: from ?? InvitationFailure.someone))
            }
        }
    }

    /// The link that can go once more after a failure.
    @ObservationIgnored private var again: PairingLink?

    var canRetry: Bool { trouble?.next == .again && again != nil && review == nil }

    func retry(model: CompanionModel) {
        if let again { look(again, model: model) }
    }

    func show(_ wait: JoinWait) {
        guard !isWorking else { return }
        (phase, review, offer, waiting) = (.idle, nil, nil, wait.id)
    }

    func open(_ wait: JoinWait, navigation: AppNavigation) {
        show(wait)
        navigation.showingAddComputer = true
    }

    /// The user is on the page of this request, and it is over.
    func joined(_ computer: String, navigation: AppNavigation) {
        closed()
        navigation.openPaired(computer)
    }

    func connect(model: CompanionModel, navigation: AppNavigation) {
        guard let link = review?.link, !isWorking else { return }
        phase = .pairing(link.computerName)
        work = Task {
            do {
                let computer = try await model.pair(link, recovering: recovering)
                paired = computer
                phase = .idle
                closed()
                navigation.openPaired(computer.id)
            } catch is CancellationError {
                // Stopped before the computer got it, or forgotten.
                phase = .idle
            } catch {
                let trouble = InvitationFailure(error, computer: link.computerName, device: ClientHost.device, isDamaged: model.store.damagedIDs.contains(link.computerID))
                if trouble.next != .again { review = nil }
                phase = .failed(trouble)
                navigation.showingAddComputer = true
            }
        }
    }

    /// Ends the wait. When the computer has the invitation already, only its answer tells the end.
    func cancel() { work?.cancel() }

    func closed() {
        guard !isWorking else { return }
        (phase, review, recovering, work) = (.idle, nil, nil, nil)
        (offer, waiting, again) = (nil, nil, nil)
    }

    private static var autoConfirm: Bool {
        #if DEBUG
        UserDefaults.standard.bool(forKey: "autoConfirmPairing")
        #else
        false
        #endif
    }
}
