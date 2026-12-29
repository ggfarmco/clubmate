import AppKit
import SwiftUI

import ClubmateKit

struct CodeSettings: View {
    let plugins: SettingsPlugins

    @Environment(AppModel.self) private var app
    @Environment(EventBanner.self) private var banner: EventBanner?

    var body: some View {
        SettingsPageView(title: SettingsPage.code.title) {
            ForEach(own) { plugin in
                if plugins.isEnabled(plugin), stopped(plugin) {
                    PluginStoppedCard(plugin: plugin, plugins: plugins)
                }
            }
            if let editors = own.first(where: { $0.id == EditorState.plugin }) {
                if !plugins.isEnabled(editors) {
                    SettingsSurface { PluginOffRow(plugin: editors, plugins: plugins) }
                } else if editors.isEnabled, editors.declaresSettings, !stopped(editors) {
                    PluginSlot(page: .code, plugin: editors, plugins: plugins)
                }
            }
            SettingsSurface {
                if let state = app.editors.state { editors(state) }
                ForEach(own) { plugin in
                    if ![EditorState.plugin, EditorState.neovim].contains(plugin.id), !plugins.isEnabled(plugin) { PluginOffRow(plugin: plugin, plugins: plugins) }
                }
                NativeSettingRow(.terminalConfig) {
                    SettingsButton(label: "Reload", kind: .ghost) { GhosttyApp.shared.reloadConfig() }
                    SettingsButton(label: "Open") { NSWorkspace.shared.open(GhosttyApp.configFileForEditing()) }
                }
                NativeSettingRow(.ghosttyImport) {
                    SettingsButton(label: GhosttyApp.shared.imported ? "Import Again" : "Import", safe: false, action: importGhostty)
                }
            }
            ForEach(own.filter { $0.id != EditorState.plugin && $0.declaresSettings && $0.isEnabled }) { PluginSlot(page: .code, plugin: $0, plugins: plugins) }
            SettingsLinks(links: [.setting("textformat", "Terminals font", .terminalsFont), .shortcuts("Neovim shortcuts", matching: "neovim")])
        }
    }

    private var own: [PluginStatus] {
        plugins.sorted.filter { SettingsPage.code.plugins.contains($0.id) }
    }

    private func stopped(_ plugin: PluginStatus) -> Bool {
        plugin.state == "failed" || plugin.state == "backoff"
    }

    @ViewBuilder private func editors(_ state: EditorState) -> some View {
        NativeSettingRow(.neovim) {
            SettingsSwitch(title: "Neovim", isOn: plugins.switching[EditorState.neovim] ?? state.isOn(EditorState.neovim), safe: false, set: setNeovim)
                .disabled(plugins.switching[EditorState.neovim] != nil)
        }
        NativeSettingRow(.neovimImport) {
            SettingsButton(label: "Import ~/.config/nvim…", safe: false, action: importConfig)
        }
    }

    private func setNeovim(_ on: Bool) {
        Task { [plugins, app, banner] in
            if let error = await plugins.setEnabled(EditorState.neovim, on) { banner?.show(error) }
            await app.editors.load()
        }
    }

    private func importGhostty() {
        do {
            try GhosttyApp.shared.importSystemConfig()
        } catch {
            banner?.show("Import failed: \(error.localizedDescription)")
        }
    }

    private func importConfig() {
        guard let workspace = app.windows.activeWorkspace, WorkspaceKey(workspace).isLocal, let client = app.supervisor.client else {
            banner?.show("Open a workspace of this Mac first: the import runs as an agent session there.")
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
