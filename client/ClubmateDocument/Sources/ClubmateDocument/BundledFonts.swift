import CoreText
import Foundation

public enum BundledFonts {
    public static let mono = "JetBrains Mono"
    public static let atkinson = "Atkinson Hyperlegible Next"
    public static let atkinsonMono = "Atkinson Hyperlegible Mono"
    static let files = [
        "JetBrainsMono.ttf", "JetBrainsMono-Italic.ttf",
        "AtkinsonHyperlegibleNext.ttf", "AtkinsonHyperlegibleNext-Italic.ttf",
        "AtkinsonHyperlegibleMono.ttf", "AtkinsonHyperlegibleMono-Italic.ttf",
    ]

    @discardableResult
    public static func register() -> Bool {
        registered
    }

    private static let registered: Bool = files.allSatisfy { file in
        var error: Unmanaged<CFError>?
        let url = DocumentPage.web.appendingPathComponent(file) as CFURL
        if CTFontManagerRegisterFontsForURL(url, .process, &error) { return true }
        guard let error = error?.takeRetainedValue() else { return false }
        return CFErrorGetCode(error) == CTFontManagerError.alreadyRegistered.rawValue
    }
}
