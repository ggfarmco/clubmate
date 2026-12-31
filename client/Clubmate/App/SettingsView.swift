import SwiftUI

import ClubmateDocument
import ClubmateKit

struct SettingsView: View {
    @Bindable var settings: AppSettings

    @Environment(AppModel.self) private var app
    @Environment(\.appearsActive) private var appearsActive
    @Environment(\.theme) private var theme
    @State private var plugins = SettingsPlugins()
    @State private var titlebar: CGFloat = 32
    @FocusState private var searchFocused: Bool

    private var navigator: SettingsNavigator { app.settingsNavigator }

    var body: some View {
        let facts = SettingsNativeFacts(app: app, settings: settings, plugins: plugins, mac: thisMac)
        let groups = navigator.searching ? SettingsSearch.results(navigator.query, in: (workspace?.entries ?? []) + facts.entries) : []
        let _ = navigator.hits = groups.flatMap(\.hits)
        let _ = navigator.topics = plugins.topics
        Color.clear
            .frame(width: SettingsMetrics.window.width - (navigator.sidebarHidden ? SettingsMetrics.sidebar(theme) : 0), height: SettingsMetrics.window.height - titlebar)
            .overlay {
                HStack(spacing: 0) {
                    if !navigator.sidebarHidden {
                        SettingsSidebar(plugins: plugins, mac: thisMac, workspace: workspace, searchFocused: $searchFocused)
                    }
                    detail(groups, facts)
                        .padding(.top, navigator.sidebarHidden ? SettingsMetrics.titlebar : 0)
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                        .background(theme.background)
                        .eventBanner(app.settingsBanner)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .overlay(alignment: .topLeading) {
                    SidebarButton(id: "settings.sidebar.toggle", shown: !navigator.sidebarHidden, action: toggleSidebar)
                        .padding(.leading, SettingsMetrics.lights)
                        .frame(height: titlebar)
                }
                .ignoresSafeArea()
            }
        .font(theme.ui)
        .foregroundStyle(theme.foreground)
        .tint(theme.accentInk)
        .environment(navigator)
        .environment(\.openPage) { [app] in app.openPage($0) }
        .environment(\.nativeSettings, facts.state)
        .toolbar(removing: .title)
        .toolbarBackgroundVisibility(.hidden, for: .windowToolbar)
        .background(WindowObserver { } onAttach: { [surface = NSColor(theme.surface1), dark = theme.isDark] window in
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.styleMask.insert(.fullSizeContentView)
            window.backgroundColor = surface
            let inset = window.frame.height - window.contentLayoutRect.height
            if inset > 0, inset != titlebar { Task { @MainActor in titlebar = inset } }
        } onClose: { [navigator] in navigator.closed() })
        .background { WorkspaceSettingsWatch(navigator: navigator, workspace: workspace) }
        .background { SectionSheet(screens: workspace?.screens, slot: ScreenSlot.settingsSheet).environment(\.focusRouter, navigator.router) }
        .background { SectionSheet(screens: app.client.screens(""), slot: ScreenSlot.settingsSheet).environment(\.focusRouter, navigator.router) }
        .onChange(of: drawnPlugins, initial: true) { _, drawn in
            app.client.screens("")?.navigator = navigator
            app.client.screens("")?.settings(of: drawn)
        }
        .onDisappear { app.client.screens("")?.settings(of: []) }
        .onAppear { navigator.opened(in: app.windows.activeWorkspace) }
        .onChange(of: app.workspaceStore?.workspaces.map(\.id)) { if workspace == nil { navigator.opened(in: app.windows.activeWorkspace) } }
        .keyMonitor(active: true, fallback: true, handle: handle)
        .onChange(of: navigator.finds) { _, _ in findInDrawnSidebar() }
        .onChange(of: navigator.arrivals) { _, _ in searchFocused = false }
        .task(id: SettingsFollowKey(client: app.supervisor.client.map(ObjectIdentifier.init), active: appearsActive)) {
            await plugins.follow(app.supervisor.client, active: appearsActive)
        }
        .task(id: SettingsFollowKey(client: app.supervisor.client.map(ObjectIdentifier.init), active: appearsActive)) {
            guard appearsActive else { return }
            await app.remoteDevices.load()
        }
    }

    /// The plugins whose settings are open: all of them while the user searches.
    private var drawnPlugins: Set<String> {
        guard app.client.online || app.client.screens("") != nil else { return [] }
        let running = plugins.sorted.filter { $0.isEnabled && $0.declaresSettings && $0.id != ThisMacIdentity.plugin }.map(\.id)
        if navigator.searching { return Set(running) }
        let page = navigator.page
        return Set(running.filter { page == .plugins ? SettingsPage.topic(plugin: $0) == nil : page.plugins.contains($0) })
    }

    private var workspace: SettingsWorkspace? {
        guard let id = navigator.workspace, let name = app.workspaceStore == nil ? app.launchCache.record(id)?.name : app.workspace(id)?.name else { return nil }
        let session = app.sessions.existing(id)
        return SettingsWorkspace(id: id, name: name, store: session?.store, screens: session?.screens, open: app.windows.openWorkspaces.contains(id), isGuest: app.hosts.host(id)?.isGuest == true)
    }

    private func toggleSidebar() {
        navigator.toggleSidebar()
    }

    private var thisMac: ThisMacIdentity {
        ThisMacIdentity(model: app.remoteDevices, remote: plugins.list?.first { $0.id == ThisMacIdentity.plugin }, loaded: plugins.list != nil)
    }

    @ViewBuilder private func detail(_ groups: [SettingsHitGroup], _ facts: SettingsNativeFacts) -> some View {
        if navigator.searching {
            SettingsResults(groups: groups)
        } else {
            page(facts).id(navigator.page)
        }
    }

    @ViewBuilder private func page(_ facts: SettingsNativeFacts) -> some View {
        switch navigator.page {
        case .thisMac: ThisMacSettings(mac: thisMac, model: app.remoteDevices)
        case .agents: TopicPage(page: .agents, plugins: plugins) { EmptyView() }
        case .voice: TopicPage(page: .voice, plugins: plugins) { EmptyView() }
        case .awake: TopicPage(page: .awake, plugins: plugins) { EmptyView() }
        case .secrets: TopicPage(page: .secrets, plugins: plugins) { EmptyView() }
        case .privacy: TopicPage(page: .privacy, plugins: plugins) { EmptyView() }
        case .code: CodeSettings(plugins: plugins)
        case .text: TextSettings(settings: settings, facts: facts)
        case .phone: DevicesSettings(model: app.remoteDevices, connecting: app.connecting, plugins: plugins, blocked: app.client.connection.status.blocked("change these settings"))
        case .shortcuts: ShortcutsSettings(plugins: plugins)
        case .plugins: PluginsSettings(plugins: plugins)
        case .workspace: WorkspaceSettings(workspace: workspace, plugins: plugins, searching: searchFocused)
        }
    }

    private func findInDrawnSidebar() {
        guard navigator.finding else { return selectSearch() }
        Task {
            try? await Task.sleep(for: .milliseconds(50))
            navigator.finding = false
            selectSearch()
        }
    }

    private func selectSearch() {
        searchFocused = true
        Task { (NSApp.keyWindow?.firstResponder as? NSTextView)?.selectAll(nil) }
    }

    private func handle(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        if flags == .command, event.keyCode == 3 {
            guard !ShortcutOverrides.shared.recording else { return false }
            navigator.find()
            return true
        }
        if ShortcutOverrides.shared.keys(AppShortcuts.toggleSidebar).compactMap({ KeyCombo($0) }).contains(where: { $0.fires(on: event, overMenu: true) }) {
            toggleSidebar()
            return true
        }
        guard flags.isEmpty || flags == .shift && event.keyCode == 48 else { return false }
        let window = event.window
        if let text = window?.firstResponder as? NSTextView {
            if text.hasMarkedText() { return false }
            if searchFocused { return handleSearch(event, window: window) }
            guard navigator.fieldFocused, event.keyCode == 48 || event.keyCode == 53 else { return false }
            window?.makeFirstResponder(nil)
            if event.keyCode == 53, navigator.page == .phone, app.connecting.isOpen { app.connecting.close() }
            if event.keyCode == 48 { navigator.stepControl(flags == .shift ? -1 : 1) }
            return true
        }
        if navigator.searching { return handleSearch(event, window: window) }
        if event.keyCode == 53, navigator.page == .phone, app.connecting.isOpen {
            app.connecting.close()
            return true
        }
        if navigator.showsPluginPage { return handlePlugin(event, flags, window) }
        switch event.keyCode {
        case 125: arrow(1)
        case 126: arrow(-1)
        case 48: navigator.stepControl(flags == .shift ? -1 : 1)
        case 124: navigator.stepControl(1)
        case 123 where navigator.focus != nil: navigator.stepControl(-1)
        case 36 where navigator.focus != nil, 76 where navigator.focus != nil, 49 where navigator.focus != nil: navigator.activate()
        case 53 where navigator.focus != nil: navigator.blur()
        case 53: return navigator.back()
        default: return false
        }
        return true
    }

    private func handlePlugin(_ event: NSEvent, _ flags: NSEvent.ModifierFlags, _ window: NSWindow?) -> Bool {
        switch event.keyCode {
        case 125, 126:
            if !navigator.insidePlugin { navigator.stepPage(event.keyCode == 125 ? 1 : -1) }
        case 48 where !navigator.insidePlugin && flags != .shift && navigator.page == .workspace:
            navigator.stepIn { window?.selectNextKeyView(nil) }
        case 36 where navigator.focus != nil, 76 where navigator.focus != nil, 49 where navigator.focus != nil: navigator.activate()
        case 48 where !navigator.insidePlugin && flags != .shift, 124 where !navigator.insidePlugin:
            navigator.enterPlugin { window?.selectNextKeyView(nil) }
        case 53 where navigator.insidePlugin, 123 where navigator.insidePlugin:
            navigator.leavePlugin()
            if navigator.sidebarHidden { window?.makeFirstResponder(nil) }
        case 53: return navigator.back()
        default: return false
        }
        return true
    }

    private func arrow(_ step: Int) {
        if navigator.focus == nil { return navigator.stepPage(step) }
        if !navigator.adjust(step) { navigator.stepRow(step) }
    }

    private func handleSearch(_ event: NSEvent, window: NSWindow?) -> Bool {
        switch event.keyCode {
        case 125: navigator.moveCursor(1)
        case 126: navigator.moveCursor(-1)
        case 36, 76:
            guard !navigator.hits.isEmpty else { return true }
            window?.makeFirstResponder(nil)
            navigator.openHit()
        case 53:
            navigator.leaveSearch()
            window?.makeFirstResponder(nil)
        default: return false
        }
        return true
    }
}

private struct SettingsSidebar: View {
    let plugins: SettingsPlugins
    let mac: ThisMacIdentity
    let workspace: SettingsWorkspace?
    var searchFocused: FocusState<Bool>.Binding

    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Color.clear.frame(height: SettingsMetrics.titlebar)
            search
                .padding(.bottom, theme.spacing.m)
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: 2) {
                        ThisMacSidebarRow(mac: mac, selected: selected(.thisMac), idle: idle) { navigator.show(.thisMac) }
                            .id(SettingsPage.thisMac)
                        if let workspace {
                            WorkspaceSidebarRow(workspace: workspace, selected: selected(.workspace), idle: idle) { navigator.show(.workspace) }
                                .id(SettingsPage.workspace)
                        }
                        Color.clear.frame(height: theme.spacing.xs)
                        ForEach(plugins.topics, id: \.self) { page in
                            row(page, mark: plugins.mark(page))
                        }
                        row(.plugins, mark: plugins.mark(.plugins))
                            .padding(.top, theme.spacing.l)
                    }
                    .padding(.bottom, theme.spacing.l)
                }
                .scrollIndicators(.never)
                .scrollBounceBehavior(.basedOnSize)
                .onChange(of: navigator.page, initial: true) { _, page in proxy.scrollTo(page) }
            }
        }
        .padding(.horizontal, theme.spacing.l)
        .frame(width: SettingsMetrics.sidebar(theme))
        .frame(maxHeight: .infinity, alignment: .top)
        .background(theme.surface1)
        .overlay(alignment: .trailing) {
            Rectangle().fill(theme.border).frame(width: 1)
        }
        .focusable()
        .focused($focused)
        .focusEffectDisabled()
        .onAppear { focused = !navigator.finding }
        .onFocusPending(navigator.router) {
            if navigator.router.take(SettingsNavigator.sidebarSlot) { focused = true }
        }
    }

    private var idle: Bool { navigator.focus != nil || navigator.insidePlugin }

    private func selected(_ page: SettingsPage) -> Bool {
        navigator.page == page && !navigator.searching
    }

    private func row(_ page: SettingsPage, mark: SettingsPlugins.Mark?) -> some View {
        SettingsSidebarRow(page: page, mark: mark, selected: selected(page), idle: idle) { navigator.show(page) }
            .id(page)
    }

    private var search: some View {
        @Bindable var navigator = navigator
        return HStack(spacing: theme.spacing.m) {
            Image(systemName: "magnifyingglass")
                .foregroundStyle(theme.muted)
            TextField("Search settings", text: $navigator.query, prompt: Text("Search").foregroundStyle(theme.muted))
                .textFieldStyle(.plain)
                .focused(searchFocused)
            if !navigator.query.isEmpty {
                Button {
                    navigator.leaveSearch()
                } label: {
                    Image(systemName: "xmark").foregroundStyle(theme.muted).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .focusable(false)
                .help("Clear (⎋)")
            } else if !searchFocused.wrappedValue {
                KeyCapLabel(label: "⌘F")
            }
        }
        .font(theme.ui)
        .padding(theme.spacing.field)
        .frame(height: theme.control + 2)
        .fieldChrome(focused: searchFocused.wrappedValue)
        .testNode("settings.search", role: "field", label: navigator.query)
    }
}

private struct SettingsSidebarRow: View {
    let page: SettingsPage
    let mark: SettingsPlugins.Mark?
    let selected: Bool
    let idle: Bool
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            HStack(spacing: theme.spacing.l) {
                SymbolIcon(name: page.icon, size: theme.uiSize + 2)
                    .foregroundStyle(selected ? theme.foreground : theme.muted)
                    .frame(width: theme.uiSize + 4)
                Text(page.title)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.label)
                    .layoutPriority(1)
                Spacer(minLength: theme.spacing.s)
                if let mark { SettingsMark(mark: mark).fixedSize() }
            }
            .font(theme.ui)
            .padding(.horizontal, theme.spacing.l)
            .frame(height: theme.uiSize * 2 + 6)
            .background(SettingsSelection(selected: selected, hovering: hovering, idle: idle, radius: theme.radius.m))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help(mark?.help ?? page.title)
        .accessibilityAddTraits(selected ? .isSelected : [])
        .testNode("settings.sidebar.\(page.rawValue)", role: "row", label: [page.title, mark?.text, selected ? "selected" : nil].compactMap(\.self).joined(separator: " · "))
    }
}

struct SettingsMark: View {
    let mark: SettingsPlugins.Mark

    @Environment(\.theme) private var theme

    var body: some View {
        switch mark.kind {
        case .failed: BadgeLabel(text: mark.text, tone: theme.dangerInk)
        case .restarting: Text(mark.text).font(theme.uiSmall).foregroundStyle(theme.warningInk).lineLimit(1)
        case .off: Text(mark.text).font(theme.uiSmall).foregroundStyle(theme.muted)
        }
    }
}

struct SettingsSelection: View {
    let selected: Bool
    let hovering: Bool
    var idle = false
    let radius: CGFloat

    @Environment(\.theme) private var theme

    var body: some View {
        RoundedRectangle(cornerRadius: radius)
            .fill(selected ? idle ? theme.selectedIdle : theme.selected : hovering ? theme.hover : .clear)
            .overlay(alignment: .leading) {
                if selected, !idle {
                    RoundedRectangle(cornerRadius: 1)
                        .fill(theme.accent)
                        .frame(width: 2)
                        .padding(.vertical, 6)
                }
            }
    }
}

private struct SettingsResults: View {
    let groups: [SettingsHitGroup]

    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    var body: some View {
        let selected = navigator.hits.indices.contains(navigator.cursor) ? navigator.hits[navigator.cursor].id : nil
        VStack(spacing: 0) {
            SettingsPageHeader(title: "Search results") {
                HStack(spacing: theme.spacing.xl) {
                    hint("↑↓", "select")
                    hint("↩", "open")
                    hint("⎋", "clear")
                }
            }
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        if groups.isEmpty {
                            Text("No setting matches “\(navigator.query.trimmingCharacters(in: .whitespaces))”.")
                                .foregroundStyle(theme.text2)
                                .padding(.horizontal, SettingsMetrics.inset)
                                .testNode("settings.no-results", role: "text", label: "No setting matches")
                        }
                        ForEach(groups) { group in
                            label(group)
                            ForEach(group.hits) { hit in
                                SettingsHitRow(hit: hit, words: SettingsSearch.words(navigator.query), selected: hit.id == selected) { navigator.land(hit.entry) }
                                    .id(hit.id)
                            }
                            if group.more > 0 { more(group.more) }
                        }
                    }
                    .padding(SettingsMetrics.page)
                }
                .clipped()
                .onChange(of: selected) { _, id in if let id { proxy.scrollTo(id) } }
            }
        }
    }

    private func hint(_ key: String, _ text: String) -> some View {
        HStack(spacing: theme.spacing.s) {
            KeyCapLabel(label: key)
            Text(text).font(theme.uiSmall).foregroundStyle(theme.muted)
        }
        .fixedSize()
    }

    private func label(_ group: SettingsHitGroup) -> some View {
        HStack(spacing: theme.spacing.m) {
            SymbolIcon(name: group.page.icon, size: theme.uiSize)
            SettingsHitText.mark(group.title, words: SettingsSearch.words(navigator.query), ink: theme.accentInk).lineLimit(1)
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
        .padding(.horizontal, SettingsMetrics.inset)
        .padding(.top, theme.spacing.xl)
        .padding(.bottom, theme.spacing.s)
        .testNode("settings.results.\(group.id)", role: "text", label: group.title)
    }

    private func more(_ count: Int) -> some View {
        Button { navigator.showShortcuts(matching: navigator.query) } label: {
            Text("\(count) more in Shortcuts")
                .underline(color: theme.borderStrong)
                .font(theme.uiSmall)
                .foregroundStyle(theme.text2)
                .padding(.horizontal, SettingsMetrics.inset)
                .frame(minHeight: theme.control)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
    }
}

private struct SettingsHitRow: View {
    let hit: SettingsHit
    let words: [String]
    let selected: Bool
    let open: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: open) {
            VStack(alignment: .leading, spacing: 2) {
                Group {
                    if hit.entry.page == .shortcuts {
                        TrailingOrBelow(spacing: theme.spacing.l, head: { title }, tail: {
                            HStack(spacing: theme.spacing.l) {
                                value
                                if selected { KeyCapLabel(label: "↩") }
                            }
                        })
                    } else {
                        HStack(spacing: theme.spacing.l) {
                            title.layoutPriority(1)
                            Spacer(minLength: theme.spacing.l)
                            value.lineLimit(1).truncationMode(.label)
                            if selected { KeyCapLabel(label: "↩") }
                        }
                    }
                }
                .frame(minHeight: theme.control)
                if let option = hit.option {
                    marked("Choice: \(option)").font(theme.uiSmall).foregroundStyle(theme.muted)
                } else if !hit.entry.caption.isEmpty {
                    marked(hit.entry.caption)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .font(theme.ui)
            .padding(.horizontal, SettingsMetrics.inset)
            .padding(.vertical, theme.spacing.m)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(SettingsSelection(selected: selected, hovering: hovering, radius: theme.radius.m))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .testNode("settings.hit.\(hit.id)", role: "row", label: selected ? "\(hit.entry.title) · selected" : hit.entry.title)
    }

    private var title: some View {
        marked(hit.entry.title)
            .foregroundStyle(theme.foreground)
            .multilineTextAlignment(.leading)
            .wholeText()
    }

    private var value: some View {
        Text(hit.entry.value)
            .foregroundStyle(theme.text2)
    }

    private func marked(_ text: String) -> Text {
        SettingsHitText.mark(text, words: words, ink: theme.accentInk)
    }
}

private enum SettingsHitText {
    static func mark(_ text: String, words: [String], ink: Color) -> Text {
        var out = AttributedString(text)
        for word in words {
            for range in text.ranges(of: word, options: .caseInsensitive) {
                guard let marked = Range(range, in: out) else { continue }
                out[marked].foregroundColor = ink
                out[marked].inlinePresentationIntent = .stronglyEmphasized
            }
        }
        return Text(out)
    }
}

private extension String {
    func ranges(of word: String, options: CompareOptions) -> [Range<String.Index>] {
        var found: [Range<String.Index>] = []
        var from = startIndex
        while let range = range(of: word, options: options, range: from..<endIndex), !range.isEmpty {
            found.append(range)
            from = range.upperBound
        }
        return found
    }
}

extension SettingsRequest {
    static var initial: SettingsRequest {
        #if DEBUG
        if DevicesPreview.state == "settings" { return SettingsRequest(.phone) }
        let arguments = CommandLine.arguments
        guard let index = arguments.firstIndex(of: "--settings-tab"), arguments.indices.contains(index + 1) else { return SettingsRequest(.agents) }
        return SettingsRequest(argument: arguments[index + 1])
        #else
        SettingsRequest(.agents)
        #endif
    }
}

private struct SettingsFollowKey: Equatable {
    let client: ObjectIdentifier?
    let active: Bool
}

struct SettingsNotice: View {
    let text: String

    @Environment(\.theme) private var theme

    var body: some View {
        Text(text)
            .font(theme.ui)
            .foregroundStyle(theme.text2)
            .textSelection(.enabled)
            .padding(.horizontal, SettingsMetrics.inset)
    }
}
