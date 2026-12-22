import Foundation

public enum PaletteFit {
    public static func cut(_ title: String, match: Range<Int>?, room: Int) -> (title: String, match: Range<Int>?) {
        let text = title as NSString
        guard let match, text.length > room, match.upperBound >= room - 1, room > 12 else { return (title, match) }
        let gap = " … "
        let space = text.range(of: " ", options: .backwards, range: NSRange(location: 0, length: Int(Double(room) * 0.36) + 1)).location
        let end = space != NSNotFound && space > 8 ? space : boundary(Int(Double(room) * 0.3), in: text)
        let head = text.substring(to: end).trimmingCharacters(in: CharacterSet(charactersIn: " ,:—-")) + gap
        var from = min(max(text.length - (room - head.utf16.count), 0), match.lowerBound)
        let next = text.range(of: " ", range: NSRange(location: from, length: text.length - from)).location
        if from > 0, next != NSNotFound, next < match.lowerBound { from = next + 1 }
        from = boundary(from, in: text)
        guard from > end else { return (title, match) }
        let shift = head.utf16.count - from
        return (head + text.substring(from: from), (match.lowerBound + shift)..<(match.upperBound + shift))
    }

    private static func boundary(_ index: Int, in text: NSString) -> Int {
        index < text.length ? text.rangeOfComposedCharacterSequence(at: index).location : text.length
    }
}
