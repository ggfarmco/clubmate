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

    /// `sheet` for a web page that fills the pane, so that its text starts where the chat's does.
    public static func sheetCSS(column: CGFloat, inset: CGFloat) -> String {
        let scale = column / sheetColumn
        return "round(down, min(100vw - \(inset * 2)px, max(\(sheetLeast * scale)px, min(\(sheetShare * 100)vw, \(sheetMost * scale)px))), 1px)"
    }

    static let sample = "Широкая электрификация южных губерний даст мощный толчок подъёму сельского хозяйства. The quick brown fox jumps over the lazy dog."

    public static func width(_ font: CTFont) -> CGFloat {
        let text = NSAttributedString(string: sample, attributes: [NSAttributedString.Key(kCTFontAttributeName as String): font])
        let line = CTLineGetTypographicBounds(CTLineCreateWithAttributedString(text), nil, nil, nil)
        return (CGFloat(line) / CGFloat(sample.utf16.count) * characters).rounded(.up)
    }
}
