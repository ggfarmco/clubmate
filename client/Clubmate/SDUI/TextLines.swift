import AppKit

@MainActor
enum TextLines {
    private struct Key: Hashable {
        let text: String
        let font: NSFont
        let width: CGFloat
        let limit: Int
    }

    private static let kept = 8000
    private static var counts: [Key: Int] = [:]

    static func width(_ text: String, font: NSFont) -> CGFloat {
        (text as NSString).size(withAttributes: [.font: font]).width.rounded(.up)
    }

    static func count(_ text: String, font: NSFont, width: CGFloat, limit: Int) -> Int {
        guard limit > 1, width > 0 else { return 1 }
        let key = Key(text: text, font: font, width: width.rounded(.down), limit: limit)
        if let known = counts[key] { return known }
        let line = NSLayoutManager().defaultLineHeight(for: font)
        let box = (text as NSString).boundingRect(with: NSSize(width: key.width, height: .greatestFiniteMagnitude), options: [.usesLineFragmentOrigin, .usesFontLeading], attributes: [.font: font])
        let count = min(limit, max(1, Int((box.height / max(1, line)).rounded())))
        if counts.count >= kept { counts.removeAll(keepingCapacity: true) }
        counts[key] = count
        return count
    }
}
