import CoreGraphics
import Foundation
import Observation

@MainActor
@Observable
public final class DocumentFigure: Identifiable, Hashable {
    public nonisolated static let zoom: CGFloat = 4

    public nonisolated let id = UUID()
    public let title: String
    public let comment: (@MainActor () -> Void)?
    public private(set) var image: CGImage?
    public private(set) var scale: CGFloat = 1
    public internal(set) var failed = false

    init(title: String, comment: (@MainActor () -> Void)?) {
        self.title = title
        self.comment = comment
    }

    func show(_ image: CGImage, scale: CGFloat) {
        self.image = image
        self.scale = scale
    }

    public nonisolated static func == (lhs: DocumentFigure, rhs: DocumentFigure) -> Bool {
        lhs.id == rhs.id
    }

    public nonisolated func hash(into hasher: inout Hasher) {
        hasher.combine(id)
    }
}
