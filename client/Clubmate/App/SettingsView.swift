import SwiftUI

import ClubmateDocument
import ClubmateKit

struct SettingsView: View {
    @Bindable var settings: AppSettings

    @Environment(AppModel.self) private var app
    @Environment(\.appearsActive) private var appearsActive
    @Environment(\.theme) private var theme
    @State private var page = SettingsPage.initial
    @State private var plugins = SettingsPlugins()
    @State private var titlebar: CGFloat = 32

    var body: some View {
        Color.clear
            .frame(width: SettingsMetrics.window.width, height: SettingsMetrics.window.height - titlebar)
            .overlay {
                HStack(spacing: 0) {
                    SettingsSidebar(page: $page, plugins: plugins, mac: thisMac)
                    detail
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                        .background(theme.background)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .ignoresSafeArea()
            }
        .font(theme.ui)
        .foregroundStyle(theme.foreground)
        .tint(theme.accentInk)
        .toolbar(removing: .title)
        .toolbarBackgroundVisibility(.hidden, for: .windowToolbar)
        .background(WindowObserver { } onAttach: { [surface = NSColor(theme.surface1), dark = theme.isDark] window in
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.styleMask.insert(.fullSizeContentView)
            window.backgroundColor = surface
            let inset = window.frame.height - window.contentLayoutRect.height
            if inset > 0, inset != titlebar { Task { @MainActor in titlebar = inset } }
        } onClose: { })
        .onAppear { if page == .general { page = .initial } }
        .onChange(of: app.settingsRequest, initial: true) { _, request in
            guard let request else { return }
            page = request
            app.settingsRequest = nil
        }
        .task(id: SettingsFollowKey(client: app.supervisor.client.map(ObjectIdentifier.init), active: appearsActive)) {
            await plugins.follow(app.supervisor.client, active: appearsActive)
        }
        .task(id: SettingsFollowKey(client: app.supervisor.client.map(ObjectIdentifier.init), active: appearsActive)) {
            guard appearsActive else { return }
            await app.remoteDevices.load()
        }
    }

    private var thisMac: ThisMacIdentity {
        ThisMacIdentity(model: app.remoteDevices, remote: plugins.list?.first { $0.id == ThisMacIdentity.plugin }, loaded: plugins.list != nil)
    }

    @ViewBuilder private var detail: some View {
        switch page {
        case .general:
            VStack(spacing: 0) {
                SettingsPageHeader(title: "General") {
                    Image(systemName: "gearshape").foregroundStyle(theme.muted)
                }
                GeneralSettings(settings: settings, plugins: plugins)
            }
            .eventBanner()
        case .thisMac:
            ThisMacSettings(mac: thisMac, model: app.remoteDevices) { page = $0 }
                .eventBanner()
        case .shortcuts:
            ShortcutsSettings(plugins: plugins)
        case .plugin(let id):
            if let plugin = plugins.list?.first(where: { $0.id == id }) {
                PluginSettingsPage(plugin: plugin, plugins: plugins, settings: settings, mac: thisMac) { page = $0 }
                    .eventBanner()
                    .id(id)
            } else if let error = plugins.error {
                SettingsNotice(text: error)
            } else if plugins.list == nil {
                ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                SettingsNotice(text: "No plugin “\(id)”")
            }
        }
    }
}

private struct SettingsSidebar: View {
    @Binding var page: SettingsPage
    let plugins: SettingsPlugins
    let mac: ThisMacIdentity

    @Environment(\.theme) private var theme
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Color.clear.frame(height: SettingsMetrics.header)
            ThisMacSidebarRow(mac: mac, selected: page == .thisMac) { page = .thisMac }
                .padding(.bottom, 6)
            ScrollView {
                VStack(alignment: .leading, spacing: 2) {
                    SettingsSidebarRow(title: "General", icon: "gearshape", selected: page == .general) { page = .general }
                    SettingsSidebarRow(title: "Shortcuts", icon: "command", selected: page == .shortcuts) { page = .shortcuts }
                    Text("Plugins")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .padding(.horizontal, 8)
                        .frame(height: 22, alignment: .bottomLeading)
                        .padding(.top, 4)
                    ForEach(plugins.sorted) { plugin in
                        PluginSidebarRow(plugin: plugin, icon: plugins.icon(plugin.id), selected: page == .plugin(plugin.id)) { page = .plugin(plugin.id) }
                    }
                }
            }
            .scrollIndicators(.never)
        }
        .padding(.horizontal, 8)
        .padding(.bottom, 8)
        .frame(width: SettingsMetrics.sidebar)
        .frame(maxHeight: .infinity, alignment: .top)
        .background(theme.surface1)
        .overlay(alignment: .trailing) {
            Rectangle().fill(theme.border).frame(width: 1)
        }
        .focusable()
        .focused($focused)
        .focusEffectDisabled()
        .onKeyPress(.upArrow) { step(-1) }
        .onKeyPress(.downArrow) { step(1) }
        .onAppear { focused = true }
    }

    private var order: [SettingsPage] {
        [.thisMac, .general, .shortcuts] + plugins.sorted.map { .plugin($0.id) }
    }

    private func step(_ delta: Int) -> KeyPress.Result {
        guard let index = order.firstIndex(of: page) else { return .ignored }
        let next = index + delta
        guard order.indices.contains(next) else { return .handled }
        page = order[next]
        return .handled
    }
}

struct SettingsSidebarRow<Trailing: View>: View {
    let title: String
    let icon: String
    var muted = false
    let selected: Bool
    let action: () -> Void
    @ViewBuilder let trailing: Trailing

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            HStack(spacing: 8) {
                SymbolIcon(name: icon, size: 14)
                    .foregroundStyle(selected ? theme.foreground : theme.muted)
                    .frame(width: 16)
                Text(title)
                    .foregroundStyle(muted && !selected ? theme.text2 : theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.label)
                    .layoutPriority(1)
                Spacer(minLength: 4)
                trailing
            }
            .font(theme.ui)
            .padding(.horizontal, 8)
            .frame(height: max(24, theme.rowHeight))
            .background(SettingsSelection(selected: selected, hovering: hovering, radius: 5))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help(title)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

extension SettingsSidebarRow where Trailing == EmptyView {
    init(title: String, icon: String, selected: Bool, action: @escaping () -> Void) {
        self.init(title: title, icon: icon, selected: selected, action: action) { EmptyView() }
    }
}

struct SettingsSelection: View {
    let selected: Bool
    let hovering: Bool
    let radius: CGFloat

    @Environment(\.theme) private var theme

    var body: some View {
        RoundedRectangle(cornerRadius: radius)
            .fill(selected ? theme.selected : hovering ? theme.hover : .clear)
            .overlay(alignment: .leading) {
                if selected {
                    RoundedRectangle(cornerRadius: 1)
                        .fill(theme.accent)
                        .frame(width: 2)
                        .padding(.vertical, 5)
                }
            }
    }
}

extension SettingsPage {
    static var initial: SettingsPage {
        #if DEBUG
        if DevicesPreview.state == "settings" { return .plugin("remote") }
        let arguments = CommandLine.arguments
        guard let index = arguments.firstIndex(of: "--settings-tab"), arguments.indices.contains(index + 1) else { return .general }
        return SettingsPage(argument: arguments[index + 1])
        #else
        .general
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
            .padding()
            .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

private struct GeneralSettings: View {
    @Bindable var settings: AppSettings
    let plugins: SettingsPlugins

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    var body: some View {
        SettingsPageBody {
            SettingsGroup(title: "Appearance") {
                SettingsRow(title: "Interface font", detail: interfaceFontDetail) {
                    FontFamilyPicker(selection: interfaceFamily, inherited: nil, probe: "font.interface")
                }
                SettingsRow(title: "Fallback", detail: fallbackDetail) {
                    FontFamilyPicker(selection: fallbackFamily, inherited: nil, builtIn: FontFamilyPicker.builtInFallback, specials: [], probe: "font.fallback")
                        .disabled(!FontFamilyPicker.needsFallback(settings.interfaceFontFamily))
                    if FontFamilyPicker.isMissing(settings.interfaceFallbackFamily) {
                        Button("Use built in") { settings.interfaceFallbackFamily = "" }
                            .buttonStyle(SettingsButtonStyle(kind: .ghost))
                    }
                }
                SettingsRow(title: "Preview") {
                    Text(FontFamilyPicker.preview)
                        .font(theme.ui)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .help(FontFamilyPicker.preview)
                }
                SettingsStepper(title: "Font size", detail: "⌘+ in a pane sets that plugin's own size.", value: $settings.interfaceFontSize, range: AppSettings.interfaceFontRange)
                SettingsRow(title: "Sidebar side") {
                    SettingsSegmented(title: "Sidebar side", selection: $settings.sidebarSide, options: SidebarSide.allCases.map { ($0, $0.rawValue.capitalized) })
                }
                SettingsRow(title: "Plugin fonts", detail: overridesDetail) {
                    Text(overrides)
                        .foregroundStyle(theme.text2)
                        .lineLimit(1)
                    if settings.paneFontOverrideCount > 0 {
                        Button("Reset all") { settings.resetPaneFonts() }
                            .buttonStyle(SettingsButtonStyle())
                    }
                }
            }
            SettingsGroup(title: "Typing") {
                SpellingSettings(settings: settings)
            }
            if app.notifications.systemOff {
                SettingsGroup(title: "Notifications") {
                    SettingsRow(title: "Notifications", detail: "Clubmate can't show banners until you allow them.") {
                        Text("Off in System Settings")
                            .foregroundStyle(theme.text2)
                        Button("Open System Settings…") { app.notifications.openSystemSettings() }
                            .buttonStyle(SettingsButtonStyle())
                    }
                }
            }
            if let state = app.editors.state {
                EditorsSettings(state: state, plugins: plugins)
            }
        }
    }

    private var interfaceFontDetail: String {
        let base = "Sidebars, lists, forms and chats. Code, commands and diffs use the Terminals font"
        return FontFamilyPicker.terminalFamily == nil ? base + " (unset: \(BundledFonts.mono), built in)." : base + "."
    }

    private var fallbackDetail: String {
        FontFamilyPicker.fallbackDetail(settings.interfaceFallbackFamily, family: settings.interfaceFontFamily)
    }

    private var fallbackFamily: Binding<String?> {
        Binding { settings.interfaceFallbackFamily.isEmpty ? nil : settings.interfaceFallbackFamily } set: { settings.interfaceFallbackFamily = $0 ?? "" }
    }

    private var interfaceFamily: Binding<String?> {
        Binding { settings.interfaceFontFamily } set: { settings.interfaceFontFamily = $0 ?? FontFamily.terminal }
    }

    private var overrides: String {
        switch settings.paneFontOverrideCount {
        case 0: "All plugins use the interface font"
        case 1: "1 plugin has its own font or size"
        case let count: "\(count) plugins have their own font or size"
        }
    }

    private var overridesDetail: String {
        settings.paneFontOverrideCount == 0 ? "A plugin's page can set its own; Reset all shows up here when one does." : "Reset all makes every plugin follow the interface font again."
    }
}

private struct EditorsSettings: View {
    let state: EditorState
    let plugins: SettingsPlugins

    @Environment(AppModel.self) private var app
    @Environment(EventBanner.self) private var banner: EventBanner?

    var body: some View {
        SettingsGroup(title: "Editors") {
            SettingsToggle(title: "Neovim", detail: "Built in. Opens files, and reviews diffs with line comments.", isOn: enabled(EditorState.neovim))
            if state.importRow {
                SettingsRow(title: "Neovim config", detail: "Brings your keys and plugins in. An agent does it in a session you can watch.") {
                    Button("Import ~/.config/nvim…", action: importConfig)
                        .buttonStyle(SettingsButtonStyle())
                }
            }
            SettingsToggle(title: "VS Code", detail: "Uses VS Code on this Mac and Microsoft's VS Code Server (about 600 MB, once).", isOn: enabled(EditorState.vscode))
            if let editors = plugins.editors, editors.enabled.count > 1 {
                SettingsRow(title: "Default editor", detail: "Files you open from a chat, a link or the palette open here.") {
                    SettingsPicker(title: "Default editor", selection: defaultEditor(editors), options: editors.enabled.map { ($0.plugin, $0.name) })
                }
            }
            if !state.caption.isEmpty {
                SettingsCaption(state.caption)
                    .padding(.leading, SettingsMetrics.labelColumn + SettingsMetrics.labelGap)
            }
        }
    }

    private func enabled(_ plugin: String) -> Binding<Bool> {
        Binding { [plugins, state] in plugins.switching[plugin] ?? state.isOn(plugin) } set: { [plugins, app, banner] on in
            Task {
                if let error = await plugins.setEnabled(plugin, on) { banner?.show(error) }
                await app.editors.load()
            }
        }
    }

    private func defaultEditor(_ editors: CapabilityProviders) -> Binding<String> {
        Binding { editors.default } set: { [plugins, banner] plugin in
            Task {
                if let error = await plugins.setDefaultEditor(plugin) { banner?.show(error) }
            }
        }
    }

    private func importConfig() {
        guard let workspace = app.windows.activeWorkspace, let client = app.supervisor.client else {
            banner?.show("Open a workspace first: the import runs as an agent session there.")
            return
        }
        Task { [banner] in
            do {
                _ = try await client.commandRun(id: EditorState.importCommand, workspaceID: workspace)
            } catch {
                banner?.show(error.localizedDescription)
            }
        }
    }
}

func settingsPoints(_ size: Double) -> String {
    "\(size.formatted()) pt"
}

private struct SpellingSettings: View {
    @Bindable var settings: AppSettings

    @State private var text = ""

    var body: some View {
        SettingsRow(title: "Autocorrect keeps", detail: "Words autocorrect never replaces in Clubmate text fields, \(SpellingWords.builtIn.count) dev words built in. Ignore Spelling in a field's menu adds a word here.") {
            SettingsTextField(title: "Autocorrect keeps", text: $text, prompt: "Your words, comma separated", width: 280, commit: commit)
                .autocorrectionDisabled()
                .accessibilityIdentifier("settings.spellingWords")
                .onChange(of: settings.spellingWords, initial: true) { text = settings.spellingWords.joined(separator: ", ") }
        }
    }

    private func commit() {
        let words = SpellingWords.parse(text)
        if words != settings.spellingWords { settings.spellingWords = words }
        text = words.joined(separator: ", ")
    }
}
