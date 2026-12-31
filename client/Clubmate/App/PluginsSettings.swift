import SwiftUI

import ClubmateKit

struct PluginsSettings: View {
    let plugins: SettingsPlugins

    @Environment(\.theme) private var theme

    private static let columnGap: CGFloat = 20

    var body: some View {
        let list = plugins.sorted
        let half = (list.count + 1) / 2
        SettingsPageView(title: SettingsPage.plugins.title) {
            if let error = plugins.error { SettingsCaption(error, tone: theme.dangerInk).padding(.horizontal, SettingsMetrics.inset) }
            if plugins.list == nil, plugins.error == nil { ProgressView().controlSize(.small).padding(.horizontal, SettingsMetrics.inset) }
            ForEach(list.filter { plugins.isEnabled($0) && $0.state == "failed" }) { PluginStoppedCard(plugin: $0, plugins: plugins) }
            HStack(alignment: .top, spacing: Self.columnGap) {
                column(list.prefix(half))
                column(list.dropFirst(half))
            }
            .padding(.horizontal, theme.spacing.m)
            SettingsCaption("Turning off a plugin removes its section, commands and agent tools.")
                .padding(.horizontal, SettingsMetrics.inset)
            ForEach(list.filter { $0.isEnabled && $0.declaresSettings && SettingsPage.topic(plugin: $0.id) == nil }) {
                PluginSlot(page: .plugins, plugin: $0, plugins: plugins, group: $0.name)
            }
        }
    }

    private func column(_ list: ArraySlice<PluginStatus>) -> some View {
        VStack(spacing: 0) {
            ForEach(list) { PluginCell(plugin: $0, plugins: plugins) }
        }
        .frame(maxWidth: .infinity, alignment: .top)
    }
}

private struct PluginCell: View {
    let plugin: PluginStatus
    let plugins: SettingsPlugins

    @State private var hovering = false
    @Environment(EventBanner.self) private var banner: EventBanner?
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    private var anchor: String { SettingsPage.pluginAnchor(plugin.id) }
    private var on: Bool { plugins.isEnabled(plugin) }
    private var switching: Bool { plugins.switching[plugin.id] != nil }
    private var actions: SettingsPluginActions { SettingsPluginActions(plugins: plugins, banner: banner) }

    var body: some View {
        HStack(spacing: theme.spacing.l) {
            SymbolIcon(name: plugins.icon(plugin.id), size: theme.uiSize + 2)
                .foregroundStyle(theme.muted)
                .frame(width: theme.uiSize + 4)
            Text(plugin.name)
                .foregroundStyle(on ? theme.foreground : theme.text2)
                .lineLimit(1)
                .truncationMode(.label)
                .layoutPriority(1)
            Spacer(minLength: theme.spacing.s)
            if on, plugin.state == "failed" {
                BadgeLabel(text: "failed", tone: theme.dangerInk)
            } else if on, plugin.state == "backoff" {
                Text("restarting").font(theme.uiSmall).foregroundStyle(theme.warningInk).lineLimit(1)
            } else if on, hovering || navigator.focus?.row == anchor {
                ViewThatFits(in: .horizontal) {
                    restart(titled: true)
                    restart(titled: false)
                }
                .layoutPriority(0.5)
            }
            SettingsSwitch(title: plugin.name, isOn: on, safe: false) { actions.turn(plugin.id, on: $0) }
                .disabled(switching)
        }
        .font(theme.ui)
        .padding(.horizontal, theme.spacing.l)
        .frame(height: theme.uiSize * 3)
        .contentShape(Rectangle())
        .onHover { hovering = $0 }
        .settingsRowAnchor(anchor, title: plugin.name)
        .help("\(plugin.name) · \(plugin.id) \(plugin.manifest.version) · \(plugin.stateLabel)")
    }

    private func restart(titled: Bool) -> some View {
        SettingsButton(label: "Restart", icon: "arrow.clockwise", kind: .ghost, safe: false, titled: titled) { actions.restart(plugin.id) }
            .disabled(plugins.restarting.contains(plugin.id) || switching || plugin.state == "starting")
            .help("Restart")
    }
}
