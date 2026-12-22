import SwiftUI

import ClubmateShared

extension GourdGlyph {
    @MainActor private static var images: [String: Image] = [:]

    @MainActor
    static func image(awake: Bool, size: CGFloat) -> Image {
        let key = "\(awake) \(size)"
        if let image = images[key] {
            return image
        }
        let renderer = ImageRenderer(content: GourdGlyph(awake: awake, size: size).foregroundStyle(.black))
        renderer.scale = 3
        guard let cgImage = renderer.cgImage else { return Image(systemName: "circle") }
        let image = Image(cgImage, scale: 3, label: Text(awake ? "Awake" : "Keep Awake")).renderingMode(.template)
        images[key] = image
        return image
    }
}
