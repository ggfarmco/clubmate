import AppKit
import Observation
import SwiftUI

import ClubmateDocument
import ClubmateKit

@MainActor
@Observable
final class SettingsPlugins {
    private(set) var list: [PluginStatus]?
    private(set) var error: String?
    private(set) var restarting: Set<String> = []
    private(set) var switching: [String: Bool] = [:]
    private(set) var editors: CapabilityProviders?
    private(set) var store: WorkspaceUIStore?

    @ObservationIgnored private var client: CoreClient?

    var sorted: [PluginStatus] {
        (list ?? []).sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }

    var topics: [SettingsPage] { SettingsPage.shown(installed: (list ?? []).map(\.id)) }

    func icon(_ plugin: String) -> String {
        let manifest = list?.first { $0.id == plugin }?.manifest
        let section = manifest?.contributes.sections.first?.icon
        if let name = manifest?.icon, GourdGlyph.isName(name) {
            return name
        }
        return SymbolName.resolve(manifest?.icon ?? section, fallback: SymbolName.resolve(section, fallback: "puzzlepiece.extension"))
    }

    func follow(_ client: CoreClient?, active: Bool) async {
        guard let client else {
            error = "Not connected to the core"
            return
        }
        if self.client !== client {
            await store?.stop()
            self.client = client
            store = nil
        }
        guard active || list == nil else { return }
        let events = active ? try? await client.busEvents(pattern: Topic.pluginChanged) : nil
        await load(client)
        await attach(client)
        guard let events else { return }
        for await _ in events {
            await load(client)
        }
    }

    static let editorCapability = "editor.open"

    func isEnabled(_ plugin: PluginStatus) -> Bool {
        switching[plugin.id] ?? plugin.isEnabled
    }

    struct Mark: Equatable {
        enum Kind {
            case failed
            case restarting
            case off
        }

        let kind: Kind
        let text: String
        let help: String
    }

    func mark(_ page: SettingsPage) -> Mark? {
        let own = sorted.filter { page == .plugins ? SettingsPage.topic(plugin: $0.id) == nil : page.plugins.contains($0.id) }
        let failed = own.filter { isEnabled($0) && $0.state == "failed" }
        let restarting = own.filter { isEnabled($0) && $0.state == "backoff" }
        if !failed.isEmpty {
            return Mark(kind: .failed, text: page == .plugins ? "\(failed.count) failed" : "failed", help: "\(Self.names(failed)) stopped")
        }
        if !restarting.isEmpty {
            return Mark(kind: .restarting, text: page == .plugins ? "\(restarting.count) restarting" : "restarting", help: "\(Self.names(restarting)) crashed, restarting")
        }
        guard page != .plugins, page.plugins.count == 1, let plugin = own.first, !isEnabled(plugin) else { return nil }
        return Mark(kind: .off, text: "off", help: "\(plugin.name) is off")
    }

    private static func names(_ plugins: [PluginStatus]) -> String {
        plugins.map(\.name).formatted(.list(type: .and))
    }

    func setEnabled(_ id: String, _ enabled: Bool) async -> String? {
        guard let client else { return "Not connected to the core" }
        switching[id] = enabled
        defer { switching[id] = nil }
        do {
            try await client.pluginSetEnabled(id: id, enabled: enabled)
            await load(client)
            return nil
        } catch {
            return error.localizedDescription
        }
    }

    func setDefaultEditor(_ plugin: String) async -> String? {
        guard let client else { return "Not connected to the core" }
        let previous = editors
        editors?.default = plugin
        do {
            try await client.capabilitySetDefault(name: Self.editorCapability, plugin: plugin)
            await load(client)
            return nil
        } catch {
            editors = previous
            return error.localizedDescription
        }
    }

    func restart(_ id: String) async -> String? {
        guard let client else { return "Not connected to the core" }
        restarting.insert(id)
        defer { restarting.remove(id) }
        do {
            try await client.pluginRestart(id: id)
            await load(client)
            return nil
        } catch {
            return error.localizedDescription
        }
    }

    private func load(_ client: CoreClient) async {
        do {
            let plugins = try await client.pluginList()
            if plugins != list { list = plugins }
            let editors = try? await client.capabilityProviders(name: Self.editorCapability)
            if editors != self.editors { self.editors = editors }
            if error != nil { error = nil }
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func attach(_ client: CoreClient) async {
        guard store == nil else { return }
        let store = WorkspaceUIStore(client: client, workspaceID: "")
        self.store = store
        do {
            try await store.start()
        } catch {
            if self.store === store { self.error = error.localizedDescription }
        }
    }
}

struct SettingsPluginActions {
    let plugins: SettingsPlugins
    let banner: EventBanner?

    @MainActor
    func turn(_ id: String, on: Bool) {
        Task { if let error = await plugins.setEnabled(id, on) { banner?.show(error) } }
    }

    @MainActor
    func restart(_ id: String) {
        Task { if let error = await plugins.restart(id) { banner?.show(error) } }
    }
}

struct TopicPage<Extra: View>: View {
    let page: SettingsPage
    let plugins: SettingsPlugins
    @ViewBuilder let extra: Extra

    var body: some View {
        SettingsPageView(title: page.title) {
            ForEach(page.plugins, id: \.self) { TopicPlugin(page: page, id: $0, plugins: plugins) }
            extra
            if page == .agents {
                SettingsLinks(links: [.setting("textformat", "Agent fonts", .anotherPlugin), .shortcuts("Agent shortcuts", matching: "agents")])
            }
        }
    }
}

private struct TopicPlugin: View {
    let page: SettingsPage
    let id: String
    let plugins: SettingsPlugins

    var body: some View {
        if let plugin = plugins.list?.first(where: { $0.id == id }) {
            if !plugins.isEnabled(plugin) {
                SettingsSurface { PluginOffRow(plugin: plugin, plugins: plugins) }
            } else if plugin.state == "failed" || plugin.state == "backoff" {
                PluginStoppedCard(plugin: plugin, plugins: plugins)
                SettingsCaption("These settings come back once \(plugin.name) is running.")
                    .padding(.horizontal, SettingsMetrics.inset)
            } else {
                PluginSlot(page: page, plugin: plugin, plugins: plugins)
            }
        } else if let error = plugins.error {
            SettingsNotice(text: error)
        } else if plugins.list == nil {
            ProgressView().controlSize(.small).padding(.horizontal, SettingsMetrics.inset)
        } else {
            SettingsNotice(text: "The plugin behind \(page.title) (\(id)) is not installed.")
        }
    }
}

struct PluginSlot: View {
    let page: SettingsPage
    let plugin: PluginStatus
    let plugins: SettingsPlugins
    var group: String?

    var body: some View {
        let slot = SettingsPage.slot(plugin: plugin.id)
        if let store = plugins.store, let view = store.slot(slot), page.drawnByPlugin {
            PluginDrawnPage(tree: view.tree, slot: slot, rev: view.rev) { [store] event in await store.send(event) }
        } else if let store = plugins.store, let view = store.slot(slot) {
            SDUISettingsRows(page: page, tree: view.tree, slot: slot, rev: view.rev, send: { [store] event in await store.send(event) }, group: group)
        } else if plugin.declaresSettings, group == nil {
            ProgressView().controlSize(.small).padding(.horizontal, SettingsMetrics.inset)
        }
    }
}

private struct PluginDrawnPage: View {
    let tree: SDUINode
    let slot: String
    let rev: Int64
    let send: UIEventSink

    @State private var drafts = ComposerDrafts()
    @FocusState private var inside: Bool
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    var body: some View {
        SDUIView(node: tree, slot: slot, workspaceID: "", rev: rev, drafts: drafts, send: send)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, SettingsMetrics.inset - theme.withGutter().gutter)
            .environment(\.theme, theme.withGutter())
            .environment(\.focusRouter, navigator.router)
            .environment(\.sduiFocusSlot, slot)
            .focused($inside)
            .onChange(of: inside) { _, now in navigator.insidePlugin = now }
            .onDisappear { navigator.insidePlugin = false }
    }
}

struct PluginOffRow: View {
    let plugin: PluginStatus
    let plugins: SettingsPlugins

    @Environment(EventBanner.self) private var banner: EventBanner?

    var body: some View {
        SettingsLabelRow(anchor: "off/\(plugin.id)", title: "\(plugin.name) is off", caption: "It doesn’t run. Its commands and agent tools are gone until you turn it on.") {
            SettingsButton(label: "Turn On", safe: false) { SettingsPluginActions(plugins: plugins, banner: banner).turn(plugin.id, on: true) }
                .disabled(plugins.switching[plugin.id] != nil)
        }
    }
}

struct PluginStoppedCard: View {
    let plugin: PluginStatus
    let plugins: SettingsPlugins

    @Environment(EventBanner.self) private var banner: EventBanner?
    @Environment(\.theme) private var theme

    private var restarting: Bool { plugin.state == "backoff" }
    private var ink: Color { restarting ? theme.warningInk : theme.dangerInk }

    var body: some View {
        HStack(alignment: .center, spacing: SettingsMetrics.inset) {
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                Text(restarting ? "\(plugin.name) crashed, restarting" : "\(plugin.name) stopped")
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                if !plugin.lastError.isEmpty {
                    Text(plugin.lastError)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.text2)
                        .lineLimit(3)
                        .help(plugin.lastError)
                        .textSelection(.enabled)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            SettingsButton(label: "Restart", icon: "arrow.clockwise", safe: false) { SettingsPluginActions(plugins: plugins, banner: banner).restart(plugin.id) }
                .disabled(plugins.restarting.contains(plugin.id))
        }
        .padding(.horizontal, SettingsMetrics.inset)
        .padding(.vertical, theme.spacing.xl)
        .background(theme.toneBg(ink), in: RoundedRectangle(cornerRadius: theme.radius.l))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.l).strokeBorder(theme.toneBorder(ink), lineWidth: 1))
        .settingsRowAnchor("stopped/\(plugin.id)", title: "\(plugin.name) stopped")
    }
}

struct ClaudeCodeSettings: View {
    @Environment(AppModel.self) private var app
    @State private var hooksCopied = false
    @Environment(\.theme) private var theme

    static let tool = CommandLineTool.name(flavor: ClaudeConnector.bundleFlavor())

    var body: some View {
        if app.claude.phase != .missing {
            SettingsFold(page: .agents, title: "Claude Code", summary: summary) {
                NativeSettingRow(.claudeConnection) {
                    switch app.claude.phase {
                    case .checking, .missing:
                        ProgressView().controlSize(.small)
                    case .disconnected:
                        connect("Connect Claude Code", .secondary)
                    case .other:
                        connect("Reconnect", .secondary)
                    case .connected:
                        connect("Reconnect", .ghost)
                    }
                }
                NativeSettingRow(.claudeHooks) {
                    SettingsButton(label: hooksCopied ? "Copied" : "Copy Hooks", action: copyHooks)
                }
                if !app.claude.output.isEmpty {
                    SettingsCaption(app.claude.output)
                        .textSelection(.enabled)
                        .padding(.horizontal, SettingsMetrics.inset)
                }
            }
        }
    }

    private var summary: String {
        switch app.claude.phase {
        case .checking, .missing: "Checking…"
        case .disconnected: "Not connected"
        case .other: "Runs another command"
        case .connected: "Connected"
        }
    }

    private func connect(_ label: String, _ kind: SettingsButtonStyle.Kind) -> some View {
        SettingsButton(label: label, kind: kind, safe: false, last: kind == .ghost) { Task { await app.claude.connect() } }
            .disabled(app.claude.busy)
    }

    private func copyHooks() {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(ClaudeHooks.snippet(command: Self.tool), forType: .string)
        hooksCopied = true
        Task {
            try? await Task.sleep(for: .seconds(2))
            hooksCopied = false
        }
    }
}
