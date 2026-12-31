import AppKit
import SwiftUI

import ClubmateKit

struct CodeSettings: View {
    let plugins: SettingsPlugins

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
                ForEach(own) { plugin in
                    if plugin.id != EditorState.plugin, !plugins.isEnabled(plugin) { PluginOffRow(plugin: plugin, plugins: plugins) }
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
            SettingsLinks(links: [.setting("textformat", "Terminals font", .terminalsFont)])
        }
    }

    private var own: [PluginStatus] {
        plugins.sorted.filter { SettingsPage.code.plugins.contains($0.id) }
    }

    private func stopped(_ plugin: PluginStatus) -> Bool {
        plugin.state == "failed" || plugin.state == "backoff"
    }

    private func importGhostty() {
        do {
            try GhosttyApp.shared.importSystemConfig()
        } catch {
            banner?.show("Import failed: \(error.localizedDescription)")
        }
    }
}
