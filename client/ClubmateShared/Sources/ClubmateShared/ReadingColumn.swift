import CoreText
import Foundation

public enum ReadingColumn {
    public static let characters: CGFloat = 80

    static let sample = "Широкая электрификация южных губерний даст мощный толчок подъёму сельского хозяйства. The quick brown fox jumps over the lazy dog."

    public static func width(_ font: CTFont) -> CGFloat {
        let text = NSAttributedString(string: sample, attributes: [NSAttributedString.Key(kCTFontAttributeName as String): font])
        let line = CTLineGetTypographicBounds(CTLineCreateWithAttributedString(text), nil, nil, nil)
        return (CGFloat(line) / CGFloat(sample.utf16.count) * characters).rounded(.up)
    }
}
