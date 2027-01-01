import SwiftUI

/// The gradient at the right edge of a session row. It fills the row and is clear but for its last 40 points, so the text keeps its contrast.
public struct RowEdge: View {
    private static let width: CGFloat = 40
    private static let stops = [(0, 0), (0.6, 0.11), (1, 0.38)] as [(place: CGFloat, alpha: Double)]

    private let color: Color

    public init(_ color: Color) {
        self.color = color
    }

    public var body: some View {
        LinearGradient(stops: Self.stops.map { .init(color: color.opacity($0.alpha), location: $0.place) }, startPoint: .leading, endPoint: .trailing)
            .frame(width: Self.width)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .trailing)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}
