import AppKit
import SwiftUI

import ClubmateShared

extension GourdGlyph {
    static let outlineName = "clubmate.gourd"
    static let filledName = "clubmate.gourd.fill"

    init?(name: String?, size: CGFloat) {
        switch name {
        case Self.outlineName: self.init(awake: false, size: size)
        case Self.filledName: self.init(awake: true, size: size)
        default: return nil
        }
    }

    static func isName(_ name: String?) -> Bool {
        name == outlineName || name == filledName
    }

    @MainActor
    static func image(awake: Bool, size: CGFloat = 14) -> NSImage? {
        let renderer = ImageRenderer(content: GourdGlyph(awake: awake, size: size).foregroundStyle(.black))
        renderer.scale = NSScreen.main?.backingScaleFactor ?? 2
        let image = renderer.nsImage
        image?.isTemplate = true
        return image
    }
}

struct SymbolIcon: View {
    let name: String?
    var size: CGFloat = 14
    var fallback = "questionmark.square"

    var body: some View {
        if let gourd = GourdGlyph(name: name, size: size) {
            gourd
        } else {
            Image(systemName: SymbolName.resolve(name, fallback: fallback))
        }
    }
}
