import AppKit
import SwiftUI

import ClubmateDocument
import ClubmateKit

struct Theme: Sendable {
    var background: Color
    var foreground: Color
    var accent: Color
    var success: Color
    var successInk: Color
    var warning: Color
    var warningInk: Color
    var onWarning: Color
    var danger: Color
    var dangerInk: Color
    var fontFamily: String?
    var interfaceFamily = FontFamily.terminal
    var fallbackFamily = ""
    static let baseSize: CGFloat = 12

    var uiSize = baseSize
    var typeStep: CGFloat = 0
    var isDark: Bool
    var backgroundHex: String
    var foregroundHex: String
    var terminal: ThemeEvent?
    var surface1: Color
    var surface2: Color
    var surface3: Color
    var text2: Color
    var muted: Color
    var accentInk: Color
    var onAccent: Color
    private var documentBase: DocumentTheme

    init(background: RGB, foreground: RGB, accent: RGB, success: RGB, warning: RGB, danger: RGB, fontFamily: String?) {
        let roles = ThemeRoles(background: background, foreground: foreground, accent: accent, success: success, warning: warning, danger: danger)
        func mix(_ amount: Double) -> String { background.mixed(with: foreground, amount: amount).eventHex }
        let dark = background.isDark
        self.background = Color(background)
        self.foreground = Color(foreground)
        self.accent = Color(accent)
        self.success = Color(success)
        self.successInk = Color(roles.successInk)
        self.warning = Color(warning)
        self.warningInk = Color(roles.warningInk)
        self.onWarning = Color(roles.onWarning)
        self.danger = Color(danger)
        self.dangerInk = Color(roles.dangerInk)
        self.fontFamily = fontFamily
        self.isDark = dark
        self.backgroundHex = background.eventHex
        self.foregroundHex = foreground.eventHex
        self.surface1 = Color(roles.surface1)
        self.surface2 = Color(roles.surface2)
        self.surface3 = Color(roles.surface3)
        self.text2 = Color(foreground).opacity(roles.text2Alpha)
        self.muted = Color(foreground).opacity(roles.mutedAlpha)
        self.accentInk = Color(roles.accentInk)
        self.onAccent = Color(roles.onAccent)
        self.documentBase = DocumentTheme(
            background: background.eventHex, text: foreground.eventHex,
            muted: mix(roles.mutedAlpha), accent: roles.accentInk.eventHex,
            border: mix(Roles.Mix.border), codeBackground: mix(Roles.Mix.surface2),
            success: roles.successInk.eventHex, warning: roles.warningInk.eventHex, danger: roles.dangerInk.eventHex,
            dark: dark
        )
    }

    var document: DocumentTheme {
        var theme = documentBase
        theme.font = Self.css(uiFamily, fallback: fallbackFamily)
        theme.codeFont = Self.css(fontFamily, fallback: nil)
        theme.fontSize = uiSize + 1
        return theme
    }

    var uiFamily: String? {
        interfaceFamily == FontFamily.terminal ? fontFamily : interfaceFamily
    }

    var faint: Color { foreground.opacity(isDark ? Roles.Mix.faintDark : Roles.Mix.faintLight) }
    var border: Color { foreground.opacity(Roles.Mix.border) }
    var borderStrong: Color { foreground.opacity(Roles.Mix.borderStrong) }
    var hover: Color { foreground.opacity(Roles.Mix.hover) }
    var pressed: Color { foreground.opacity(Roles.Mix.pressed) }
    var selected: Color { accent.opacity(Roles.Mix.selected) }
    var selectedIdle: Color { foreground.opacity(Roles.Mix.selectedIdle) }
    let focusRing: CGFloat = 1.5

    func toneBg(_ tone: Color) -> Color { tone.opacity(Roles.Mix.toneBg) }
    func toneBorder(_ tone: Color) -> Color { tone.opacity(Roles.Mix.toneBorder) }

    var ui: Font { font(size: uiSize) }
    var uiSmall: Font { font(size: uiSize - 1) }
    var uiSmallStrong: Font { font(size: uiSize - 1, bold: true) }
    var strong: Font { font(size: uiSize, bold: true) }
    var lead: Font { font(size: uiSize + 1) }
    var title: Font { font(size: uiSize + 1, bold: true) }
    var entry: Font { font(size: uiSize + 1) }
    var heading: Font { font(size: uiSize + 4, bold: true) }
    var page: Font { font(size: uiSize + 5, bold: true) }
    var count: Font { Self.font(uiFamily, fallback: fallbackFamily, size: max(9, typeSize - 2), bold: true) }
    var glyph: Font { .system(size: typeSize - 4, weight: .semibold) }
    var mono: Font { Self.font(fontFamily, fallback: nil, size: typeSize, bold: false) }
    var monoSmall: Font { Self.font(fontFamily, fallback: nil, size: typeSize - 1, bold: false) }
    var typeSize: CGFloat { uiSize + typeStep }

    var rowHeight: CGFloat { (uiSize * 5 / 3).rounded() }
    var labelMaxWidth: CGFloat { (uiSize * 12).rounded() }
    var rowHeightThin: CGFloat { (uiSize * 3 / 2).rounded() }
    var rowHeight2: CGFloat { (uiSize * 3).rounded() }
    var rowLine: CGFloat { (uiSize * 4 / 3).rounded() }
    var smallLine: CGFloat { ((uiSize - 1) * 4 / 3).rounded() }
    var control: CGFloat { (uiSize * 2).rounded() }
    var pill: CGFloat { (uiSize * 11 / 6).rounded() }
    var header: CGFloat { (uiSize * 8 / 3).rounded() }
    let rail: CGFloat = 40
    let pageHeader: CGFloat = 48
    let pageColumn: CGFloat = 680
    private static let paneGutter: CGFloat = 8
    private(set) var gutter = Self.paneGutter
    let indent: CGFloat = 12
    var hang: CGFloat { uiSize + spacing.l }
    var iconColumn: CGFloat { uiSize + spacing.xs + spacing.l }
    var eventLead: CGFloat { uiSize * 3 }
    var eventColumn: CGFloat { eventLead + spacing.l + EventRow.iconWidth + spacing.l }
    let spacing = Spacing()
    let radius = Radius()

    struct Spacing: Sendable {
        let xs: CGFloat = 2
        let s: CGFloat = 4
        let m: CGFloat = 6
        let l: CGFloat = 8
        let xl: CGFloat = 12
        let xxl: CGFloat = 16
        let section: CGFloat = 24
        let overlay: CGFloat = 48
        let capsule = EdgeInsets(top: 3, leading: 10, bottom: 3, trailing: 10)
        let chip = EdgeInsets(top: 2, leading: 7, bottom: 2, trailing: 7)
        let badge = EdgeInsets(top: 1, leading: 6, bottom: 1, trailing: 6)
        let field = EdgeInsets(top: 0, leading: 6, bottom: 0, trailing: 6)
    }

    struct Radius: Sendable {
        let s: CGFloat = 3
        let m: CGFloat = 5
        let l: CGFloat = 8
        let xl: CGFloat = 14
    }

    var event: ThemeEvent? { terminal }

    func tone(_ name: String?) -> Color? {
        switch Roles.canonicalTone(name) {
        case "accent": accentInk
        case "success": successInk
        case "warning": warningInk
        case "danger": dangerInk
        default: nil
        }
    }

    func toneFill(_ name: String?) -> Color? {
        switch Roles.canonicalTone(name) {
        case "accent": accent
        case "success": success
        case "warning": warning
        case "danger": danger
        default: nil
        }
    }

    static let identities = Roles.identityTokens

    func identity(_ token: String?) -> Color {
        Self.identity(token, dark: isDark)
    }

    static func identity(_ token: String?, dark isDark: Bool) -> Color {
        let pair = Roles.identity(token)
        return Color(RGB(hex: isDark ? pair.dark : pair.light))
    }

    static func identityName(_ token: String?) -> String {
        (token.flatMap { identities.contains($0) ? $0 : nil } ?? "graphite").capitalized
    }

    func scaled(_ size: Double) -> Theme {
        var theme = self
        theme.uiSize = size
        return theme
    }

    func stepped(_ step: Double) -> Theme {
        var theme = self
        theme.typeStep = step
        return theme
    }

    func interface(family: String, fallback: String, size: Double) -> Theme {
        var theme = scaled(size)
        theme.interfaceFamily = family
        theme.fallbackFamily = fallback
        return theme
    }

    func quoted() -> Theme {
        var theme = self
        theme.foreground = text2
        theme.foregroundHex += ".quoted"
        return theme
    }

    func withoutGutter() -> Theme {
        var theme = self
        theme.gutter = 0
        return theme
    }

    func withGutter() -> Theme {
        var theme = self
        theme.gutter = Self.paneGutter
        return theme
    }

    func rowHeight(lines: Int, under: Bool) -> CGFloat {
        (under ? rowHeight2 : rowHeight) + rowLine * CGFloat(max(0, lines - 1))
    }

    func nsFont(size: CGFloat, bold: Bool) -> NSFont {
        if Self.cascades(uiFamily), let family = uiFamily, let font = FontCascade.font(family: family, fallback: fallbackFamily, size: size, bold: bold) {
            return font as NSFont
        }
        return Self.nsFont(uiFamily, size: size, bold: bold)
    }

    func nsMono(size: CGFloat, bold: Bool) -> NSFont {
        Self.nsFont(fontFamily, size: size, bold: bold)
    }

    private func font(size: CGFloat, bold: Bool = false) -> Font {
        Self.font(uiFamily, fallback: fallbackFamily, size: size + typeStep, bold: bold)
    }

    private static func cascades(_ family: String?) -> Bool {
        guard let family, !family.isEmpty else { return false }
        return family != FontFamily.system && family != FontFamily.systemMonospaced
    }

    private static func font(_ family: String?, fallback: String?, size: CGFloat, bold: Bool) -> Font {
        if let fallback, cascades(family), let family, let font = FontCascade.font(family: family, fallback: fallback, size: size, bold: bold) {
            return Font(font)
        }
        let font: Font = switch family {
        case FontFamily.system: .system(size: size)
        case FontFamily.systemMonospaced: .system(size: size, design: .monospaced)
        case nil, "": .custom(BundledFonts.mono, size: size)
        case let family?: .custom(family, size: size)
        }
        return bold ? font.weight(.semibold) : font
    }

    private static func nsFont(_ family: String?, size: CGFloat, bold: Bool) -> NSFont {
        let weight: NSFont.Weight = bold ? .semibold : .regular
        if family == FontFamily.system { return .systemFont(ofSize: size, weight: weight) }
        let family = family.flatMap { $0.isEmpty ? nil : $0 } ?? BundledFonts.mono
        guard family != FontFamily.systemMonospaced,
              let font = NSFontManager.shared.font(withFamily: family, traits: bold ? .boldFontMask : [], weight: 5, size: size) ?? NSFont(name: family, size: size)
        else { return .monospacedSystemFont(ofSize: size, weight: weight) }
        return bold ? NSFontManager.shared.convert(font, toHaveTrait: .boldFontMask) : font
    }

    private static func css(_ family: String?, fallback: String?) -> String {
        guard let family, !family.isEmpty else { return DocumentTheme.bundledMonoFont }
        switch family {
        case FontFamily.system: return DocumentTheme.systemFont
        case FontFamily.systemMonospaced: return DocumentTheme.monoFont
        default:
            let generic = FontFamilies.isFixedPitch(family) ? DocumentTheme.monoFont : DocumentTheme.systemFont
            guard let fallback else { return "\"\(family)\", \(generic)" }
            return FontCascade.css(family, fallback: fallback, generic: generic)
        }
    }

    static let fallback = mate(dark: true)

    static func mate(dark: Bool) -> Theme {
        let base = dark ? Roles.mateDark : Roles.mateLight
        return Theme(
            background: RGB(hex: base.bg), foreground: RGB(hex: base.fg), accent: RGB(hex: base.accent),
            success: RGB(hex: base.success), warning: RGB(hex: base.warning), danger: RGB(hex: base.danger), fontFamily: nil
        )
    }
}

extension RGB {
    var eventHex: String {
        ThemeEvent.hex(red: UInt8((red * 255).rounded()), green: UInt8((green * 255).rounded()), blue: UInt8((blue * 255).rounded()))
    }
}

extension Color {
    init(_ rgb: RGB) {
        self.init(red: rgb.red, green: rgb.green, blue: rgb.blue)
    }
}

private struct ThemeKey: EnvironmentKey {
    static let defaultValue = Theme.fallback
}

extension EnvironmentValues {
    var theme: Theme {
        get { self[ThemeKey.self] }
        set { self[ThemeKey.self] = newValue }
    }
}

extension Text.TruncationMode {
    static let label: Self = .tail
    static let path: Self = .head

    init(_ truncate: SDUITruncate) {
        switch truncate {
        case .tail: self = .label
        case .middle: self = .middle
        case .head: self = .head
        }
    }
}

extension View {
    /// Clubmate's own words are never cut: they take the lines they need at the width they get.
    func wholeText() -> some View {
        lineLimit(nil).fixedSize(horizontal: false, vertical: true)
    }
}

/// A head with a trailing part of Clubmate's words: beside it, or whole under it when the width is short.
struct TrailingOrBelow<Head: View, Tail: View>: View {
    var spacing: CGFloat?
    var indent: CGFloat = 0
    @ViewBuilder let head: () -> Head
    @ViewBuilder let tail: () -> Tail

    @Environment(\.theme) private var theme

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: spacing ?? theme.spacing.m) {
                head()
                Spacer(minLength: theme.spacing.m)
                tail().fixedSize()
            }
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                HStack(spacing: spacing ?? theme.spacing.m) {
                    head()
                    Spacer(minLength: 0)
                }
                tail()
                    .wholeText()
                    .padding(.leading, indent)
            }
        }
    }
}

struct MacDot: View {
    let colour: String?
    var size: CGFloat = 8
    var dark: Bool?

    @Environment(\.theme) private var theme

    var body: some View {
        Circle()
            .fill(dark.map { Theme.identity(colour, dark: $0) } ?? theme.identity(colour))
            .frame(width: size, height: size)
            .accessibilityHidden(true)
    }
}
