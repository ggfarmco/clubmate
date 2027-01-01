import Foundation

public struct DocumentTheme: Hashable, Sendable {
    public var background: String
    public var text: String
    public var muted: String
    public var accent: String
    public var border: String
    public var codeBackground: String
    public var success: String
    public var warning: String
    public var danger: String
    public var font: String
    public var codeFont: String
    public var fontSize: Double
    public var dark: Bool
    public var inset: Double?
    public var top: Double?
    public var column: Double?
    public var sheet: String?
    public var aside: Double?
    public var chat = false
    public var dock = false
    public var nativeChrome = false
    public var nativeZoom = false
    public var bottom: Double?

    public init(
        background: String, text: String, muted: String, accent: String, border: String, codeBackground: String,
        success: String, warning: String, danger: String,
        font: String = DocumentTheme.systemFont, codeFont: String = DocumentTheme.bundledMonoFont, fontSize: Double = 15, dark: Bool
    ) {
        self.background = background
        self.text = text
        self.muted = muted
        self.accent = accent
        self.border = border
        self.codeBackground = codeBackground
        self.success = success
        self.warning = warning
        self.danger = danger
        self.font = font
        self.codeFont = codeFont
        self.fontSize = fontSize
        self.dark = dark
    }

    public static let systemFont = "-apple-system, system-ui, sans-serif"
    public static let monoFont = "ui-monospace, \"SF Mono\", Menlo, monospace"
    public static let bundledMonoFont = "\"\(BundledFonts.mono)\", " + monoFont

    public static func system(dark: Bool) -> DocumentTheme {
        DocumentTheme(dark ? DocumentBase.systemDark : DocumentBase.systemLight, fontSize: 17, dark: dark)
    }

    public static func mate(dark: Bool) -> DocumentTheme {
        DocumentTheme(dark ? DocumentBase.mateDark : DocumentBase.mateLight, font: bundledMonoFont, fontSize: 13, dark: dark)
    }

    private init(_ colours: DocumentColours, font: String = DocumentTheme.systemFont, fontSize: Double, dark: Bool) {
        self.init(
            background: colours.background, text: colours.text, muted: colours.muted, accent: colours.accent, border: colours.border,
            codeBackground: colours.codeBackground, success: colours.success, warning: colours.warning, danger: colours.danger,
            font: font, fontSize: fontSize, dark: dark
        )
    }

    public var css: String {
        let vars = [
            ("bg", background), ("text", text), ("muted", muted), ("accent", accent), ("border", border), ("code-bg", codeBackground),
            ("success", success), ("warning", warning), ("danger", danger), ("font", font), ("code-font", codeFont),
            ("size", "\(fontSize)px"), ("dark", dark ? "1" : "0"),
        ] + (inset.map { [("inset", "\($0)px")] } ?? []) + (top.map { [("top", "\($0)px")] } ?? []) + (column.map { [("column", "\($0)px")] } ?? []) + (sheet.map { [("sheet", $0)] } ?? []) + (aside.map { [("aside", "\($0)px")] } ?? []) + (chat ? [("chat", "1")] : []) + (dock ? [("dock", "1")] : []) + (nativeChrome ? [("native-chrome", "1")] : []) + (nativeZoom ? [("native-zoom", "1")] : []) + (bottom.map { [("bottom", "\($0)px")] } ?? [])
        return ":root{color-scheme:\(dark ? "dark" : "light");" + vars.map { "--\($0.0):\($0.1);" }.joined() + "}"
    }
}
