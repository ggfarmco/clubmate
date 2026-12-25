import AppKit
import SwiftUI

import ClubmateKit

struct SettingsWorkspace {
    let id: String
    let name: String
    let store: WorkspaceUIStore?
    let open: Bool

    @MainActor
    func tree(_ page: WorkspacePage) -> SDUINode? {
        store?.slot("\(page.section).sidebar")?.tree
    }

    @MainActor
    var entries: [SettingsSearchEntry] {
        SettingsSearch.entries(workspace: id, name: name, tree: tree)
    }

    @MainActor
    var toTrust: Int {
        WorkspacePage.allCases.reduce(0) { $0 + $1.toTrust(in: tree($1)) }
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

    var new: (label: String, command: String)? {
        switch self {
        case .cron: ("New job", "cron.new")
        case .graphs: ("New graph", "agents.graph-new")
        case .hooks: ("New hook", "hooks.new")
        case .gates: ("New gate", "agents.gates.new")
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
        let name = "“\(object.item.label)”"
        return switch self {
        case .cron: "Change the cron job \(name) (\(object.id)): "
        case .graphs: "Change the graph \(name) (\(object.id.split(separator: ":").last.map(String.init) ?? object.id)): "
        case .hooks: "Change the hooks of \(name): "
        case .gates: "Change the land gate \(name) (\(object.id)): "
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
        if let store = workspace.store, workspace.open {
            let actions = WorkspacePageActions(app: app, navigator: navigator, workspace: workspace, store: store)
            Group {
                switch navigator.level {
                case .overview: WorkspaceOverview(workspace: workspace, plugins: plugins)
                case .folders: WorkspaceFolders(workspace: workspace, store: store, plugins: plugins, actions: actions, searching: searching)
                case .list(let page): WorkspaceSection(workspace: workspace, store: store, page: page, object: false, plugins: plugins, actions: actions).id(navigator.level.slot)
                case .object(let page): WorkspaceSection(workspace: workspace, store: store, page: page, object: true, plugins: plugins, actions: actions).id(navigator.level.slot)
                }
            }
            .background { WorkspaceSheets(store: store) }
            .onChange(of: store.screens) {
                if navigator.actedNow { app.windows.open(workspace.id) }
            }
            .onChange(of: store.terminalList) { _, root in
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

@MainActor
private struct WorkspacePageActions {
    static let back = "settings/back"
    static let ask = "settings/ask"

    let app: AppModel
    let navigator: SettingsNavigator
    let workspace: SettingsWorkspace
    let store: WorkspaceUIStore

    func act() {
        store.markUser()
        navigator.acted(in: workspace.id) { [store] in store.isOpen(AgentsSection.sheetSlot) }
    }

    func send(_ event: UIEvent, page: WorkspacePage) async -> Result<JSONValue, ClubmateError> {
        switch event.nodeId {
        case Self.back:
            navigator.back()
            return .success(.null)
        case Self.ask:
            if let object = object(page), let text = page.ask(object) { app.actions.ask(text, in: workspace.id) }
            return .success(.null)
        default: break
        }
        act()
        let result = await store.send(event)
        if case .success = result, navigator.level == .list(page), event.action == "select", let id = event.value.stringValue, let row = page.row(id, in: workspace.tree(page)) {
            navigator.enter(.object(page), row: row)
        }
        return result
    }

    func object(_ page: WorkspacePage) -> SDUITreeItem? {
        guard let title = store.slot("\(page.section).main")?.tree.firstNode(type: "header")?.string("title") else { return nil }
        let named = page.objects(in: workspace.tree(page)).filter { $0.item.label == title }
        return named.first { $0.id == navigator.row } ?? named.first
    }

    func new(_ page: WorkspacePage, banner: EventBanner?) {
        guard let new = page.new else { return }
        act()
        Task {
            if case .failure(let error) = await store.run(CommandInvocation(id: new.command)) {
                banner?.show(error.commandText)
            } else if page == .hooks {
                navigator.enter(.object(page))
            }
        }
    }

    func land(_ row: String, page: WorkspacePage, banner: EventBanner?) async {
        let tree = workspace.tree(page)
        guard let id = page.row(row, in: tree), let node = tree?.firstNode(type: "tree")?.id else { return navigator.found(nil) }
        let result = await store.send(UIEvent(workspaceId: workspace.id, slot: "\(page.section).sidebar", nodeId: node, action: "select", value: .string(id)))
        if case .failure(let error) = result { banner?.show(error.commandText) }
        guard navigator.wanted == row, navigator.level.page == page else { return }
        navigator.found(id)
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
            }
            group("Automation", [.cron, .graphs, .hooks])
            group("Code", [.gates])
            group("Diagnostics", [.processes])
        }
    }

    private func group(_ title: String, _ pages: [WorkspacePage]) -> some View {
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
            HStack(spacing: theme.spacing.l) {
                Image(systemName: SymbolName.resolve(icon))
                    .foregroundStyle(theme.muted)
                    .frame(width: theme.uiSize + 4)
                VStack(alignment: .leading, spacing: 3) {
                    Text(title).font(theme.ui).foregroundStyle(theme.foreground)
                    Text(caption).font(theme.uiSmall).foregroundStyle(theme.muted).lineLimit(1).truncationMode(.tail)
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
    let title: String
    @ViewBuilder let trailing: Trailing

    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.l) {
            HeaderBackChip(label: back, id: WorkspacePageActions.back) { navigator.back() }
                .settingsControl("back", radius: theme.radius.m) { navigator.back() }
            Text(title)
                .font(theme.heading)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .accessibilityAddTraits(.isHeader)
            Spacer(minLength: theme.spacing.l)
            trailing
        }
        .environment(\.settingsRow, "workspace/header")
        .transformPreference(SettingsPageRowsKey.self) { $0.rows.insert("workspace/header", at: 0) }
        .padding(.horizontal, SettingsMetrics.page.leading)
        .padding(.top, theme.spacing.xl)
        .frame(height: SettingsMetrics.header)
        .testNode("settings.page", role: "header", label: title)
    }
}

private struct WorkspaceSection: View {
    let workspace: SettingsWorkspace
    let store: WorkspaceUIStore
    let page: WorkspacePage
    let object: Bool
    let plugins: SettingsPlugins
    let actions: WorkspacePageActions

    @FocusState private var inside: Bool
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(EventBanner.self) private var banner: EventBanner?
    @Environment(\.theme) private var theme

    private var slot: String { "\(page.section).\(object ? "main" : "sidebar")" }

    var body: some View {
        let view = plugins.stopped(page.plugin) == nil && store.connected && navigator.wanted == nil ? store.slot(slot) : nil
        let title = view.flatMap { object ? $0.tree.firstNode(type: "header") : nil }
        VStack(alignment: .leading, spacing: 0) {
            if title == nil {
                WorkspaceHeader(back: object && page != .processes ? page.title : workspace.name, title: page.title) {
                    if !object, view != nil, !empty, let new = page.new {
                        SettingsButton(label: new.label, icon: "plus", kind: .primary) { actions.new(page, banner: banner) }
                    }
                }
            }
            if let view {
                if !object, empty { emptyRow }
                drawn(view, headed: title != nil)
            } else {
                WorkspaceMissing(title: page.title, plugin: page.plugin, plugins: plugins, store: store)
                Spacer(minLength: 0)
            }
        }
        .onPreferenceChange(SettingsPageRowsKey.self) { rows in MainActor.assumeIsolated { navigator.register(rows) } }
        .task(id: navigator.wanted.flatMap { store.slot("\(page.section).sidebar") == nil ? nil : $0 }) {
            guard let wanted = navigator.wanted, store.slot("\(page.section).sidebar") != nil else { return }
            await actions.land(wanted, page: page, banner: banner)
        }
        .onChange(of: gone) { if gone { navigator.back() } }
    }

    private var empty: Bool {
        page.empty != nil && page.objects(in: workspace.tree(page)).isEmpty
    }

    private var gone: Bool {
        guard object, let row = navigator.row, let tree = workspace.tree(page) else { return false }
        return page.row(row, in: tree) == nil
    }

    private func drawn(_ view: SlotView, headed: Bool) -> some View {
        SDUIView(node: object ? headed ? reheaded(view.tree) : view.tree : view.tree, slot: slot, workspaceID: workspace.id, rev: view.rev, drafts: store.drafts, opens: { [store] in store.openNewSession() }) { [actions, page] event in
            await actions.send(event, page: page)
        }
        .environment(\.openActivity) { [store, actions] in
            actions.act()
            store.show($0)
        }
        .environment(\.transcriptStores, store.transcripts)
        .environment(\.theme, theme.withGutter())
        .environment(\.focusRouter, navigator.router)
        .environment(\.sduiFocusSlot, slot)
        .environment(\.sidebarSlot, object ? nil : slot)
        .environment(\.sidebarField, object ? nil : store.textFieldID(slot))
        .focused($inside)
        .onChange(of: inside) { _, now in navigator.insidePlugin = now }
        .onDisappear { navigator.insidePlugin = false }
        .padding(.vertical, object ? 0 : theme.spacing.m)
        .background(object ? .clear : theme.surface1, in: RoundedRectangle(cornerRadius: theme.radius.l))
        .padding(.horizontal, object ? SettingsMetrics.page.leading - theme.withGutter().gutter : SettingsMetrics.page.leading)
        .padding(.bottom, SettingsMetrics.page.bottom)
    }

    private func reheaded(_ tree: SDUINode) -> SDUINode {
        let ask = actions.object(page).flatMap(page.ask) != nil
        return tree.replacingFirst("header") { header in
            var header = header
            header.props["back"] = .object(["id": .string(WorkspacePageActions.back), "label": .string(page == .processes ? workspace.name : page.title), "action": .string("back")])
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

    private var emptyRow: some View {
        SettingsSurface {
            SettingsLabelRow(anchor: "workspace/empty", title: page.empty?.title ?? "", caption: page.empty?.caption ?? "") {
                if let new = page.new {
                    SettingsButton(label: new.label, icon: "plus", kind: .primary) { actions.new(page, banner: banner) }
                }
            }
        }
        .padding(.horizontal, SettingsMetrics.page.leading)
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
    let store: WorkspaceUIStore

    @State private var late = false
    @State private var tries = 0
    @Environment(SettingsNavigator.self) private var navigator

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
        Task {
            await navigator.watchAgain()
            await store.reloadSections()
        }
    }
}

private extension SDUINode {
    func replacingFirst(_ type: String, _ change: (SDUINode) -> SDUINode) -> SDUINode {
        if self.type == type { return change(self) }
        guard let index = children.firstIndex(where: { $0.firstNode(type: type) != nil }) else { return self }
        var node = self
        node.children[index] = children[index].replacingFirst(type, change)
        return node
    }
}

private struct WorkspaceFolders: View {
    let workspace: SettingsWorkspace
    let store: WorkspaceUIStore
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
            if plugins.stopped(AgentsSection.id) == nil, let list = FolderList(store.slot(AgentsSection.foldersSlot)?.tree) {
                FolderListView(list: list, show: show, choose: { choose($0, $1, in: list) }) { navigator.back() }
                    .environment(\.paneCovered, searching || navigator.focus != nil)
                    .padding(.horizontal, SettingsMetrics.page.leading)
                    .onAppear { dispatch(list.tree, .named(FolderList.checkAction, .null)) }
            } else {
                WorkspaceMissing(title: "Folders", plugin: AgentsSection.id, plugins: plugins, store: store)
            }
        }
        .onPreferenceChange(SettingsPageRowsKey.self) { rows in MainActor.assumeIsolated { navigator.register(rows) } }
    }

    private var dispatch: SDUIDispatch {
        SDUIDispatch(slot: AgentsSection.foldersSlot, workspaceID: workspace.id, sink: { [store] in await store.send($0) }, banner: banner, menuClient: menu)
    }

    private func show(_ row: String) {
        store.showRow(row, in: AgentsSection.id)
        app.windows.open(workspace.id)
    }

    private func choose(_ entry: SDUIMenuEntry, _ row: FolderList.Row, in list: FolderList) {
        actions.act()
        if entry.action == FolderAction.newSession.rowAction {
            store.selectedSection = AgentsSection.id
            store.revealSidebar(AgentsSection.id)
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
        case SDUIClientAction.quitNvim: session.quitNvim(ActivityID.nvim(root: item))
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

private struct WorkspaceSheets: View {
    let store: WorkspaceUIStore

    @Environment(SettingsNavigator.self) private var navigator

    var body: some View {
        let open = store.isOpen(AgentsSection.sheetSlot)
        ZStack {
            if open, navigator.sheets == store.workspaceID {
                SlotPane(store: store, slot: AgentsSection.sheetSlot)
            }
        }
        .frame(width: 0, height: 0)
        .clipped()
        .onChange(of: open) { if !open { navigator.sheetClosed() } }
    }
}

struct WorkspaceSettingsWatch: View {
    let navigator: SettingsNavigator
    let workspace: SettingsWorkspace?

    @Environment(\.appearsActive) private var appearsActive

    private struct Visit: Equatable {
        let arrivals: Int
        let active: Bool
    }

    private struct Watch: Equatable {
        let store: WorkspaceUIStore?
        let pages: Set<WorkspacePage>

        nonisolated static func == (lhs: Watch, rhs: Watch) -> Bool {
            lhs.store === rhs.store && lhs.pages == rhs.pages
        }
    }

    var body: some View {
        let watch = Watch(store: workspace?.store, pages: pages)
        Color.clear
            .onChange(of: watch, initial: true) { old, new in
                if old.store !== new.store { old.store?.watchedPages = [] }
                navigator.watched = new.store
                new.store?.watchedPages = new.pages
            }
            .onChange(of: Visit(arrivals: navigator.arrivals, active: appearsActive)) {
                Task { await navigator.watchAgain() }
            }
            .onDisappear {
                navigator.watched = nil
                watch.store?.watchedPages = []
            }
    }

    private var pages: Set<WorkspacePage> {
        if navigator.searching { return Set(WorkspacePage.allCases) }
        guard navigator.page == .workspace else { return [.gates] }
        if let page = navigator.level.page { return [.gates, page] }
        return navigator.level == .overview ? Set(WorkspacePage.allCases) : [.gates]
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
