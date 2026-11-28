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

    var body: some View {
        HStack(spacing: 0) {
            List(selection: $page) {
                Label("General", systemImage: "gearshape")
                    .tag(SettingsPage.general)
                Label("Shortcuts", systemImage: "command")
                    .tag(SettingsPage.shortcuts)
                Section("Plugins") {
                    ForEach(plugins.sorted) { plugin in
                        PluginSidebarRow(plugin: plugin, icon: plugins.icon(plugin.id))
                            .tag(SettingsPage.plugin(plugin.id))
                    }
                }
            }
            .listStyle(.sidebar)
            .scrollContentBackground(.hidden)
            .background(theme.surface1)
            .frame(width: 190)
            Rectangle().fill(theme.border).frame(width: 1)
            detail
                .scrollContentBackground(.hidden)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(theme.background)
        }
        .frame(width: 720, height: 560)
        .tint(theme.accentInk)
        .background(WindowObserver { } onAttach: { [surface = NSColor(theme.surface1), dark = theme.isDark] window in
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.titlebarAppearsTransparent = true
            window.backgroundColor = surface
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
    }

    @ViewBuilder private var detail: some View {
        switch page {
        case .general:
            GeneralSettings(settings: settings, plugins: plugins)
                .eventBanner()
        case .shortcuts:
            ShortcutsSettings(plugins: plugins)
        case .plugin(let id):
            if let plugin = plugins.list?.first(where: { $0.id == id }) {
                PluginSettingsPage(plugin: plugin, plugins: plugins, settings: settings) { page = $0 }
                    .eventBanner()
                    .id(id)
            } else if let error = plugins.error {
                SettingsNotice(text: error)
            } else if plugins.list == nil {
                ProgressView().controlSize(.small)
            } else {
                SettingsNotice(text: "No plugin “\(id)”")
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

    var body: some View {
        Text(text)
            .foregroundStyle(.secondary)
            .textSelection(.enabled)
            .padding()
            .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

private struct GeneralSettings: View {
    @Bindable var settings: AppSettings
    let plugins: SettingsPlugins

    @Environment(AppModel.self) private var app

    var body: some View {
        Form {
            Section("Appearance") {
                SettingsRow(title: "Interface font", detail: interfaceFontDetail) {
                    FontFamilyPicker(selection: interfaceFamily, inherited: nil, probe: "font.interface")
                }
                SettingsStepper(title: "Interface font size", detail: "⌘+ in a pane sets that plugin's own size.", value: $settings.interfaceFontSize, range: AppSettings.interfaceFontRange)
                SettingsRow(title: "Sidebar side") {
                    Picker("Sidebar side", selection: $settings.sidebarSide) {
                        ForEach(SidebarSide.allCases, id: \.self) { side in
                            Text(side.rawValue.capitalized).tag(side)
                        }
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .fixedSize()
                }
                SettingsRow(title: "Plugin fonts", detail: overrides) {
                    Button("Reset All") { settings.resetPaneFonts() }
                        .disabled(settings.paneFontOverrideCount == 0)
                }
            }
            if app.notifications.systemOff {
                Section {
                    SettingsRow(title: "Notifications", detail: "Off") {
                        Button("Open System Settings…") { app.notifications.openSystemSettings() }
                    }
                }
            }
            if let state = app.editors.state {
                EditorsSettings(state: state, plugins: plugins)
            }
        }
        .formStyle(.grouped)
    }

    private var interfaceFontDetail: String {
        let base = "Sidebars, lists, forms and chats. Code, commands and diffs use the Terminals font"
        return FontFamilyPicker.terminalFamily == nil ? base + " (unset: \(BundledFonts.mono), built in)." : base + "."
    }

    private var interfaceFamily: Binding<String?> {
        Binding { settings.interfaceFontFamily } set: { settings.interfaceFontFamily = $0 ?? FontFamily.terminal }
    }

    private var overrides: String {
        switch settings.paneFontOverrideCount {
        case 0: "Every plugin uses the interface font. A plugin's page can set its own."
        case 1: "1 plugin has its own font or size."
        case let count: "\(count) plugins have their own font or size."
        }
    }
}

private struct EditorsSettings: View {
    let state: EditorState
    let plugins: SettingsPlugins

    @Environment(AppModel.self) private var app
    @Environment(EventBanner.self) private var banner: EventBanner?

    var body: some View {
        Section {
            SettingsToggle(title: "Neovim", detail: "Built in. Opens files, and reviews diffs with line comments.", isOn: enabled(EditorState.neovim))
            if state.importRow {
                SettingsRow(title: "Neovim config", detail: "Bring your ~/.config/nvim keys and plugins in. An agent does it in a session you can watch.") {
                    Button("Import…", action: importConfig)
                }
            }
            SettingsToggle(title: "VS Code", detail: "Uses VS Code on this Mac and Microsoft's VS Code Server (about 600 MB, once).", isOn: enabled(EditorState.vscode))
            if let editors = plugins.editors, editors.enabled.count > 1 {
                SettingsRow(title: "Default editor", detail: "Files you open from a chat, a link or the palette open here.") {
                    Picker("Default editor", selection: defaultEditor(editors)) {
                        ForEach(editors.enabled) { editor in
                            Text(editor.name).tag(editor.plugin)
                        }
                    }
                    .labelsHidden()
                    .fixedSize()
                }
            }
        } header: {
            Text("Editors")
        } footer: {
            SettingsDetail(state.caption)
                .frame(maxWidth: .infinity, alignment: .leading)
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
