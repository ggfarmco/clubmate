import ClubmateProtocol

public struct ThemeRoles: Sendable {
    public let surface1: RGB
    public let surface2: RGB
    public let surface3: RGB
    public let accentInk: RGB
    public let onAccent: RGB
    public let successInk: RGB
    public let warningInk: RGB
    public let onWarning: RGB
    public let dangerInk: RGB
    public let mutedAlpha: Double
    public let text2Alpha: Double

    public init(background: RGB, foreground: RGB, accent: RGB, success: RGB, warning: RGB, danger: RGB) {
        let surface3 = background.mixed(with: foreground, amount: Roles.Mix.surface3)
        func ink(_ tone: RGB) -> RGB { ThemeContrast.ink(tone, toward: foreground, on: background, reaching: Roles.Contrast.ink) }
        surface1 = background.mixed(with: foreground, amount: Roles.Mix.surface1)
        surface2 = background.mixed(with: foreground, amount: Roles.Mix.surface2)
        self.surface3 = surface3
        mutedAlpha = ThemeContrast.alpha(of: foreground, over: surface3, reaching: Roles.Contrast.muted)
        text2Alpha = ThemeContrast.alpha(of: foreground, over: surface3, reaching: Roles.Contrast.text2)
        accentInk = ink(accent)
        onAccent = ThemeContrast.on(accent, candidates: [background, RGB(hex: 0xFFFFFF)], reaching: Roles.Contrast.on)
        self.successInk = ink(success)
        self.warningInk = ink(warning)
        onWarning = ThemeContrast.on(warning, candidates: [background.isDark ? background : foreground, RGB(hex: 0x1A1A1A)], reaching: Roles.Contrast.on)
        self.dangerInk = ink(danger)
    }
}

extension RGB {
    public var isDark: Bool {
        0.2126 * red + 0.7152 * green + 0.0722 * blue < 128.0 / 255
    }
}
