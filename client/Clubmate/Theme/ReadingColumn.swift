import AppKit

import ClubmateShared

private struct ColumnFont: Hashable {
    let family: String?
    var mono: String?
    let fallback: String
    let size: CGFloat
}

private enum ColumnMetrics {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var widths: [ColumnFont: CGFloat] = [:]

    static func width(_ font: ColumnFont, make: () -> NSFont) -> CGFloat {
        lock.lock()
        defer { lock.unlock() }
        if let width = widths[font] { return width }
        let width = ReadingColumn.width(make() as CTFont)
        widths[font] = width
        return width
    }

    nonisolated(unsafe) private static var lines: [ColumnFont: CGFloat] = [:]

    static func line(_ font: ColumnFont, make: () -> [NSFont]) -> CGFloat {
        lock.lock()
        defer { lock.unlock() }
        if let line = lines[font] { return line }
        let text = NSMutableAttributedString()
        for font in make() { text.append(NSAttributedString(string: "xй", attributes: [.font: font])) }
        let storage = NSTextStorage(attributedString: text)
        let layout = NSLayoutManager()
        layout.addTextContainer(NSTextContainer(size: NSSize(width: CGFloat.greatestFiniteMagnitude, height: .greatestFiniteMagnitude)))
        storage.addLayoutManager(layout)
        let line = layout.lineFragmentRect(forGlyphAt: 0, effectiveRange: nil).height
        lines[font] = line
        return line
    }
}

extension Theme {
    var readingColumn: CGFloat {
        ColumnMetrics.width(ColumnFont(family: uiFamily, fallback: fallbackFamily, size: uiSize)) { nsFont(size: uiSize, bold: false) }
    }

    var proseLine: CGFloat {
        ColumnMetrics.line(ColumnFont(family: uiFamily, mono: fontFamily, fallback: fallbackFamily, size: uiSize)) {
            [nsFont(size: uiSize, bold: false), nsMono(size: uiSize, bold: false)]
        }
    }
}
