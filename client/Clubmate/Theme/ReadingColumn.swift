import AppKit

import ClubmateShared

private struct ColumnFont: Hashable {
    let family: String?
    let fallback: String
    let size: CGFloat
}

private enum ColumnWidths {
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
}

extension Theme {
    var readingColumn: CGFloat {
        ColumnWidths.width(ColumnFont(family: uiFamily, fallback: fallbackFamily, size: uiSize)) { nsFont(size: uiSize, bold: false) }
    }
}
