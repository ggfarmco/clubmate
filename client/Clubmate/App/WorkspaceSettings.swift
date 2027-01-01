import AppKit
import SwiftUI

import ClubmateClient
import ClubmateKit

struct SettingsWorkspace {
    let id: String
    let name: String
    let store: WindowShell?
    let screens: WorkspaceScreens?
    let open: Bool
    var isGuest = false

    /// A guest sees only the pages that their access gives. The owner sees each one, also that of a plugin that is off.
    @MainActor
    var pages: [WorkspacePage] {
        WorkspacePage.allCases.filter { !isGuest || screens?.routes.contains($0.route) == true }
    }

    @MainActor
    func tree(_ page: WorkspacePage) -> SDUINode? {
        screens?.seat(page == .processes ? ScreenSlot.processes : page.section + RoutedSlots.sidebar).drawn?.tree
    }

    @MainActor
    var entries: [SettingsSearchEntry] {
        SettingsSearch.entries(workspace: id, name: name, people: screens?.hasPeople == true, pages: pages, tree: tree)
    }

    @MainActor
    var toTrust: Int {
        pages.reduce(0) { $0 + $1.toTrust(in: tree($1)) }
    }
}

private extension WorkspacePage {
    var icon: String {
        switch self {
        case .cron: "clock"
        case .graphs: "point.3.connected.trianglepath.dotted"
        case .hooks: "bolt"
        case .gates: "checkmark.shield"
        case .processes: "waveform.path.ecg"
        }
    }

    var caption: String {
        switch self {
        case .cron: "Jobs that start agents at a set time"
        case .graphs: "Steps, roles and the paths between them"
        case .hooks: "Commands before and after an agent’s action"
        case .gates: "Checks before a branch lands"
        case .processes: "CPU, memory and who started each process"
        }
    }

    enum New {
        case command(String)
        case form(String)
    }

    /// The commands work only on the computer itself.
    func new(here: Bool) -> (label: String, way: New)? {
        switch self {
        case .cron: here ? ("New job", .command("cron.new")) : nil
        case .graphs: here ? ("New graph", .command("agents.graph-new")) : nil
        case .hooks: ("New hook", .form("hooks.edit"))
        case .gates: ("New gate", .form("agents.gates.edit"))
        case .processes: nil
        }
    }

    var empty: (title: String, caption: String)? {
        switch self {
        case .cron: ("No cron jobs", "A job starts an agent at a set time.")
        case .graphs: ("No graphs", "A graph passes work between agents in steps.")
        case .gates: ("No land gates", "A gate reviews a branch before it lands.")
        case .hooks, .processes: nil
        }
    }

    func ask(_ object: SDUITreeItem) -> String? {
        ask(object.item.label, object.id)
    }

    func ask(_ label: String, _ id: String) -> String? {
        let name = "“\(label)”"
        return switch self {
        case .cron: "Change the cron job \(name) (\(id)): "
        case .graphs: "Change the graph \(name) (\(id.split(separator: ":").last.map(String.init) ?? id)): "
        case .hooks: "Change the hooks of \(name): "
        case .gates: "Change the land gate \(name) (\(id)): "
        case .processes: nil
        }
    }
}

struct WorkspaceSettings: View {
    let workspace: SettingsWorkspace?
    let plugins: SettingsPlugins
    let searching: Bool

    @Environment(AppModel.self) private var app
    @Environment(SettingsNavigator.self) private var navigator

    var body: some View {
        if let workspace {
            content(workspace).id(workspace.id)
        } else {
            SettingsPageView(title: SettingsPage.workspace.title) {
                SettingsNotice(text: "No workspace is open.")
            }
        }
    }

    @ViewBuilder private func content(_ workspace: SettingsWorkspace) -> some View {
        if workspace.open, workspace.screens != nil {
            open(workspace, WorkspacePageActions(app: app, navigator: navigator, workspace: workspace, store: workspace.store))
                .onChange(of: workspace.store?.screens) { old, _ in
                    if old != nil, navigator.actedNow { app.windows.open(workspace.id) }
                }
                .onChange(of: workspace.store?.terminalList) { _, root in
                    if root != nil, navigator.actedNow { app.windows.open(workspace.id) }
                }
        } else {
            SettingsPageView(title: workspace.name) {
                SettingsCaption(SettingsPage.workspace.title).padding(.horizontal, SettingsMetrics.inset)
                SettingsSurface {
                    SettingsLabelRow(anchor: "workspace/closed", title: "\(workspace.name) is not open", caption: "Open it to see its folders, jobs and processes") {
                        SettingsButton(label: "Open \(workspace.name)", kind: .primary) { app.windows.open(workspace.id) }
                    }
                }
            }
        }
    }
}

extension WorkspaceSettings {
    @ViewBuilder private func open(_ workspace: SettingsWorkspace, _ actions: WorkspacePageActions) -> some View {
        switch navigator.level {
        case .overview: WorkspaceOverview(workspace: workspace, plugins: plugins)
        case .folders: WorkspaceFolders(workspace: workspace, plugins: plugins, actions: actions, searching: searching)
        case .people: WorkspacePeople(workspace: workspace, plugins: plugins)
        case .list(let page), .object(let page): section(workspace, page, actions)
        }
    }

    private func section(_ workspace: SettingsWorkspace, _ page: WorkspacePage, _ actions: WorkspacePageActions) -> some View {
        WorkspaceSection(workspace: workspace, store: workspace.store, page: page, object: navigator.level == .object(page), plugins: plugins, actions: actions).id(navigator.level.slot)
    }
}

@MainActor
private struct WorkspacePageActions {
    static let back = "settings/back"
    static let ask = "settings/ask"

    let app: AppModel
    let navigator: SettingsNavigator
    let workspace: SettingsWorkspace
    let store: WindowShell?

    func act() {
        store?.markUser()
        navigator.acted()
    }

    func own(_ event: UIEvent, page: WorkspacePage) -> Bool {
        switch event.nodeId {
        case Self.back: navigator.back()
        case Self.ask: ask(page).map { app.actions.ask($0, in: workspace.id) }
        default:
            act()
            return false
        }
        return true
    }

    func ask(_ page: WorkspacePage) -> String? {
        guard page == .cron else { return object(page).flatMap(page.ask) }
        guard let screen = workspace.screens?.seat(ScreenSlot.cronJob).drawn, screen.ref.route != ScreenRoute.cronRun,
              let id = screen.ref.params[ScreenRoute.id], id != "help", let title = screen.tree?.firstNode(type: "header")?.string("title") else { return nil }
        return page.ask(title, id)
    }

    func object(_ page: WorkspacePage) -> SDUITreeItem? {
        guard let title = workspace.screens?.seat(page.section + RoutedSlots.main).drawn?.tree?.firstNode(type: "header")?.string("title") else { return nil }
        let named = page.objects(in: workspace.tree(page)).filter { $0.item.label == title }
        return named.first { $0.id == navigator.row } ?? named.first
    }

    func new(_ page: WorkspacePage, banner: EventBanner?) {
        guard let new = page.new(here: WorkspaceKey(workspace.id).isLocal) else { return }
        act()
        switch new.way {
        case .form(let route):
            guard let screens = workspace.screens else { return }
            let params = page == .hooks ? screens.steps(page.section).first?.params.filter { ["project", "event"].contains($0.key) } : nil
            screens.push(screens.screen(route, params ?? [:]))
        case .command(let id):
            guard let store else { return banner?.show(ClubmateError.notRunning.commandText) ?? () }
            Task {
                if case .failure(let error) = await store.run(CommandInvocation(id: id)) { banner?.show(error.commandText) }
            }
        }
    }

    /// The list knows which page a row opens, so the row is pressed as the user would press it.
    func land(_ row: String, page: WorkspacePage) {
        let tree = workspace.tree(page), slot = page.section + RoutedSlots.sidebar
        guard let screens = workspace.screens, let id = page.row(row, in: tree), let node = tree?.firstNode(type: "tree")?.id else { return navigator.found(nil) }
        store?.markUser()
        screens.send(UIEvent(workspaceId: workspace.id, slot: slot, nodeId: node, action: "select", value: .string(id)), from: slot)
    }
}

private struct WorkspaceOverview: View {
    let workspace: SettingsWorkspace
    let plugins: SettingsPlugins

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private var other: String? {
        guard let active = app.windows.activeWorkspace, active != workspace.id else { return nil }
        return app.workspace(active)?.name
    }

    var body: some View {
        SettingsPageView(title: workspace.name) {
            SettingsCaption(SettingsPage.workspace.title).padding(.horizontal, SettingsMetrics.inset)
            if let other {
                SettingsSurface {
                    SettingsLabelRow(anchor: "workspace/elsewhere", title: workspace.name, caption: "Workspace of this page · the window shows \(other)") {
                        SettingsButton(label: "Show in window") { app.windows.open(workspace.id) }
                    }
                }
            }
            SettingsSurface {
                WorkspaceRow(level: .folders, icon: "folder", title: "Folders", caption: "Project folders and what runs in them", value: app.workspace(workspace.id).map { "\($0.folders.count)" })
                if workspace.screens?.hasPeople == true {
                    WorkspaceRow(level: .people, icon: "person.2", title: "People", caption: "Who can work here, their access and invitations", value: nil)
                }
            }
            group("Automation", [.cron, .graphs, .hooks])
            group("Code", [.gates])
            group("Diagnostics", [.processes])
        }
    }

    @ViewBuilder
    private func group(_ title: String, _ all: [WorkspacePage]) -> some View {
        let pages = all.filter(workspace.pages.contains)
        if !pages.isEmpty {
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                SettingsSectionTitle(title)
                SettingsSurface {
                    ForEach(pages, id: \.self) { page in
                        let tree = workspace.tree(page)
                        WorkspaceRow(level: WorkspaceSettingsLevel(WorkspaceSettingsPlace(workspace.id, page: page)), icon: page.icon, title: page.title, caption: page.caption, value: value(page, tree), toTrust: page.toTrust(in: tree))
                    }
                }
            }
        }
    }

    private func value(_ page: WorkspacePage, _ tree: SDUINode?) -> String? {
        guard let plugin = plugins.list?.first(where: { $0.id == page.plugin }) else { return page.summary(in: tree) }
        if !plugins.isEnabled(plugin) { return "off" }
        return plugin.state == "failed" ? "failed" : page.summary(in: tree)
    }
}

private struct WorkspaceRow: View {
    let level: WorkspaceSettingsLevel
    let icon: String
    let title: String
    let caption: String
    let value: String?
    var toTrust = 0

    @State private var hovering = false
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: open) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                Image(systemName: SymbolName.resolve(icon))
                    .foregroundStyle(theme.muted)
                    .frame(width: theme.uiSize + 4)
                VStack(alignment: .leading, spacing: 3) {
                    Text(title).font(theme.ui).foregroundStyle(theme.foreground)
                    Text(caption).font(theme.uiSmall).foregroundStyle(theme.muted).multilineTextAlignment(.leading).wholeText()
                }
                Spacer(minLength: theme.spacing.l)
                if toTrust > 0 { BadgeLabel(text: "\(toTrust) to trust", tone: theme.warningInk).fixedSize() }
                if let value { Text(value).font(theme.ui).foregroundStyle(theme.text2).monospacedDigit().fixedSize() }
                Image(systemName: "chevron.right").font(theme.glyph).foregroundStyle(theme.muted)
            }
            .padding(.horizontal, SettingsMetrics.inset)
            .padding(.vertical, theme.spacing.l)
            .frame(maxWidth: .infinity, alignment: .leading)
            .rowHighlight(hovering ? theme.hover : .clear, text: SettingsMetrics.inset)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .settingsControl("open", radius: theme.radius.m, run: open)
        .settingsRowAnchor("workspace/\(title)", title: [title, value].compactMap(\.self).joined(separator: " · "))
    }

    private func open() {
        navigator.enter(level)
    }
}

private struct WorkspaceHeader<Trailing: View>: View {
    let back: String
    /// The back label is a page's title, not the name of a workspace.
    var generated = false
    let title: String
    @ViewBuilder let trailing: Trailing

    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    var body: some View {
        ViewThatFits(in: .horizontal) {
            row(yields: false)
            row(yields: true)
        }
        .environment(\.settingsRow, "workspace/header")
        .transformPreference(SettingsPageRowsKey.self) { $0.rows.insert("workspace/header", at: 0) }
        .padding(.horizontal, SettingsMetrics.page.leading)
        .padding(.top, theme.spacing.xl)
        .frame(minHeight: SettingsMetrics.header)
        .testNode("settings.page", role: "header", label: title)
    }

    /// The back chip that names the workspace shortens first; the page's own title takes a second line at worst.
    private func row(yields: Bool) -> some View {
        HStack(spacing: theme.spacing.l) {
            HeaderBackChip(label: back, id: WorkspacePageActions.back, yields: yields && !generated) { navigator.back() }
                .settingsControl("back", radius: theme.radius.m) { navigator.back() }
            Text(title)
                .font(theme.heading)
                .foregroundStyle(theme.foreground)
                .wholeText()
                .fixedSize(horizontal: !yields, vertical: false)
                .layoutPriority(1)
                .accessibilityAddTraits(.isHeader)
            Spacer(minLength: theme.spacing.l)
            trailing.fixedSize()
        }
    }
}

private struct WorkspaceSection: View {
    let workspace: SettingsWorkspace
    let store: WindowShell?
    let page: WorkspacePage
    let object: Bool
    let plugins: SettingsPlugins
    let actions: WorkspacePageActions

    @Environment(SettingsNavigator.self) private var navigator
    @Environment(EventBanner.self) private var banner: EventBanner?
    @Environment(\.theme) private var theme

    private var slot: String { page.section + (object ? RoutedSlots.main : RoutedSlots.sidebar) }

    /// A row that a link or the search names, once the list with it is here.
    private var landing: String? {
        guard let wanted = navigator.wanted, SectionRoute.settings(page)?.takesRow == false, workspace.tree(page) != nil else { return nil }
        return wanted
    }

    var body: some View {
        let stopped = plugins.stopped(page.plugin)
        let model = stopped.map(plugins.isEnabled) != false ? workspace.screens?.seat(slot).drawn : nil
        let tree = model?.tree
        let title = tree.flatMap { object ? $0.firstNode(type: "header") : nil }
        VStack(alignment: .leading, spacing: 0) {
            if title == nil {
                WorkspaceHeader(back: object && page != .processes ? page.title : workspace.name, generated: object && page != .processes, title: page.title) {
                    if page != .hooks, !object, tree != nil, !empty, let new = page.new(here: WorkspaceKey(workspace.id).isLocal) {
                        SettingsButton(label: new.label, icon: "plus", kind: .primary) { actions.new(page, banner: banner) }
                    }
                }
            }
            if case .stopped? = model?.status, tree != nil, let stopped {
                PluginStoppedCard(plugin: stopped, plugins: plugins)
                    .padding(.horizontal, SettingsMetrics.page.leading)
                    .padding(.vertical, theme.spacing.m)
            }
            if tree != nil, !object, empty { emptyRow }
            if let screens = workspace.screens, model != nil {
                routed(screens, headed: title != nil)
            } else {
                missing
                Spacer(minLength: 0)
            }
        }
        .onPreferenceChange(SettingsPageRowsKey.self) { rows in MainActor.assumeIsolated { navigator.register(rows) } }
        .keyMonitor(active: page == .hooks && tree != nil && !navigator.searching, gate: true) { event in
            guard KeyCombo("cmd+n")?.fires(on: event, overMenu: true) == true else { return false }
            actions.new(page, banner: banner)
            return true
        }
        .onChange(of: landing, initial: true) { _, row in
            if let row { actions.land(row, page: page) }
        }
    }

    private var empty: Bool {
        page.empty != nil && page.objects(in: workspace.tree(page)).isEmpty
    }

    private var missing: some View {
        WorkspaceMissing(title: page.title, plugin: page.plugin, plugins: plugins) { [app = actions.app, store] in
            app.retry()
            await store?.reloadSections()
        }
    }

    private func routed(_ screens: WorkspaceScreens, headed: Bool) -> some View {
        VStack(spacing: 0) {
            pane(screens, slot) { tree in
                // HSplitView sizes its panes to the window, including the Settings header.
                // Use the split that measures the available space below the header.
                if page == .hooks, tree.type == "split" {
                    var split = tree
                    split.props["aside"] = .bool(true)
                    return split
                }
                if object && headed { return reheaded(tree) }
                return page != .processes && !object ? marked(tree, screens.last[page]) : tree
            }
            if page == .processes, screens.seat(ScreenSlot.process).drawn?.tree != nil {
                pane(screens, ScreenSlot.process) { $0 }
                    .fixedSize(horizontal: false, vertical: true)
                    .overlay(alignment: .top) { theme.border.frame(height: 1) }
            }
        }
        .modifier(framed)
    }

    private func pane(_ screens: WorkspaceScreens, _ slot: String, _ change: @escaping (SDUINode) -> SDUINode) -> some View {
        ScreenPane(screens: screens, slot: slot, stopShown: false, change: change, own: { [actions, page] in actions.own($0, page: page) }) {
            missing.frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
    }

    private var framed: SectionFrame { SectionFrame(slot: slot, object: object, field: object ? nil : store?.textFieldID(slot)) }

    private func reheaded(_ tree: SDUINode) -> SDUINode {
        let ask = actions.ask(page) != nil
        return selected(tree).replacingFirst("header") { header in
            var header = header
            header.props["back"] = .object(["id": .string(WorkspacePageActions.back), "label": .string(backLabel), "action": .string("back")])
            guard ask else { return header }
            header.children = [SDUINode(type: "button", id: WorkspacePageActions.ask, props: ["label": .string("Ask an agent"), "icon": .string("sparkles"), "variant": .string("primary"), "action": .string("ask")])] + header.children.map { child in
                guard child.string("variant") == "primary" else { return child }
                var child = child
                child.props["variant"] = .string("secondary")
                return child
            }
            return header
        }
    }

    private var backLabel: String {
        if page == .graphs, navigator.gateOrigin != nil { return WorkspacePage.gates.title }
        guard page != .processes else { return workspace.name }
        guard let screen = workspace.screens?.seat(slot).drawn?.ref, screen.route == ScreenRoute.cronRun else { return page.title }
        return page.objects(in: workspace.tree(page)).first { $0.id == screen.params[ScreenRoute.id] }?.item.label ?? page.title
    }

    private func selected(_ tree: SDUINode) -> SDUINode {
        guard page == .processes else { return tree }
        let process = workspace.screens?.seat(ScreenSlot.process).drawn?.ref.params
        return tree.replacingFirst("table") { table in
            var table = table
            table.props["selected"] = process.flatMap { ref in ref["pid"].flatMap { pid in ref["start"].map { .string("\(pid)-\($0)") } } }
            return table
        }
    }

    private func marked(_ tree: SDUINode, _ job: String?) -> SDUINode {
        let rows = page.objects(in: tree)
        let job = job.map { job in rows.first { $0.id == job || $0.id.hasSuffix(":" + job) }?.id ?? job }
        return tree.replacingFirst("tree") { list in
            var list = list
            list.props["selected"] = .string(job ?? rows.first?.id ?? (page == .cron ? "help" : ""))
            return list
        }
    }

    private var emptyRow: some View {
        SettingsSurface {
            SettingsLabelRow(anchor: "workspace/empty", title: page.empty?.title ?? "", caption: page.empty?.caption ?? "") {
                if let new = page.new(here: WorkspaceKey(workspace.id).isLocal) {
                    SettingsButton(label: new.label, icon: "plus", kind: .primary) { actions.new(page, banner: banner) }
                }
            }
        }
        .padding(.horizontal, SettingsMetrics.page.leading)
    }
}

private struct SectionFrame: ViewModifier {
    let slot: String
    let object: Bool
    let field: String?

    @FocusState private var inside: Bool
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        content
            .environment(\.theme, theme.withGutter())
            .environment(\.focusRouter, navigator.router)
            .environment(\.sduiFocusSlot, slot)
            .environment(\.sidebarSlot, object ? nil : slot)
            .environment(\.sidebarField, field)
            .focused($inside)
            .onChange(of: inside) { _, now in navigator.insidePlugin = now }
            .onDisappear { navigator.insidePlugin = false }
            .padding(.vertical, object ? 0 : theme.spacing.m)
            .background(object ? .clear : theme.surface1, in: RoundedRectangle(cornerRadius: theme.radius.l))
            .padding(.horizontal, object ? SettingsMetrics.page.leading - theme.withGutter().gutter : SettingsMetrics.page.leading)
            .padding(.bottom, SettingsMetrics.page.bottom)
    }
}

private extension SettingsPlugins {
    func stopped(_ id: String) -> PluginStatus? {
        list?.first { $0.id == id }.flatMap { !isEnabled($0) || $0.state == "failed" || $0.state == "backoff" ? $0 : nil }
    }
}

private struct WorkspaceMissing: View {
    let title: String
    let plugin: String
    let plugins: SettingsPlugins
    let again: @MainActor () async -> Void

    @State private var late = false
    @State private var tries = 0
    private static let answerWait = Duration.seconds(6)

    var body: some View {
        Group {
            if let stopped = plugins.stopped(plugin), !plugins.isEnabled(stopped) {
                SettingsSurface { PluginOffRow(plugin: stopped, plugins: plugins) }
            } else if let stopped = plugins.stopped(plugin) {
                PluginStoppedCard(plugin: stopped, plugins: plugins)
            } else if late {
                SettingsSurface {
                    SettingsLabelRow(anchor: "workspace/failed", title: "\(title) did not answer", caption: "Check the connection and try again.") {
                        SettingsButton(label: "Try again", action: retry)
                    }
                }
            } else {
                ProgressView().controlSize(.small).padding(SettingsMetrics.inset)
            }
        }
        .padding(.horizontal, SettingsMetrics.page.leading)
        .task(id: tries) {
            late = false
            try? await Task.sleep(for: Self.answerWait)
            if !Task.isCancelled { late = true }
        }
    }

    private func retry() {
        tries += 1
        Task { await again() }
    }
}

private struct WorkspacePeople: View {
    let workspace: SettingsWorkspace
    let plugins: SettingsPlugins

    @Environment(AppModel.self) private var app
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    /// The devices of another computer are not in the Connections of this Mac.
    private var connections: (@MainActor (String?) -> Void)? {
        guard WorkspaceKey(workspace.id).isLocal else { return nil }
        return { [navigator] in navigator.show(SettingsRequest(.phone, anchor: $0.map { "devices/\($0)" })) }
    }

    private var missing: some View {
        WorkspaceMissing(title: "People", plugin: ThisMacIdentity.plugin, plugins: plugins) { [app] in app.retry(workspace.id) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            WorkspaceHeader(back: workspace.name, title: "People") { EmptyView() }
            if let screens = workspace.screens {
                ScreenPane(screens: screens, slot: ScreenSlot.people) {
                    missing.frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                }
                .environment(\.theme, theme.withGutter())
                .environment(\.focusRouter, navigator.router)
                .environment(\.sduiFocusSlot, ScreenSlot.people)
                .environment(\.openConnections, connections)
                .padding(.horizontal, SettingsMetrics.page.leading - theme.withGutter().gutter)
                .padding(.bottom, SettingsMetrics.page.bottom)
            }
        }
        .onPreferenceChange(SettingsPageRowsKey.self) { rows in MainActor.assumeIsolated { navigator.register(rows) } }
    }
}

private struct WorkspaceFolders: View {
    let workspace: SettingsWorkspace
    let plugins: SettingsPlugins
    let actions: WorkspacePageActions
    let searching: Bool

    @Environment(AppModel.self) private var app
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(EventBanner.self) private var banner: EventBanner?

    var body: some View {
        SettingsPageColumn {
            WorkspaceHeader(back: workspace.name, title: "Folders") {
                SettingsButton(label: "Add folder", icon: "plus") { app.actions.addFolder(to: workspace.id) }
            }
            if plugins.stopped(AgentsSection.id) == nil, let list = FolderList(workspace.screens?.seat(ScreenSlot.folders).drawn?.tree) {
                FolderListView(list: list, show: show, choose: { choose($0, $1, in: list) }) { navigator.back() }
                    .environment(\.paneCovered, searching || navigator.focus != nil)
                    .padding(.horizontal, SettingsMetrics.page.leading)
                    .onAppear { dispatch(list.tree, .named(FolderList.checkAction, .null)) }
            } else {
                WorkspaceMissing(title: "Folders", plugin: AgentsSection.id, plugins: plugins) { [app, store = workspace.store] in
                    app.retry()
                    await store?.reloadSections()
                }
            }
        }
        .onPreferenceChange(SettingsPageRowsKey.self) { rows in MainActor.assumeIsolated { navigator.register(rows) } }
    }

    private var dispatch: SDUIDispatch {
        SDUIDispatch(slot: ScreenSlot.folders, workspaceID: workspace.id, sink: { @MainActor [screens = workspace.screens] event in
            screens?.send(event, from: ScreenSlot.folders)
            return .success(.null)
        }, banner: banner, menuClient: menu)
    }

    private func show(_ row: String) {
        workspace.store?.showRow(row, in: AgentsSection.id)
        app.windows.open(workspace.id)
    }

    private func choose(_ entry: SDUIMenuEntry, _ row: FolderList.Row, in list: FolderList) {
        actions.act()
        if entry.action == FolderAction.newSession.rowAction {
            workspace.store?.selectedSection = AgentsSection.id
            workspace.store?.revealSidebar(AgentsSection.id)
            app.windows.open(workspace.id)
        }
        dispatch.choose(entry, item: row.id, in: list.tree)
    }

    private func menu(_ action: String, _ item: String) -> Bool {
        guard let session = app.sessions.existing(workspace.id) else { return false }
        switch action {
        case SDUIClientAction.switchBranch:
            app.windows.open(workspace.id)
            session.chooseBranch(repo: RowSplit.worktree(item))
        case SDUIClientAction.newWorktree:
            guard let repo = RowSplit.worktree(item) else { return false }
            app.windows.open(workspace.id)
            session.newWorktree(repo: repo)
        case SDUIClientAction.addFolder: app.actions.addFolder(to: workspace.id)
        default: return false
        }
        return true
    }
}

private struct SettingsPageColumn<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 0) { content }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

struct WorkspaceSettingsWatch: View {
    let navigator: SettingsNavigator
    let workspace: SettingsWorkspace?

    private struct Held: Equatable {
        let screens: WorkspaceScreens?
        let pages: Set<WorkspacePage>
        let level: WorkspaceSettingsLevel?
        let wanted: String?

        nonisolated static func == (lhs: Held, rhs: Held) -> Bool {
            lhs.screens === rhs.screens && lhs.pages == rhs.pages && lhs.level == rhs.level && lhs.wanted == rhs.wanted
        }
    }

    var body: some View {
        Color.clear
            .onChange(of: Held(screens: workspace?.screens, pages: pages, level: level, wanted: navigator.wanted), initial: true) { old, new in
                if old.screens !== new.screens { old.screens?.settings([], nil, wanted: nil) }
                navigator.screens = new.screens
                new.screens?.navigator = navigator
                new.screens?.settings(new.pages, new.level, wanted: new.wanted)
            }
            .onDisappear {
                workspace?.screens?.settings([], nil, wanted: nil)
            }
    }

    private var level: WorkspaceSettingsLevel? {
        navigator.page == .workspace && !navigator.searching ? navigator.level : nil
    }

    private var pages: Set<WorkspacePage> {
        let all = Set(workspace?.pages ?? WorkspacePage.allCases)
        if navigator.searching { return all }
        guard navigator.page == .workspace else { return all.intersection([.gates]) }
        if let page = navigator.level.page { return all.intersection([.gates]).union([page]) }
        return navigator.level == .overview ? all : all.intersection([.gates])
    }
}

struct WorkspaceSidebarRow: View {
    let workspace: SettingsWorkspace
    let selected: Bool
    let idle: Bool
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let toTrust = workspace.toTrust
        Button(action: action) {
            HStack(spacing: 10) {
                Image(systemName: "folder")
                    .font(.system(size: 14))
                    .foregroundStyle(theme.accentInk)
                    .frame(width: 28, height: 28)
                    .background(RoundedRectangle(cornerRadius: 7).fill(theme.accent.opacity(0.18)))
                VStack(alignment: .leading, spacing: 0) {
                    Text(workspace.name)
                        .font(theme.ui)
                        .foregroundStyle(theme.foreground)
                        .truncationMode(.label)
                    Text(SettingsPage.workspace.title)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                }
                .lineLimit(1)
                Spacer(minLength: 0)
                if toTrust > 0 { BadgeLabel(text: "\(toTrust)", tone: theme.warningInk).fixedSize() }
            }
            .padding(.horizontal, 8)
            .frame(height: theme.uiSize * 3.4 + 3)
            .background(SettingsSelection(selected: selected, hovering: hovering, idle: idle, radius: theme.radius.m))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help(toTrust > 0 ? "\(workspace.name) · \(toTrust) to trust" : workspace.name)
        .accessibilityAddTraits(selected ? .isSelected : [])
        .testNode("settings.sidebar.workspace", role: "row", label: selected ? "\(workspace.name) · selected" : workspace.name)
    }
}
