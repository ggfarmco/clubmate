import SwiftUI

import ClubmateDocument
import ClubmateKit

struct SettingsNativeFacts {
    let app: AppModel
    let settings: AppSettings
    let plugins: SettingsPlugins
    let mac: ThisMacIdentity

    @MainActor
    var state: NativeSettingsState {
        var state = NativeSettingsState()
        thisMac(&state)
        code(&state)
        text(&state)
        Self.phone(app.remoteDevices, &state)
        state.captions[.claudeHooks] = "Merge into ~/.claude/settings.json; needs the “\(ClaudeCodeSettings.tool)” command and jq."
        if case .other(let command) = app.claude.phase {
            state.captions[.claudeConnection] = "\(app.claude.serverName) runs \(command.isEmpty ? "another command" : command)."
        }
        if app.claude.phase == .missing { state.hidden.formUnion([.claudeConnection, .claudeHooks]) }
        return state
    }

    @MainActor
    private func thisMac(_ state: inout NativeSettingsState) {
        state.values[.name] = mac.name
        state.captions[.name] = mac.blocked ?? mac.nameCaption
        state.captions[.colour] = mac.colourCaption
        state.captions[.titleBar] = mac.titleBarCaption
        state.values[.titleBar] = mac.titleBarColour ? "On" : "Off"
        if !mac.editable { state.hidden.formUnion([.colour, .titleBar]) }
        if !app.notifications.systemOff { state.hidden.insert(.notifications) }
    }

    @MainActor
    private func code(_ state: inout NativeSettingsState) {
        if let editors = app.editors.state {
            state.values[.neovim] = editors.isOn(EditorState.neovim) ? "On" : "Off"
            if !editors.isOn(EditorState.neovim), !editors.caption.isEmpty { state.captions[.neovim] = editors.caption }
            if !editors.importRow { state.hidden.insert(.neovimImport) }
        } else {
            state.hidden.formUnion([.neovim, .neovimImport])
        }
        if GhosttyConfigReader.systemConfig == nil { state.hidden.insert(.ghosttyImport) }
        if let editors = plugins.editors, editors.enabled.count > 1 {
            state.values[.defaultEditor] = editors.enabled.first { $0.plugin == editors.default }?.name
        } else {
            state.hidden.insert(.defaultEditor)
        }
    }

    @MainActor
    private func text(_ state: inout NativeSettingsState) {
        state.values[.sidebarSide] = settings.sidebarSide.rawValue.capitalized
        state.values[.interfaceFont] = "\(FontFamilyPicker.name(settings.interfaceFontFamily)) · \(settingsPoints(settings.interfaceFontSize))"
        state.values[.terminalsFont] = "\(FontFamilyPicker.terminalFamily ?? BundledFonts.mono) · \(settingsPoints(app.terminalFontSize))"
        state.captions[.fallbackFont] = FontFamilyPicker.fallbackDetail(settings.interfaceFallbackFamily, family: settings.interfaceFontFamily)
        if !FontFamilyPicker.needsFallback(settings.interfaceFontFamily), settings.interfaceFallbackFamily.isEmpty { state.hidden.insert(.fallbackFont) }
        if settings.paneFontOverrideCount == 0 { state.hidden.insert(.resetFonts) }
        if fontChoices.isEmpty { state.hidden.insert(.anotherPlugin) }
    }

    @MainActor
    static func phone(_ model: RemoteDevicesModel) -> NativeSettingsState {
        var state = NativeSettingsState()
        phone(model, &state)
        return state
    }

    @MainActor
    private static func phone(_ model: RemoteDevicesModel, _ state: inout NativeSettingsState) {
        guard model.phase == .ready, let status = model.status else {
            state.hidden.formUnion([.allowDevices, .pairDevice, .pairedDevices, .relay, .relayKey])
            return
        }
        state.values[.allowDevices] = status.enabled ? "On" : "Off"
        if !model.pairHint.isEmpty { state.captions[.pairDevice] = model.pairHint }
        state.values[.pairedDevices] = String(model.devices.count)
        if model.devices.isEmpty { state.hidden.insert(.pairedDevices) }
        guard status.enabled, let tunnel = status.tunnel else {
            state.hidden.formUnion([.relay, .relayKey])
            return
        }
        state.values[.relay] = tunnel.on ? "On" : "Off"
        if !tunnel.on { state.hidden.insert(.relayKey) }
    }

    @MainActor
    var fontKeys: [String] {
        settings.paneFontKeys.sorted { fontName($0).localizedStandardCompare(fontName($1)) == .orderedAscending }
    }

    @MainActor
    func fontName(_ key: String) -> String {
        key == PaneFont.chat ? "Agents · Chat" : plugins.list?.first { $0.id == key }?.name ?? key
    }

    @MainActor
    func fontValue(_ key: String) -> String {
        let family = settings.paneFontFamilies[key].map(FontFamilyPicker.name) ?? "Interface"
        return "\(family) · \(settingsPoints(settings.paneFontSize(key)))"
    }

    @MainActor
    var fontChoices: [String] {
        let taken = Set(settings.paneFontKeys)
        let own = plugins.sorted.filter { !$0.manifest.contributes.sections.isEmpty && !["terminals", "editor-nvim", "secrets"].contains($0.id) }.map(\.id)
        return (own + (own.contains("agents") ? [PaneFont.chat] : [])).filter { !taken.contains($0) }
    }

    @MainActor
    var entries: [SettingsSearchEntry] {
        let trees = plugins.sorted.filter { $0.isEnabled }.flatMap { plugin -> [SettingsSearchEntry] in
            let topic = SettingsPage.topic(plugin: plugin.id)
            guard topic?.drawnByPlugin != true, let view = plugins.store?.slot(SettingsPage.slot(plugin: plugin.id)) else { return [] }
            return SettingsSearch.entries(tree: view.tree, plugin: plugin.id, page: topic ?? .plugins, group: topic == nil ? plugin.name : nil)
        }
        let fonts = fontKeys.map { SettingsSearchEntry(page: .text, group: NativeSetting.pluginFonts, anchor: SettingsPage.fontAnchor($0), title: "\(fontName($0)) font", value: fontValue($0)) }
        let secrets = plugins.topics.contains(.secrets) ? [SettingsSearch.secrets] : []
        return secrets + trees + SettingsSearch.entries(native: state) + fonts
            + SettingsSearch.entries(shortcuts: ShortcutCatalog.sections(plugins: plugins.sorted), keys: ShortcutOverrides.shared.keys)
            + SettingsSearch.entries(plugins: plugins.sorted)
    }
}

extension EnvironmentValues {
    @Entry var nativeSettings = NativeSettingsState()
}

struct NativeSettingRow<Control: View>: View {
    let setting: NativeSetting
    var caption: [SettingsText]?
    var dot: Color?
    @ViewBuilder let control: Control

    @Environment(\.nativeSettings) private var state

    init(_ setting: NativeSetting, caption: [SettingsText]? = nil, dot: Color? = nil, @ViewBuilder control: () -> Control) {
        self.setting = setting
        self.caption = caption
        self.dot = dot
        self.control = control()
    }

    var body: some View {
        if state.shows(setting) {
            SettingsLabelRow(anchor: setting.anchor, title: setting.title, caption: caption ?? [SettingsText(state.caption(setting))], dot: dot) {
                EmptyView()
            } control: {
                control
            } below: {
                EmptyView()
            }
        }
    }
}
