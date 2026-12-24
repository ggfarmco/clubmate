import CoreText
import Foundation

public enum ReadingColumn {
    public static let characters: CGFloat = 80

    static let sheetColumn: CGFloat = 577
    static let sheetLeast: CGFloat = 888
    static let sheetMost: CGFloat = 1320
    static let sheetShare: CGFloat = 0.6

    public static func sheet(pane: CGFloat, column: CGFloat, inset: CGFloat) -> CGFloat {
        let scale = column / sheetColumn
        return max(0, min(pane - inset * 2, max(sheetLeast * scale, min(sheetShare * pane, sheetMost * scale)))).rounded(.down)
    }

    static let sample = "Широкая электрификация южных губерний даст мощный толчок подъёму сельского хозяйства. The quick brown fox jumps over the lazy dog."

    public static func width(_ font: CTFont) -> CGFloat {
        let text = NSAttributedString(string: sample, attributes: [NSAttributedString.Key(kCTFontAttributeName as String): font])
        let line = CTLineGetTypographicBounds(CTLineCreateWithAttributedString(text), nil, nil, nil)
        return (CGFloat(line) / CGFloat(sample.utf16.count) * characters).rounded(.up)
    }
}
