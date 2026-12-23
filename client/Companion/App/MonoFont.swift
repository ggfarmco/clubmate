import SwiftUI

import ClubmateDocument

extension Font {
    static func mono(_ style: TextStyle) -> Font {
        .custom(BundledFonts.mono, size: style.largePointSize, relativeTo: style)
    }

    static func mono(size: CGFloat) -> Font {
        .custom(BundledFonts.mono, fixedSize: size)
    }
}

private extension Font.TextStyle {
    var largePointSize: CGFloat {
        switch self {
        case .largeTitle: 34
        case .title: 28
        case .title2: 22
        case .title3: 20
        case .headline, .body: 17
        case .callout: 16
        case .subheadline: 15
        case .footnote: 13
        case .caption: 12
        case .caption2: 11
        @unknown default: 17
        }
    }
}

extension AttributedString {
    func monoHashes(_ style: Font.TextStyle) -> AttributedString {
        var out = self
        let text = String(characters)
        for match in text.matches(of: /\b(?=[a-f]*[0-9])[0-9a-f]{7,40}\b/) where match.output.contains(where: \.isLetter) {
            guard let range = Range(match.range, in: out) else { continue }
            out[range].font = .mono(style)
        }
        return out
    }

    func monoCode(_ style: Font.TextStyle = .body) -> AttributedString {
        var out = self
        for run in runs where run.inlinePresentationIntent?.contains(.code) == true {
            out[run.range].font = .mono(style)
        }
        return out
    }
}
