import CoreText
import Foundation

public enum FontCascade {
    nonisolated(unsafe) private static let cache = NSCache<NSString, CTFont>()
    nonisolated(unsafe) private static let installed = NSCache<NSString, NSNumber>()
    nonisolated(unsafe) private static let fontsChanged = NotificationCenter.default.addObserver(
        forName: NSNotification.Name(kCTFontManagerRegisteredFontsChangedNotification as String), object: nil, queue: nil
    ) { _ in
        cache.removeAllObjects()
        installed.removeAllObjects()
    }

    public static func font(family: String, fallback: String, size: CGFloat, bold: Bool) -> CTFont? {
        _ = fontsChanged
        let key = "\(family)\u{1}\(fallback)\u{1}\(size)\u{1}\(bold)"
        if let font = cache.object(forKey: key as NSString) { return font }
        guard isInstalled(family) else { return nil }
        let weight: CGFloat = bold ? 0.3 : 0
        let cascade = chain(family: family, fallback: fallback).map { descriptor($0, weight: weight) }
        let base = CTFontDescriptorCreateCopyWithAttributes(descriptor(family, weight: weight), [kCTFontCascadeListAttribute: cascade] as CFDictionary)
        let font = CTFontCreateWithFontDescriptor(base, size, nil)
        cache.setObject(font, forKey: key as NSString)
        return font
    }

    public static func chain(family: String, fallback: String) -> [String] {
        var seen: Set = [family]
        return [fallback, BundledFonts.mono].filter { !$0.isEmpty && isInstalled($0) && seen.insert($0).inserted }
    }

    public static func isInstalled(_ family: String) -> Bool {
        _ = fontsChanged
        if installed.object(forKey: family as NSString) != nil { return true }
        let wanted = CTFontDescriptorCreateWithAttributes([kCTFontFamilyNameAttribute: family] as CFDictionary)
        guard CTFontDescriptorCreateMatchingFontDescriptor(wanted, NSSet(object: kCTFontFamilyNameAttribute) as CFSet) != nil else { return false }
        installed.setObject(true, forKey: family as NSString)
        return true
    }

    public static func css(_ family: String, fallback: String, generic: String) -> String {
        ([family] + chain(family: family, fallback: fallback)).map { "\"\($0)\"" }.joined(separator: ", ") + ", " + generic
    }

    private static func descriptor(_ family: String, weight: CGFloat) -> CTFontDescriptor {
        CTFontDescriptorCreateWithAttributes([kCTFontFamilyNameAttribute: family, kCTFontTraitsAttribute: [kCTFontWeightTrait: weight]] as CFDictionary)
    }
}
