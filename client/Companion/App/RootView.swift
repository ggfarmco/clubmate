import SwiftUI

import CompanionKit

struct RootView: View {
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @Environment(ClientHost.self) private var host
    @Environment(PairingFlow.self) private var pairing
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var size = CGSize.zero

    private struct Kept: Equatable {
        let key: WorkspaceKey
        let screens: ObjectIdentifier?
    }

    private var kept: Kept? {
        navigation.workspaceKey.map { Kept(key: $0, screens: host.outbox == nil ? nil : host.computers[$0.computer].map(ObjectIdentifier.init)) }
    }

    var body: some View {
        sheets(tracked(model.computers.isEmpty ? AnyView(WelcomeView()) : AnyView(RootShell())))
    }

    private func tracked(_ content: some View) -> some View {
        content
        .overlay { VoiceOverlay() }
        .background { MenuFeed(board: navigation.menu) }
        .background { TrailFeed() }
        .background { InboxFeeds(model: model) }
        .background { ReadingFeed() }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in navigation.typing = true }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in navigation.typing = false }
        .onGeometryChange(for: CGSize.self) { $0.size } action: { size = $0 }
        .onChange(of: size.width, initial: true) { _, width in navigation.windowWidth = width }
        // The keyboard takes from the height and gives the same to the safe area.
        .onGeometryChange(for: Bool.self) { $0.size.width > $0.size.height + $0.safeAreaInsets.top + $0.safeAreaInsets.bottom } action: { navigation.windowIsLandscape = $0 }
        .onChange(of: CompanionLayout(width: size.width, compactClass: sizeClass == .compact), initial: true) { _, layout in
            navigation.layout = layout
        }
        .onChange(of: ColumnStep.Room(width: size.width), initial: true) { _, room in navigation.room = room }
        .onChange(of: navigation.liveTabs(model), initial: true) { _, live in
            if let live { navigation.remember(live) }
        }
        .onChange(of: kept, initial: true) { _, kept in if let kept { host.show(kept.key) } }
        .task { navigation.follow(model) }
        .onChange(of: model.computers) { _, _ in navigation.follow(model) }
        .onChange(of: workspaceIDs) { _, _ in navigation.follow(model) }
        .onChange(of: listed) { _, _ in navigation.follow(model) }
    }

    private func sheets(_ content: some View) -> some View {
        @Bindable var navigation = navigation
        return content
        .sheet(isPresented: $navigation.showingAddComputer, onDismiss: navigation.pairingSheetDismissed) {
            AddComputerView()
                .onAppear { navigation.pairingSheetAppeared() }
        }
        .sheet(item: $navigation.connectionSheet) { sheet in
            ConnectionView(computerID: sheet.computer)
        }
        .sheet(item: Binding(get: { navigation.connectionSheet == nil ? navigation.reportSheet : nil }, set: { navigation.reportSheet = $0 })) { sheet in
            ReportView(sheet: sheet)
        }
        .sheet(item: $navigation.usageSheet) { sheet in
            UsageLimitsView(computerID: sheet.computer)
        }
        .modifier(CaptureHost())
        .modifier(ScreenshotOfferHost())
        .modifier(BeforeUpdateHost(isClear: isClear))
        .sensoryFeedback(.success, trigger: pairing.paired)
    }

    private var isClear: Bool {
        let sheets = navigation.showingAddComputer || navigation.connectionSheet != nil || navigation.reportSheet != nil || navigation.usageSheet != nil || navigation.captureSheet != nil
        return !sheets && !model.computers.isEmpty
    }

    private var listed: [String] {
        model.computers.map(\.id).filter { model.connection($0)?.listedDate != nil }
    }

    private var workspaceIDs: [[String]] {
        model.computers.map { computer in model.connection(computer.id)?.workspaces.map(\.id) ?? [] }
    }


}

struct RootShell: View {
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation

    @State private var visited: Set<CompanionTab> = []

    var body: some View {
        shell
    }

    @ViewBuilder
    private var shell: some View {
        if navigation.layout == .compact {
            tabView
        } else if case .section(let current) = shown(navigation.root) {
            ZStack {
                ForEach(tabs.filter { visited.contains($0) || $0 == current }, id: \.self) { tab in
                    let active = tab == current
                    TabRoot(tab: tab)
                        .opacity(active ? 1 : 0)
                        .allowsHitTesting(active)
                        .accessibilityHidden(!active)
                        .zIndex(active ? 1 : 0)
                        .environment(\.tabShown, active)
                }
            }
            .onChange(of: current, initial: true) { _, tab in visited.insert(tab) }
        }
    }

    private var tabView: some View {
        TabView(selection: Binding(get: { shown(navigation.root) }, set: { pick in
            guard case .section(let tab) = pick else { return }
            navigation.pick(tab)
        })) {
            sections
        }
        .tabViewStyle(.tabBarOnly)
        .tabBarMinimizeBehavior(.onScrollDown)
    }

    @TabContentBuilder<RootTab>
    private var sections: some TabContent<RootTab> {
        ForEach(tabs, id: \.self) { tab in
            Tab(tab.title, systemImage: tab.systemImage, value: RootTab.section(tab)) {
                TabRoot(tab: tab)
            }
        }
    }

    private func shown(_ root: RootTab) -> RootTab {
        guard case .section(let tab) = root, !tabs.contains(tab), let first = tabs.first else { return root }
        return .section(first)
    }

    private var tabs: [CompanionTab] {
        navigation.tabs(model)
    }
}

/// The voice panel stands over the tab bar, so it has to know where the bar begins.
private struct TabBarTop: View {
    let tab: CompanionTab
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        Color.clear.onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).maxY } action: { navigation.noteTabBar($0, of: tab) }
    }
}

struct TabRoot: View {
    let tab: CompanionTab
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        if let computer = navigation.computer, let connection = model.connection(computer), let plugin = CompanionPlugins.plugin(for: tab) {
            let context = PluginContext(model: model, connection: connection, navigation: navigation)
            let root = root(plugin, context)
            if navigation.layout == .compact {
                NavigationStack(path: Binding(get: { navigation.path(tab) }, set: { navigation.setPath($0, tab: tab) })) {
                    root
                        .navigationDestination(for: StackEntry.self) { entry in
                            DestinationView(entry: entry, tab: tab, context: context)
                        }
                }
                .toolbarVisibility(navigation.hidesTabBar(tab) ? .hidden : .automatic, for: .tabBar)
                .background { TabBarTop(tab: tab) }
                .environment(\.ownerTab, tab)
            } else {
                NavigationSplitView(columnVisibility: columns) {
                    NavigationStack(path: decks) {
                        listColumn(root)
                            .navigationDestination(for: StackEntry.self) { entry in listColumn(deck(entry, context)) }
                    }
                    .navigationSplitViewColumnWidth(ListColumn.width)
                } detail: {
                    TabDetail(tab: tab, plugin: plugin, context: context)
                        .background { SplitHidden() }
                }
                .navigationSplitViewStyle(SplitStyle(over: navigation.overlays(tab)))
                .environment(\.ownerTab, tab)
                .onChange(of: navigation.detail(tab).first) { _, first in
                    if first != nil, tab == navigation.listTab { navigation.listOver = false }
                }
            }
        } else {
            ContentUnavailableView("Connecting", systemImage: "desktopcomputer", description: Text("Waiting for the workspaces of your computer."))
        }
    }

    private func root(_ plugin: any CompanionPluginUI, _ context: PluginContext) -> AnyView {
        if context.connection.sample, tab == .agents || tab == .factory, let route = tab.route {
            return AnyView(ScreenRoot(context: context, route: route).tabRootChrome(context, title: plugin.title))
        }
        return plugin.makeRoot(context: context)
    }

    private func listColumn(_ list: some View) -> some View {
        list.background { TabBarTop(tab: tab) }.overlay(alignment: .leading) {
            if tab == .agents && navigation.menu.panes.listFocused {
                PaneBar(label: "Session list has keyboard focus", id: "list.focus")
            }
        }
        .toolbar { if tab == navigation.listTab { ListColumnTabs(tabs: navigation.tabs(model), owner: tab) } }
    }

    @ViewBuilder
    private func deck(_ entry: StackEntry, _ context: PluginContext) -> some View {
        if entry.destination == .inbox {
            InboxPlugin().makeRoot(context: context)
        } else {
            DestinationView(entry: entry, tab: tab, context: context)
                .navigationSubtitle(navigation.workspaceName(entry.workspace))
                .environment(\.listColumn, true)
        }
    }

    private var decks: Binding<[StackEntry]> {
        Binding(get: { navigation.columns(tab).decks }, set: { left in
            if left.count < navigation.columns(tab).ends.count { navigation.backInColumn(tab, to: left.count) }
        })
    }

    private var columns: Binding<NavigationSplitViewVisibility> {
        Binding(get: { navigation.listShown(tab, shown: tab == navigation.listTab) ? .doubleColumn : .detailOnly }, set: { visibility in
            let shown = tab == navigation.listTab
            guard shown, visibility != .automatic, (visibility != .detailOnly) != navigation.listShown(tab, shown: shown) else { return }
            navigation.toggleList(tab)
        })
    }
}

struct ListColumnTabs: ToolbarContent {
    let tabs: [CompanionTab]
    let owner: CompanionTab
    @Environment(AppNavigation.self) private var navigation

    var body: some ToolbarContent {
        ToolbarItem(placement: .bottomBar) {
            HStack(spacing: 0) {
                ForEach(tabs, id: \.self) { tab in
                    button(tab)
                }
            }
        }
    }

    private func button(_ tab: CompanionTab) -> some View {
        let selected = tab == owner
        return Button {
            navigation.pick(tab)
        } label: {
            VStack(spacing: 2) {
                Image(systemName: tab.systemImage)
                    .font(.system(size: 18, weight: .medium))
                    .frame(height: 22)
                Text(tab.title)
                    .font(.system(size: 10, weight: .medium))
            }
            .foregroundStyle(selected ? Color.accentColor : Color.primary)
            .frame(minWidth: 52, minHeight: 44)
        }
        .accessibilityLabel(tab.title)
        .accessibilityHint("Tab")
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

struct SplitHidden: UIViewRepresentable {
    func makeUIView(context: Context) -> Probe {
        Probe()
    }

    func updateUIView(_ probe: Probe, context: Context) {
        probe.concealed = !context.environment.tabShown
    }

    final class Probe: UIView {
        var concealed = false {
            didSet {
                guard concealed != oldValue else { return }
                apply()
                UIAccessibility.post(notification: .layoutChanged, argument: nil)
            }
        }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            apply()
        }

        #if DEBUG
        private static let hosts = NSMapTable<UIView, UISplitViewController>.weakToWeakObjects()
        #endif

        private func apply() {
            guard let split = sequence(first: self as UIResponder, next: \.next).lazy.compactMap({ $0 as? UISplitViewController }).first else { return }
            if concealed { split.view.endEditing(true) }
            let host = split.view.superview.flatMap { $0.subviews == [split.view] ? $0 : nil }
            #if DEBUG
            if let host {
                assert(Self.hosts.object(forKey: host).map { $0 === split } ?? true, "SplitHidden: two split views share one host view")
                Self.hosts.setObject(split, forKey: host)
            }
            #endif
            for view in [split.view, host].compactMap({ $0 }) {
                view.isHidden = concealed
                view.accessibilityElementsHidden = concealed
                view.accessibilityElements = concealed ? [] : nil
            }
        }
    }
}

extension EnvironmentValues {
    @Entry var tabShown = true
    @Entry var ownerTab: CompanionTab?
    /// The page is a list in the left column of the iPad.
    @Entry var listColumn = false
    @Entry var stackEntry: StackEntry?
}

struct TabFetch: Hashable {
    let workspace: String
    let shown: Bool
}

// Keep a single NavigationSplitView when a resize changes the list presentation.
private struct SplitStyle: NavigationSplitViewStyle {
    let over: Bool

    func makeBody(configuration: Configuration) -> AnyView {
        if over {
            return AnyView(ProminentDetailNavigationSplitViewStyle().makeBody(configuration: configuration))
        }
        return AnyView(BalancedNavigationSplitViewStyle().makeBody(configuration: configuration))
    }
}

struct TabDetail: View {
    let tab: CompanionTab
    let plugin: any CompanionPluginUI
    let context: PluginContext
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        Group {
            if let first = navigation.detail(tab).first {
                // Keep the split view's stack mounted. Replacing it after Back can
                // deliver a late onDisappear to the newly selected page.
                NavigationStack(path: Binding(get: { Array(navigation.detail(tab).dropFirst()) }, set: { path in
                    guard navigation.detail(tab).first == first else { return }
                    navigation.setDetail([first] + path, tab: tab)
                })) {
                    ChatDock(tab: tab, connection: context.connection) { DestinationView(entry: first, tab: tab, context: context) }
                        .id(first)
                        .modifier(DetailCapsule(tab: tab, context: context))
                        .navigationDestination(for: StackEntry.self) { entry in
                            ChatDock(tab: tab, connection: context.connection) { DestinationView(entry: entry, tab: tab, context: context) }
                        }
                }
            } else {
                ChatDock(tab: tab, connection: context.connection) { empty }
                    .modifier(DetailCapsule(tab: tab, context: context))
                    .toolbar { VoiceSlot(context: context) }
            }
        }
        .onChange(of: navigation.path(tab).first, initial: true) { _, first in
            guard tab == .wiki, let first, first.destination.wikiPage != nil, let key = navigation.workspaceKey else { return }
            navigation.lastWiki[key] = first
        }
    }

    private var empty: AnyView {
        switch navigation.columns(tab).decks.last?.destination {
        case .inbox?: InboxPlugin().makeEmptyDetail(context: context)
        case let list?: MorePlugin.emptyDetail(of: list, context: context)
        case nil: plugin.makeEmptyDetail(context: context)
        }
    }
}

struct DestinationView: View {
    let entry: StackEntry
    let tab: CompanionTab
    let context: PluginContext
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @State private var reading = DocumentReading()

    var body: some View {
        let context = entry.workspace.flatMap { key in model.connection(key.computer).map { PluginContext(model: model, connection: $0, navigation: navigation, workspace: key.workspace) } } ?? context
        (CompanionPlugins.destination(entry.destination, tab: tab, context: context) ?? AnyView(ContentUnavailableView("Not Found", systemImage: "questionmark")))
            .frame(maxWidth: .infinity)
            .modifier(PageBarModifier(reading: reading))
            .environment(\.readingView, readingView)
            .modifier(BackChipModifier(entry: entry, tab: tab))
            .modifier(SectionLineModifier(entry: entry, tab: tab))
            .environment(\.stackEntry, entry)
            .disabled(held)
    }

    private var held: Bool {
        guard let thing = model.hold.thing else { return false }
        return entry.destination == .of(entry: thing.id, target: thing.target) && (entry.workspace ?? navigation.workspaceKey) == thing.place
    }

    private var readingView: Bool {
        navigation.readingView && navigation.tab == tab && navigation.layout != .compact
    }
}

extension Destination {
    var isGatePage: Bool {
        if case .section(FactoryPluginInfo.id, let page?) = self { return page.hasPrefix("gate:") }
        return place.route == CompanionKit.ScreenRoute.factoryGate
    }

    var isAskDoc: Bool {
        if case .askDoc = self { return true }
        return false
    }

    var isSession: Bool {
        if case .session = self { return true }
        return false
    }
}

extension CompanionTab {
    var systemImage: String {
        switch self {
        case .agents: "sparkles"
        case .factory: "square.grid.3x2"
        case .backlog: "checklist"
        case .wiki: "book"
        case .more: "ellipsis.circle"
        }
    }
}

struct WelcomeView: View {
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @Environment(PairingFlow.self) private var pairing
    @Environment(DemoMode.self) private var demo: DemoMode?

    var body: some View {
        ContentUnavailableView {
            Label("Pair a Computer", systemImage: "macbook.and.iphone")
        } description: {
            Text("On your computer, choose Clubmate › Pair iPhone or iPad, then scan the code.")
            Text("Works over Tailscale, or through the relay without it.")
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
        } actions: {
            Button {
                navigation.scanOnPair = true
                navigation.showingAddComputer = true
            } label: {
                Label("Scan code", systemImage: "qrcode.viewfinder").prominentInk()
            }
            .buttonStyle(.glassProminent)
            .controlSize(.large)
            ForEach(model.joining.waits) { wait in
                Button { pairing.open(wait, navigation: navigation) } label: {
                    Label("\(wait.workspace) · \(wait.failure?.title ?? InvitationWords.waiting(wait.from))", systemImage: "person.badge.clock")
                        .lineLimit(2)
                }
                .buttonStyle(.glass)
                .controlSize(.large)
                .accessibilityIdentifier("welcome.wait." + wait.computerID)
            }
            if let demo, demo.available, demo.session == nil {
                Button {
                    Task { await demo.enter() }
                } label: {
                    if demo.starting {
                        ProgressView()
                    } else {
                        Label("Try demo", systemImage: "play.rectangle")
                    }
                }
                .buttonStyle(.glass)
                .controlSize(.large)
                .disabled(demo.starting)
                .accessibilityIdentifier("demo.try")
                .accessibilityHint("Opens the app with a sample computer and sample data")
            }
            VStack(spacing: 2) {
                Text("No Clubmate on your computer yet?")
                    .foregroundStyle(Color.captionInk)
                Link("github.com/ggfarmco/clubmate", destination: AddComputerView.macDownload)
            }
            .font(.footnote)
            .padding(.top, 12)
        }
    }
}
