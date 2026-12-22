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

struct PluginSidebarRow: View {
    let plugin: PluginStatus
    let icon: String
    let selected: Bool
    let action: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        SettingsSidebarRow(title: plugin.name, icon: icon, muted: !plugin.isEnabled, selected: selected, action: action) {
            if !plugin.isEnabled {
                Text("off")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            } else if plugin.state == "failed" {
                BadgeLabel(text: "failed", tone: theme.dangerInk)
            }
        }
    }
}

struct PluginSettingsPage: View {
    let plugin: PluginStatus
    let plugins: SettingsPlugins
    @Bindable var settings: AppSettings
    let mac: ThisMacIdentity
    let select: (SettingsPage) -> Void

    @Environment(AppModel.self) private var app
    @Environment(EventBanner.self) private var banner: EventBanner?
    @Environment(\.theme) private var theme

    var body: some View {
        VStack(spacing: 0) {
            PluginSettingsHeader(plugin: plugin, icon: plugins.icon(plugin.id), restarting: plugins.restarting.contains(plugin.id), switching: plugins.switching[plugin.id] != nil, enabled: enabled) {
                Task {
                    if let error = await plugins.restart(plugin.id) { banner?.show(error) }
                }
            }
            if !plugin.isEnabled {
                SettingsPageBody {
                    SettingsCaption("\(plugin.name) is off. It doesn't run, and its section, commands and agent tools are gone until you turn it on with the switch above.", tone: theme.text2)
                }
            } else if plugin.id == ThisMacIdentity.plugin {
                VStack(spacing: 0) {
                    failure
                    DevicesSettings(model: app.remoteDevices, client: app.supervisor.client, active: true, mac: mac, select: select)
                }
            } else {
                SettingsPageBody {
                    failure
                    if PluginNativeRows.has(plugin.id) || plugin.declaresSettings || !PaneFontRows.has(plugin) {
                        SettingsGroup(title: sectionTitle) {
                            PluginNativeRows(plugin: plugin.id, settings: settings, select: select)
                            pluginView
                        }
                    }
                    if PaneFontRows.has(plugin) {
                        SettingsGroup(title: "Font") {
                            PaneFontRows(title: "Font", key: plugin.id, settings: settings)
                            if plugin.id == "agents" {
                                PaneFontRows(title: "Chat font", key: PaneFont.chat, settings: settings)
                            }
                        }
                    }
                    if plugin.id == "agents" {
                        ClaudeCodeSettings()
                    }
                    shortcuts
                }
                .task(id: plugin.id) { if plugin.id == "agents" { await app.claude.refresh() } }
            }
        }
    }

    @ViewBuilder private var failure: some View {
        if plugin.isEnabled, !plugin.healthy, !plugin.lastError.isEmpty {
            SettingsCaption(plugin.lastError, tone: theme.dangerInk)
                .lineLimit(3)
                .textSelection(.enabled)
                .padding(plugin.id == ThisMacIdentity.plugin ? EdgeInsets(top: SettingsMetrics.page.top, leading: SettingsMetrics.page.leading, bottom: 0, trailing: SettingsMetrics.page.trailing) : EdgeInsets())
        }
    }

    private var enabled: Binding<Bool> {
        Binding { plugins.isEnabled(plugin) } set: { [plugins, banner, id = plugin.id] on in
            Task {
                if let error = await plugins.setEnabled(id, on) { banner?.show(error) }
            }
        }
    }

    private var sectionTitle: String? {
        switch plugin.id {
        case "terminals", "editor-nvim": "Font"
        default: nil
        }
    }

    private var slot: String { SettingsPage.slot(plugin: plugin.id) }

    @ViewBuilder private var shortcuts: some View {
        if !plugin.shortcuts.shortcuts.isEmpty {
            SettingsGroup(title: "Shortcuts") {
                ShortcutRows(group: plugin.shortcuts)
            }
        }
    }

    @ViewBuilder private var pluginView: some View {
        if let store = plugins.store, let view = store.slot(slot) {
            SDUISettingsRows(tree: view.tree, slot: slot, rev: view.rev) { [store] event in
                await store.send(event)
            }
            .environment(\.theme, theme.withoutGutter())
            .tint(theme.foreground)
        } else if plugin.declaresSettings, plugin.healthy || plugin.state == "starting" {
            ProgressView().controlSize(.small)
        } else if plugin.declaresSettings {
            SettingsCaption("Shows once \(plugin.name) is running.", tone: theme.text2)
        } else if !PluginNativeRows.has(plugin.id), !PaneFontRows.has(plugin) {
            SettingsCaption("No settings.", tone: theme.text2)
        }
    }
}

private struct PluginSettingsHeader: View {
    let plugin: PluginStatus
    let icon: String
    let restarting: Bool
    let switching: Bool
    @Binding var enabled: Bool
    let restart: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        SettingsPageHeader(title: plugin.name, caption: "\(plugin.id) \(plugin.manifest.version)") {
            SymbolIcon(name: icon, size: 16)
                .foregroundStyle(plugin.isEnabled ? theme.foreground : theme.muted)
        } trailing: {
            if plugin.isEnabled, let badge {
                BadgeLabel(text: badge.text, tone: badge.tone)
                    .help(plugin.stateLabel)
            }
            Spacer(minLength: theme.spacing.l)
            if plugin.isEnabled {
                Button(action: restart) {
                    Label("Restart", systemImage: "arrow.clockwise")
                }
                .buttonStyle(SettingsButtonStyle(kind: plugin.state == "failed" ? .secondary : .ghost))
                .disabled(restarting || switching || plugin.state == "starting")
                .help("Stop \(plugin.name) and start it again")
                .testNode("settings.plugin.restart", role: "button", label: "Restart")
            }
            SettingsSwitch(title: enabled ? "Turn \(plugin.name) off" : "Turn \(plugin.name) on", isOn: $enabled)
                .disabled(switching)
                .testNode("settings.plugin.enabled", role: "switch", label: enabled ? "on" : "off")
        }
    }

    private var badge: (text: String, tone: Color?)? {
        switch plugin.state {
        case "running": nil
        case "failed": ("failed", theme.dangerInk)
        case "backoff": (plugin.stateLabel, theme.warningInk)
        default: (plugin.stateLabel, nil)
        }
    }
}

private struct PluginNativeRows: View {
    let plugin: String
    @Bindable var settings: AppSettings
    let select: (SettingsPage) -> Void

    @Environment(AppModel.self) private var app
    @Environment(EventBanner.self) private var banner: EventBanner?

    static func has(_ plugin: String) -> Bool {
        ["terminals", "editor-nvim"].contains(plugin)
    }

    var body: some View {
        switch plugin {
        case "terminals":
            SettingsRow(title: "Family", detail: "Every terminal and nvim, and code, commands and diffs in the interface.") {
                SettingsPicker(title: "Font", selection: fontFamily, options: [("", "\(BundledFonts.mono) (built-in)")] + FontFamilies.monospaced.filter { $0 != BundledFonts.mono }.map { ($0, $0) })
            }
            SettingsStepper(title: "Font size", detail: "Every terminal and nvim. ⌘+ in a terminal changes this too.", value: terminalFontSize, range: AppSettings.terminalFontRange)
            SettingsRow(title: "Config file", detail: "Clubmate's own Ghostty config; ~/.config/ghostty is not read. Font and size above are written here.") {
                Button("Open") { NSWorkspace.shared.open(GhosttyApp.configFileForEditing()) }
                    .buttonStyle(SettingsButtonStyle())
                Button("Reload") { GhosttyApp.shared.reloadConfig() }
                    .buttonStyle(SettingsButtonStyle())
            }
            if let source = GhosttyConfigReader.systemConfig {
                SettingsRow(title: "Import from Ghostty", detail: "Copies \(source.path(percentEncoded: false).replacingOccurrences(of: NSHomeDirectory(), with: "~")) into Clubmate's config, except its theme and colours.") {
                    Button(GhosttyApp.shared.imported ? "Import Again" : "Import") {
                        do {
                            try GhosttyApp.shared.importSystemConfig()
                        } catch {
                            banner?.show("Import failed: \(error.localizedDescription)")
                        }
                    }
                    .buttonStyle(SettingsButtonStyle())
                }
            }
        case "editor-nvim":
            SettingsRow(title: "Font", detail: "nvim runs in a terminal and uses the Terminals font; the chat beside it uses Agents → Chat font.") {
                Button("Open Terminals ›") { select(.plugin("terminals")) }
                    .buttonStyle(SettingsButtonStyle(kind: .ghost))
            }
        default:
            EmptyView()
        }
    }

    private var terminalFontSize: Binding<Double> {
        Binding { app.terminalFontSize } set: { GhosttyApp.shared.setConfig("font-size", AppModel.points($0)) }
    }

    private var fontFamily: Binding<String> {
        Binding { GhosttyApp.shared.theme.fontFamily.flatMap { $0 == BundledFonts.mono ? nil : $0 } ?? "" } set: { GhosttyApp.shared.setConfig("font-family", $0.isEmpty ? nil : "\"\($0)\"") }
    }
}

private struct ClaudeCodeSettings: View {
    @Environment(AppModel.self) private var app
    @State private var hooksCopied = false

    private static let tool = CommandLineTool.name(flavor: ClaudeConnector.bundleFlavor())

    @Environment(\.theme) private var theme

    @ViewBuilder var body: some View {
        if app.claude.phase != .missing {
            SettingsGroup(title: "Claude Code") {
                SettingsRow(title: "Connection") {
                    switch app.claude.phase {
                    case .checking, .missing:
                        ProgressView().controlSize(.small)
                    case .disconnected:
                        Button("Connect Claude Code") { Task { await app.claude.connect() } }
                            .buttonStyle(SettingsButtonStyle())
                            .disabled(app.claude.busy)
                    case .other(let command):
                        Text("\(app.claude.serverName) runs \(command.isEmpty ? "another command" : command)")
                            .foregroundStyle(theme.text2)
                            .lineLimit(1)
                            .truncationMode(.middle)
                        Button("Reconnect") { Task { await app.claude.connect() } }
                            .buttonStyle(SettingsButtonStyle())
                            .disabled(app.claude.busy)
                    case .connected:
                        Text("Connected")
                            .foregroundStyle(theme.text2)
                        Button("Reconnect") { Task { await app.claude.connect() } }
                            .buttonStyle(SettingsButtonStyle(kind: .ghost))
                            .disabled(app.claude.busy)
                    }
                }
                SettingsRow(title: "Notification hooks", detail: "Merge into ~/.claude/settings.json; needs the “\(Self.tool)” command and jq.") {
                    Button(hooksCopied ? "Copied" : "Copy Hooks") { copyHooks() }
                        .buttonStyle(SettingsButtonStyle())
                }
                if !app.claude.output.isEmpty {
                    Text(app.claude.output)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.text2)
                        .textSelection(.enabled)
                }
            }
        }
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

@MainActor
struct PaneFontRows: View {
    let title: String
    let key: String
    @Bindable var settings: AppSettings

    static func has(_ plugin: PluginStatus) -> Bool {
        !plugin.manifest.contributes.sections.isEmpty && !["terminals", "editor-nvim", "secrets"].contains(plugin.id)
    }

    var body: some View {
        SettingsRow(title: title) {
            FontFamilyPicker(selection: family, inherited: settings.interfaceFontFamily, probe: "font.\(key)")
        }
        if let own = settings.paneFontFamilies[key], FontFamilyPicker.needsFallback(own) {
            SettingsRow(title: "\(title) fallback", detail: FontFamilyPicker.fallbackDetail(settings.paneFallbackFamily(key), family: own)) {
                FontFamilyPicker(
                    selection: fallback,
                    inherited: settings.interfaceFallbackFamily.isEmpty ? nil : settings.interfaceFallbackFamily,
                    builtIn: "General · \(FontFamilyPicker.builtInFallback)",
                    specials: [],
                    probe: "font.\(key).fallback"
                )
            }
        }
        SettingsRow(title: "\(title) size", detail: settings.paneFontSizes[key] == nil ? "Follows General." : "") {
            SettingsStepperControl(title: "\(title) size", value: size, range: AppSettings.interfaceFontRange, text: settingsPoints(settings.paneFontSize(key)))
            if settings.paneFontSizes[key] != nil {
                Button("Reset") { settings.resetPaneFont(key) }
                    .buttonStyle(SettingsButtonStyle(kind: .ghost))
                    .help("Follow the interface font size again")
            }
        }
    }

    private var family: Binding<String?> {
        Binding { settings.paneFontFamilies[key] } set: { settings.setPaneFontFamily(key, $0) }
    }

    private var size: Binding<Double> {
        Binding { settings.paneFontSize(key) } set: { settings.setPaneFontSize(key, $0) }
    }

    private var fallback: Binding<String?> {
        Binding { settings.paneFallbackFamilies[key] } set: { settings.setPaneFallbackFamily(key, $0) }
    }
}

struct FontFamilyPicker: View {
    @Binding var selection: String?
    let inherited: String?
    var builtIn: String?
    var specials = [FontFamily.terminal, FontFamily.system, FontFamily.systemMonospaced]
    let probe: String

    static let builtInFallback = "\(BundledFonts.mono) · built in"
    static let preview = "Build passed · Сборка прошла · 0123 → ⌘K ✓"

    var body: some View {
        Menu {
            Picker("Font", selection: $selection) {
                if let inherited {
                    Text("General · \(Self.name(inherited))").tag(String?.none)
                    Divider()
                } else if let builtIn {
                    Text(builtIn).tag(String?.none)
                    Divider()
                }
                if !specials.isEmpty {
                    ForEach(specials, id: \.self) { Text(Self.name($0)).tag(String?.some($0)) }
                    Divider()
                }
                ForEach(FontFamilies.monospaced, id: \.self) { Text($0).tag(String?.some($0)) }
            }
            .pickerStyle(.inline)
            .labelsHidden()
            Divider()
            Menu(moreFontsTitle) {
                Picker("More fonts", selection: $selection) {
                    ForEach(FontFamilies.proportional, id: \.self) { Text($0).tag(String?.some($0)) }
                }
                .pickerStyle(.inline)
                .labelsHidden()
            }
        } label: {
            SettingsMenuLabel(text: title)
        }
        .settingsMenu()
        .testNode(probe, role: "menu")
    }

    private var title: String {
        guard let selection else { return inherited.map { "General · \(Self.name($0))" } ?? builtIn ?? Self.name(FontFamily.system) }
        return Self.name(selection)
    }

    private var moreFontsTitle: String {
        guard let selection, FontFamilies.proportional.contains(selection) else { return "More fonts" }
        return "More fonts · \(selection)"
    }

    static func name(_ family: String) -> String {
        switch family {
        case FontFamily.terminal: "Terminals font · \(terminalFamily ?? BundledFonts.mono)"
        case FontFamily.system: "System"
        case FontFamily.systemMonospaced: "System monospaced"
        default: family
        }
    }

    static var terminalFamily: String? {
        GhosttyApp.shared.theme.fontFamily.flatMap { $0.isEmpty ? nil : $0 }
    }

    static func needsFallback(_ family: String) -> Bool {
        let resolved = family == FontFamily.terminal ? terminalFamily ?? BundledFonts.mono : family
        return ![BundledFonts.mono, FontFamily.system, FontFamily.systemMonospaced].contains(resolved)
    }

    static func isMissing(_ fallback: String) -> Bool {
        !fallback.isEmpty && !FontCascade.isInstalled(fallback)
    }

    static func fallbackDetail(_ fallback: String, family: String) -> String {
        if !needsFallback(family) { return "Only for another interface font: \(BundledFonts.mono) and the system fonts have every letter." }
        if isMissing(fallback) { return "\(fallback) is not installed on this Mac. Clubmate uses \(BundledFonts.mono) (built in) until you install it." }
        return "For letters the interface font does not have, e.g. Cyrillic in \(BundledFonts.atkinson)."
    }
}

enum FontFamilies {
    static let monospaced: [String] = {
        let names = NSFontManager.shared.availableFontNames(with: .fixedPitchFontMask) ?? []
        return Array(Set(names.compactMap { NSFont(name: $0, size: 12)?.familyName })).filter { !$0.hasPrefix(".") }.sorted()
    }()

    static let proportional: [String] = {
        let fixed = Set(monospaced)
        return NSFontManager.shared.availableFontFamilies.filter { !$0.hasPrefix(".") && !fixed.contains($0) }.sorted()
    }()

    static func isFixedPitch(_ family: String) -> Bool {
        monospaced.contains(family)
    }
}
