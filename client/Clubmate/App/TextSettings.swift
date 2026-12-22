import AppKit
import SwiftUI

import ClubmateDocument
import ClubmateKit

struct TextSettings: View {
    @Bindable var settings: AppSettings
    let facts: SettingsNativeFacts

    @Environment(AppModel.self) private var app
    @Environment(SettingsNavigator.self) private var navigator

    var body: some View {
        SettingsPageView(title: SettingsPage.text.title) {
            TextSample(side: settings.sidebarSide, terminalSize: app.terminalFontSize)
            SettingsSurface {
                NativeSettingRow(.sidebarSide) {
                    SettingsSegmented(title: "Sidebar side", selection: settings.sidebarSide, options: SidebarSide.allCases.map { ($0, $0.rawValue.capitalized) }) { settings.sidebarSide = $0 }
                }
                NativeSettingRow(.interfaceFont) {
                    FontFamilyPicker(title: "Interface font", selection: settings.interfaceFontFamily) { settings.interfaceFontFamily = $0 ?? FontFamily.terminal }
                    SettingsStepper(title: "Interface font size", value: settings.interfaceFontSize, range: AppSettings.interfaceFontRange) { settings.interfaceFontSize = $0 }
                }
                NativeSettingRow(.fallbackFont) {
                    if FontFamilyPicker.isMissing(settings.interfaceFallbackFamily) {
                        SettingsButton(label: "Use built in", kind: .ghost) { settings.interfaceFallbackFamily = "" }
                    }
                    FontFamilyPicker(title: "Fallback", selection: settings.interfaceFallbackFamily.isEmpty ? nil : settings.interfaceFallbackFamily, builtIn: FontFamilyPicker.builtInFallback, specials: []) { settings.interfaceFallbackFamily = $0 ?? "" }
                }
                NativeSettingRow(.terminalsFont) {
                    SettingsPicker(title: "Terminals font", selection: terminalFamily, options: terminalFamilies) { GhosttyApp.shared.setConfig("font-family", $0.isEmpty ? nil : "\"\($0)\"") }
                    SettingsStepper(title: "Terminals font size", value: app.terminalFontSize, range: AppSettings.terminalFontRange) { GhosttyApp.shared.setConfig("font-size", AppModel.points($0)) }
                }
            }
            SettingsFold(page: .text, title: NativeSetting.pluginFonts, summary: fontsSummary) {
                ForEach(fontKeys, id: \.self) { PluginFontRows(name: facts.fontName($0), key: $0, settings: settings) }
                NativeSettingRow(.anotherPlugin) {
                    SettingsMenuButton(name: "Another plugin", text: "Choose a plugin") {
                        facts.fontChoices.filter { !navigator.addedFonts.contains($0) }.map { key in .option(facts.fontName(key), on: false) { navigator.addedFonts.append(key) } }
                    }
                }
                NativeSettingRow(.resetFonts) {
                    SettingsButton(label: "Reset all", safe: false) {
                        settings.resetPaneFonts()
                        navigator.addedFonts = []
                    }
                }
            }
            SettingsFold(page: .text, title: "Typing", summary: typingSummary) {
                SpellingRow(settings: settings)
            }
        }
    }

    private var fontKeys: [String] {
        facts.fontKeys + navigator.addedFonts.filter { !settings.paneFontKeys.contains($0) }
    }

    private var fontsSummary: String {
        switch settings.paneFontOverrideCount {
        case 0: "All plugins use the interface font"
        case 1: "1 plugin has its own"
        case let count: "\(count) plugins have their own"
        }
    }

    private var typingSummary: String {
        let own = settings.spellingWords.count
        return own == 0 ? "\(SpellingWords.builtIn.count) built-in words autocorrect leaves alone" : "Autocorrect leaves \(SpellingWords.builtIn.count) built-in words and \(own) of yours alone"
    }

    private var terminalFamily: String {
        GhosttyApp.shared.theme.fontFamily.flatMap { $0 == BundledFonts.mono ? nil : $0 } ?? ""
    }

    private var terminalFamilies: [(value: String, label: String)] {
        [("", BundledFonts.mono)] + FontFamilies.monospaced.filter { $0 != BundledFonts.mono }.map { ($0, $0) }
    }
}

private struct TextSample: View {
    let side: SidebarSide
    let terminalSize: Double

    private static let sessions = ["Settings window", "Backlog actions", "Journal"]

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            if side == .left {
                sidebar
                rule
            }
            screen
            if side == .right {
                rule
                sidebar
            }
        }
        .fixedSize(horizontal: false, vertical: true)
        .clipShape(RoundedRectangle(cornerRadius: theme.radius.l))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.l).strokeBorder(theme.border, lineWidth: 1))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Sample of the interface and terminal fonts, sidebar on the \(side.rawValue)")
        .testNode("settings.text-sample", role: "group", label: side.rawValue)
    }

    private var rule: some View {
        Rectangle().fill(theme.border).frame(width: 1)
    }

    private var sidebar: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("Agents")
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .padding(.horizontal, theme.spacing.m)
                .frame(height: theme.uiSize * 2 - 2)
            ForEach(Self.sessions, id: \.self) { name in
                Text(name)
                    .font(theme.ui)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .padding(.horizontal, theme.spacing.m)
                    .frame(maxWidth: .infinity, minHeight: theme.uiSize * 2 - 2, alignment: .leading)
                    .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(name == Self.sessions[0] ? theme.selected : .clear))
            }
        }
        .padding(.horizontal, theme.spacing.m)
        .padding(.vertical, theme.spacing.l)
        .frame(width: theme.uiSize * 35 / 3)
        .frame(maxHeight: .infinity, alignment: .top)
        .background(theme.surface1)
    }

    private var screen: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            Text(FontFamilyPicker.preview)
                .font(theme.ui)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .help(FontFamilyPicker.preview)
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                Text("\(Text("$").foregroundStyle(theme.accentInk)) make app")
                Text("BUILD SUCCEEDED")
            }
            .font(Font(theme.nsMono(size: terminalSize, bold: false)))
            .foregroundStyle(theme.foreground)
            .padding(theme.spacing.l)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(theme.surface2, in: RoundedRectangle(cornerRadius: theme.radius.m))
        }
        .padding(SettingsMetrics.inset)
        .frame(maxWidth: .infinity, alignment: .topLeading)
    }
}

private struct PluginFontRows: View {
    let name: String
    let key: String
    let settings: AppSettings

    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    var body: some View {
        SettingsLabelRow(anchor: SettingsPage.fontAnchor(key), title: name) {
            FontFamilyPicker(title: "\(name) font", selection: settings.paneFontFamilies[key], inherited: settings.interfaceFontFamily) { settings.setPaneFontFamily(key, $0) }
            SettingsStepper(title: "\(name) font size", value: settings.paneFontSize(key), range: AppSettings.interfaceFontRange) { settings.setPaneFontSize(key, $0) }
            SettingsButton(label: "Reset", kind: .ghost, safe: false, last: true) {
                settings.clearPaneFont(key)
                navigator.addedFonts.removeAll { $0 == key }
            }
        }
        if let own = settings.paneFontFamilies[key], FontFamilyPicker.needsFallback(own) {
            SettingsLabelRow(anchor: "\(SettingsPage.fontAnchor(key))/fallback", title: "Fallback", caption: [SettingsText(FontFamilyPicker.fallbackDetail(settings.paneFallbackFamily(key), family: own))], indent: SettingsMetrics.inset) {
                EmptyView()
            } control: {
                FontFamilyPicker(
                    title: "\(name) fallback",
                    selection: settings.paneFallbackFamilies[key],
                    inherited: settings.interfaceFallbackFamily.isEmpty ? nil : settings.interfaceFallbackFamily,
                    builtIn: "Interface · \(FontFamilyPicker.builtInFallback)",
                    specials: []
                ) { settings.setPaneFallbackFamily(key, $0) }
            } below: {
                EmptyView()
            }
        }
    }
}

private struct SpellingRow: View {
    @Bindable var settings: AppSettings

    @State private var text = ""

    var body: some View {
        NativeSettingRow(.spelling) {
            SettingsTextField(title: "Autocorrect keeps", text: $text, prompt: "Your words, comma separated", width: 280, submit: commit, left: commit)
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

struct FontFamilyPicker: View {
    let title: String
    let selection: String?
    var inherited: String?
    var builtIn: String?
    var specials = [FontFamily.terminal, FontFamily.system, FontFamily.systemMonospaced]
    let set: (String?) -> Void

    static let builtInFallback = "\(BundledFonts.mono) · built in"
    static let preview = "Build passed · Сборка прошла · 0123 → ⌘K ✓"

    var body: some View {
        SettingsMenuButton(name: title, text: label) { entries }
    }

    private var entries: [SettingsMenuEntry] {
        var out: [SettingsMenuEntry] = []
        if let first = inherited.map({ "Interface · \(Self.name($0))" }) ?? builtIn {
            out += [.option(first, on: selection == nil) { set(nil) }, .divider]
        }
        if !specials.isEmpty { out += specials.map(option) + [.divider] }
        return out + FontFamilies.monospaced.map(option) + [.divider, .submenu(moreFonts, FontFamilies.proportional.map(option))]
    }

    private func option(_ family: String) -> SettingsMenuEntry {
        .option(Self.name(family), on: family == selection) { set(family) }
    }

    private var label: String {
        guard let selection else { return inherited == nil ? builtIn ?? Self.name(FontFamily.system) : "Interface" }
        return Self.name(selection)
    }

    private var moreFonts: String {
        guard let selection, FontFamilies.proportional.contains(selection) else { return "More fonts" }
        return "More fonts · \(selection)"
    }

    static func name(_ family: String) -> String {
        switch family {
        case FontFamily.terminal: "Terminals · \(terminalFamily ?? BundledFonts.mono)"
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
