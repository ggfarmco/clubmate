import CoreGraphics
import Foundation

public struct DocumentFigure: Identifiable, Hashable {
    public static let zoom: CGFloat = 4

    public let id = UUID()
    public let image: CGImage
    public let scale: CGFloat
    public let title: String
    public let comment: (@MainActor () -> Void)?

    public static func == (lhs: DocumentFigure, rhs: DocumentFigure) -> Bool {
        lhs.id == rhs.id
    }

    public func hash(into hasher: inout Hasher) {
        hasher.combine(id)
    }
}
